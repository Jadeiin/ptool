package clientcmd

import (
	"fmt"
	"os"

	"github.com/influxdata/go-prompt"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/util"
)

type edittrackerOptions struct {
	session     *app.Session
	category    string
	filter      string
	force       bool
	newTracker  string
	oldTracker  string
	replaceHost bool
	tag         string
}

func newEdittrackerCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &edittrackerOptions{
		session: session,
	}
	command := &cobra.Command{
		Use: "edittracker <client> [--category category] [--tag tag] [--filter filter] [infoHash]... " +
			"--old-tracker {url} --new-tracker {url} [--replace-host]",
		Aliases: []string{"replacetracker"},
		Short:   "Edit tracker of torrents in client.",
		Long: fmt.Sprintf(`Edit tracker of torrents in client, replace the old tracker url with the new one.
%s.

A torrent will not be updated if old tracker does NOT exist in it's trackers list.
It may return an error in such case or not, depending on specific client implementation.

Examples:
  ptool edittracker <client> _all --old-tracker "https://..." --new-tracker "https://..."
  ptool edittracker <client> _all --old-tracker old-tracker.com --new-tracker new-tracker.com --replace-host
  ptool edittracker <client> _all --old-tracker old-tracker.com --new-tracker "https://..." --replace-host

It will ask for confirmation, unless --force flag is set.`, constants.HELP_INFOHASH_ARGS),
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: c.edittracker,
	}
	command.Flags().BoolVarP(&c.force, "force", "", false, "Force updating trackers. Do NOT prompt for confirm")
	command.Flags().BoolVarP(&c.replaceHost, "replace-host", "", false,
		"Replace host mode. If set, --old-tracker should be the old host (hostname[:port]) instead of url, "+
			"the --new-tracker can either be a host or url")
	command.Flags().StringVarP(&c.filter, "filter", "", "", constants.HELP_ARG_FILTER_TORRENT)
	command.Flags().StringVarP(&c.category, "category", "", "", constants.HELP_ARG_CATEGORY)
	command.Flags().StringVarP(&c.tag, "tag", "", "", constants.HELP_ARG_TAG)
	command.Flags().StringVarP(&c.oldTracker, "old-tracker", "", "", "Set the old tracker")
	command.Flags().StringVarP(&c.newTracker, "new-tracker", "", "", "Set the new tracker")
	command.MarkFlagRequired("old-tracker")
	command.MarkFlagRequired("new-tracker")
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

func (c *edittrackerOptions) edittracker(cmd *cobra.Command, args []string) error {
	clientName := args[0]
	infoHashes := args[1:]
	if !c.replaceHost && (!util.IsUrl(c.oldTracker) || !util.IsUrl(c.newTracker)) {
		return fmt.Errorf("both --old-tracker and --new-tracker MUST be valid URL ( 'http(s)://...' )")
	}
	if c.category == "" && c.tag == "" && c.filter == "" {
		if _infoHashes, err := cli.ParseInfoHashesFromArgs(c.session.InShell, infoHashes); err != nil {
			return err
		} else {
			infoHashes = _infoHashes
		}
	}
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}

	torrents, err := client.QueryTorrents(clientInstance, c.category, c.tag, c.filter, infoHashes...)
	if err != nil {
		return err
	}
	if len(torrents) == 0 {
		log.Infof("No matched torrents found")
		return nil
	}
	if !c.force {
		client.PrintTorrents(os.Stdout, torrents, "", 1, false)
		fmt.Printf("\n")
		if !cli.AskYesNoConfirm(fmt.Sprintf(
			`Will update above %d torrents, replace old tracker with new tracker:
-----
Old tracker: %s
New tracker: %s
ReplaceHost: %t
-----
If a torrent does NOT has the old tracker, it will NOT be updated`,
			len(torrents), c.oldTracker, c.newTracker, c.replaceHost)) {
			return fmt.Errorf("abort")
		}
	}
	errorCnt := int64(0)
	for i, torrent := range torrents {
		fmt.Printf("(%d/%d) ", i+1, len(torrents))
		fmt.Printf("Edit torrent %s (%s) tracker\n", torrent.InfoHash, torrent.Name)
		err := clientInstance.EditTorrentTracker(torrent.InfoHash, c.oldTracker, c.newTracker, c.replaceHost)
		if err != nil {
			log.Errorf("Failed to edit tracker: %v\n", err)
			errorCnt++
		}
	}
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
