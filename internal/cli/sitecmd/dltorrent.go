package sitecmd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/influxdata/go-prompt"
	"github.com/natefinch/atomic"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/constants"
	torrentutil "github.com/sagan/ptool/internal/torrent"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/util/templates"
)

type dltorrentOptions struct {
	session      *app.Session
	defaultSite  string
	downloadDir  string
	rename       string
	skipExisting bool
	slowMode     bool
}

func newDltorrentCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &dltorrentOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "dltorrent {torrentId | torrentUrl}... [--dir dir]",
		Short: "Download site torrents to local.",
		Long: `Download site torrents to local.
Args is torrent list that each one could be a site torrent id (e.g. "mteam.488424")
or url (e.g. "https://kp.m-team.cc/details.php?id=488424").
Torrent url that does NOT belong to any site (e.g. a public site url) is also supported.
Use a single "-" as args to read torrent (id or url) list from stdin, delimited by blanks.

To set the filename of downloaded torrent, use "--rename string" flag.
The template supports the following variables:
* size : Torrent contents size string (e.g. "42GiB")
* id :  Torrent id in site
* site : Torrent site name
* filename : Original torrent filename without ".torrent" extension
* filename128 : The prefix of filename which is at max 128 bytes
* name : Torrent name
* name128 : The prefix of torrent name which is at max 128 bytes
* torrentInfo : The parsed "TorrentMeta" struct of torrent. See help of "parsetorrent" cmd

E.g. '--rename "{{.site}}.{{.id}} - {{.name128}}.torrent"'`,
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: c.dltorrent,
	}
	command.Flags().BoolVarP(&c.skipExisting, "skip-existing", "", false,
		`Do NOT re-download torrent that same name file already exists in local dir. `+
			`If this flag is set, the download torrent filename ("--rename" flag) will be fixed to `+
			`"[site].[id].torrent" (e.g. "mteam.12345.torrent") format`)
	command.Flags().BoolVarP(&c.slowMode, "slow", "", false, "Slow mode. wait after downloading each torrent")
	command.Flags().StringVarP(&c.defaultSite, "site", "", "", "Set default site of torrents")
	command.Flags().StringVarP(&c.downloadDir, "download-dir", "", ".", `Set the dir of downloaded torrents. `+
		`Use "-" to directly output torrent content to stdout`)
	command.Flags().StringVarP(&c.rename, "rename", "", "", `Rename downloaded torrents. `+
		`Available variable placeholders: {{.site}}, {{.id}} and more. `+constants.HELP_ARG_TEMPLATE)
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			switch info.LastArgFlag {
			case "site":
				return completions.SiteArg(info.MatchingPrefix)
			default:
				return nil
			}
		}
		return nil
	})
	return command
}

var errSkipExisting = errors.New("skip existing torrent")

// @todo: currently, --skip-existing flag will NOT work if (torrent) arg is a site torrent url,
// to fix it the site.Site interface must be changed to separate torrent url parsing from downloading.
func (c *dltorrentOptions) dltorrent(cmd *cobra.Command, args []string) error {
	errorCnt := int64(0)
	torrents := args
	if len(torrents) == 1 && torrents[0] == "-" {
		if data, err := cli.ReadArgsFromStdin(c.session.InShell); err != nil {
			return fmt.Errorf("failed to parse stdin to info torrent ids: %w", err)
		} else if len(data) == 0 {
			return nil
		} else {
			torrents = data
		}
	}
	outputToStdout := false
	if c.downloadDir == "-" {
		if len(torrents) > 1 {
			return fmt.Errorf(`"--download-dir -" can only be used to download one torrent`)
		} else {
			outputToStdout = true
		}
	}
	var beforeDownload func(sitename string, id string) error
	if c.skipExisting {
		if c.rename != "" {
			return fmt.Errorf("--skip-existing and --rename flags are NOT compatible")
		}
		if outputToStdout {
			return fmt.Errorf(`--skip-existing can NOT be used with "--download-dir -"`)
		}
		beforeDownload = func(sitename, id string) error {
			if sitename != "" && id != "" {
				filename := fmt.Sprintf("%s.%s.torrent", sitename, id)
				if util.FileExistsWithOptionalSuffix(filepath.Join(c.downloadDir, filename),
					constants.ProcessedFilenameSuffixes...) {
					log.Debugf("Skip downloading local-existing torrent %s.%s", sitename, id)
					return errSkipExisting
				}
			}
			return nil
		}
	}
	var err error
	var renameTemplate *template.Template
	if c.rename != "" {
		if renameTemplate, err = templates.GetTemplate(c.rename); err != nil {
			return fmt.Errorf("invalid rename template: %v", err)
		}
	}

	for i, torrent := range torrents {
		fmt.Printf("(%d/%d) ", i+1, len(torrents))
		if i > 0 && c.slowMode {
			util.Sleep(3)
		}
		content, tinfo, _, sitename, _filename, id, _, err :=
			c.session.Torrents.GetTorrentContent(c.session.InShell, torrent, c.defaultSite, false, true, nil, true, beforeDownload)
		if outputToStdout {
			if err != nil {
				errorCnt++
				fmt.Fprintf(os.Stderr, "Failed to download torrent: %v\n", err)
			} else if term.IsTerminal(int(os.Stdout.Fd())) {
				errorCnt++
				fmt.Fprintf(os.Stderr, "%s\n", constants.HELP_TIP_TTY_BINARY_OUTPUT)
			} else if _, err = os.Stdout.Write(content); err != nil {
				errorCnt++
				fmt.Fprintf(os.Stderr, "Failed to output torrent content to stdout: %v\n", err)
			}
			continue
		}
		if err != nil {
			if err == errSkipExisting {
				fmt.Printf("- %s (site=%s): skip due to exists in local dir (%s.%s.torrent)\n",
					torrent, sitename, sitename, id)
			} else {
				fmt.Printf("✕ %s (site=%s): %v\n", torrent, sitename, err)
				errorCnt++
			}
			continue
		}
		filename := ""
		if c.skipExisting && sitename != "" && id != "" {
			filename = fmt.Sprintf("%s.%s.torrent", sitename, strings.TrimPrefix(id, sitename+"."))
		} else if renameTemplate == nil {
			filename = _filename
		} else {
			name, err := torrentutil.RenameTorrent(renameTemplate, sitename, id, _filename, tinfo, false)
			if err == nil {
				filename = name
			} else {
				log.Errorf("torrent %s rename template render failed and is not renamed: %v", torrent, err)
				filename = _filename
			}
		}
		err = atomic.WriteFile(filepath.Join(c.downloadDir, filename), bytes.NewReader(content))
		if err != nil {
			fmt.Printf("✕ %s (site=%s): failed to save to %s/: %v\n", filename, sitename, c.downloadDir, err)
			errorCnt++
		} else {
			fmt.Printf("✓ %s (site=%s): saved to %s/\n", filename, sitename, c.downloadDir)
		}
	}
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
