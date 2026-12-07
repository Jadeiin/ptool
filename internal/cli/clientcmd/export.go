package clientcmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/client/operations"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/util/templates"
)

type exportOptions struct {
	session        *app.Session
	category       string
	downloadDir    string
	filter         string
	rename         string
	skipExisting   bool
	tag            string
	useCommentMeta bool
}

func newExportCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &exportOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "export {client} [--category category] [--tag tag] [--filter filter] [infoHash]...",
		Short: "Export and download torrents of client to .torrent files.",
		Long: fmt.Sprintf(`Export and download torrents of client to .torrent files.
%s.

To set the filename format of exported torrent, use "--rename string" flag.
The template supports the following variables:
* client : Client name
* size : Torrent contents size string (e.g. "42GiB")
* infohash :  Torrent infohash
* infohash16 :  The first 16 chars of torrent infohash
* category : Torrent category
* name : Torrent name
* name128 : The prefix of torrent name which is at max 128 bytes
* torrent : The torrent info ("client.Torrent" struct). See help of "show" cmd

The default format is %q, unless "--skip-existing" flag is set,
in which case it's %q.

If --use-comment-meta flag is set, ptool will export torrent's current category & tags & savePath meta info,
and save them to the 'comment' field of exported .torrent file in JSON '{tags, category, save_path, comment}' format.
The "ptool add" command has the same flag that extracts and applies meta info from 'comment' when adding torrents.

It will overwrite any existing file on disk with the same name.`,
			constants.HELP_INFOHASH_ARGS, config.DEFAULT_EXPORT_TORRENT_RENAME, EXPOT_TORRENT_FORMAT_CONSISTENT),
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: c.export,
	}
	command.Flags().BoolVarP(&c.skipExisting, "skip-existing", "", false,
		`Do NOT re-export torrent that same name file already exists in local dir. `+
			`If this flag is set, the exported torrent filename format ("--rename" flag) will be fixed to `+
			`"`+EXPOT_TORRENT_FORMAT_CONSISTENT+`"`)
	command.Flags().BoolVarP(&c.useCommentMeta, "use-comment-meta", "", false,
		`Export torrent category, tags, save path and other infos to "comment" field of .torrent file`)
	command.Flags().StringVarP(&c.filter, "filter", "", "", constants.HELP_ARG_FILTER_TORRENT)
	command.Flags().StringVarP(&c.category, "category", "", "", constants.HELP_ARG_CATEGORY)
	command.Flags().StringVarP(&c.tag, "tag", "", "", constants.HELP_ARG_TAG)
	command.Flags().StringVarP(&c.downloadDir, "download-dir", "", ".", `Set the download dir of exported torrents. `+
		`Set to "-" to output to stdout`)
	command.Flags().StringVarP(&c.rename, "rename", "", config.DEFAULT_EXPORT_TORRENT_RENAME,
		`Set the name of downloaded torrents. Available variable placeholders: {{.infohash}}, {{.size}} and more. `+
			constants.HELP_ARG_TEMPLATE)
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			return nil
		}
		if info.LastArgIndex == 1 {
			return completions.ClientArg(info.MatchingPrefix)
		}
		return completions.InfoHashOrFilterArg(info.MatchingPrefix, info.Args[1])
	})
	return command
}

const EXPOT_TORRENT_FORMAT_CONSISTENT = "{{.client}}.{{.infohash}}.torrent"

func (c *exportOptions) export(cmd *cobra.Command, args []string) error {
	clientName := args[0]
	infoHashes := args[1:]
	if c.category == "" && c.tag == "" && c.filter == "" {
		if _infoHashes, err := cli.ParseInfoHashesFromArgs(c.session.InShell, infoHashes); err != nil {
			return err
		} else {
			infoHashes = _infoHashes
		}
	}
	if c.skipExisting && c.rename != config.DEFAULT_EXPORT_TORRENT_RENAME {
		return fmt.Errorf("--skip-existing and --rename flags are NOT compatible")
	}
	renameTemplate, err := templates.GetTemplate(c.rename)
	if err != nil {
		return fmt.Errorf("invalid rename template: %v", err)
	}
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}

	torrents, err := client.QueryTorrents(clientInstance, c.category, c.tag, c.filter, infoHashes...)
	if err != nil {
		return err
	}
	if c.downloadDir == "-" {
		if len(torrents) > 1 {
			return fmt.Errorf(`only 1 (one) torrent can be outputted to stdout`)
		}
		if term.IsTerminal(int(os.Stdout.Fd())) {
			return fmt.Errorf(constants.HELP_TIP_TTY_BINARY_OUTPUT)
		}
	}

	errorCnt := int64(0)
	cntAll := len(torrents)
	for i, torrent := range torrents {
		filename := ""
		if c.skipExisting {
			filename = fmt.Sprintf("%s.%s.torrent", clientName, torrent.InfoHash)
			if util.FileExistsWithOptionalSuffix(filepath.Join(c.downloadDir, filename),
				constants.ProcessedFilenameSuffixes...) {
				fmt.Printf("- %s : skip local existing torrent (%d/%d)\n", torrent.InfoHash, i+1, cntAll)
				continue
			}
		} else {
			name, err := cli.RenameExportedTorrent(clientName, torrent, renameTemplate)
			if err != nil {
				fmt.Printf("✕ %s : %v (%d/%d)\n", torrent.InfoHash, err, i+1, cntAll)
				errorCnt++
				continue
			}
			filename = name
		}
		outputPath := ""
		if c.downloadDir == "-" {
			outputPath = c.downloadDir
		} else {
			outputPath = filepath.Join(c.downloadDir, filename)
		}
		_, _, err := operations.ExportClientTorrent(clientInstance, torrent, outputPath, c.useCommentMeta)
		if err != nil {
			fmt.Printf("✕ %s : %v (%d/%d)\n", torrent.InfoHash, err, i+1, cntAll)
			errorCnt++
		} else {
			fmt.Printf("✓ %s : saved to %s (%d/%d)\n", torrent.InfoHash, outputPath, i+1, cntAll)
		}
	}
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
