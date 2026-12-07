package clientcmd

import (
	"fmt"
	"os"
	"strings"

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

type addtrackersOptions struct {
	session        *app.Session
	category       string
	filter         string
	force          bool
	oldTracker     string
	removeExisting bool
	tag            string
	trackers       []string
}

func newAddtrackersCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &addtrackersOptions{
		session:  session,
		trackers: []string{},
	}
	command := &cobra.Command{
		Use:     "addtrackers {client} [--category category] [--tag tag] [--filter filter] [infoHash]...",
		Aliases: []string{"addtracker"},
		Short:   "Add new trackers to torrents of client.",
		Long: fmt.Sprintf(`Add new trackers to torrents of client.
%s.

Example:
  ptool addtrackers <client> <infoHashes...> --tracker "https://..."
The --tracker flag can be set many times.

It will ask for confirmation, unless --force flag is set.

If "--remove-existing" flag is set, torrents' all existing trackers will be removed,
making the new added tracker(s) become their only (sole) tracker(s).`, constants.HELP_INFOHASH_ARGS),
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: c.addtrackers,
	}
	command.Flags().BoolVarP(&c.removeExisting, "remove-existing", "", false,
		`Remove all existing trackers. The added tracker(s) will become the only (sole) tracker(s) of torrent`)
	command.Flags().BoolVarP(&c.force, "force", "", false, "Force updating trackers. Do NOT prompt for confirm")
	command.Flags().StringVarP(&c.filter, "filter", "", "", constants.HELP_ARG_FILTER_TORRENT)
	command.Flags().StringVarP(&c.category, "category", "", "", constants.HELP_ARG_CATEGORY)
	command.Flags().StringVarP(&c.tag, "tag", "", "", constants.HELP_ARG_TAG)
	command.Flags().StringVarP(&c.oldTracker, "old-tracker", "", "",
		"The existing tracker domain or url. If set, only torrents that already have this tracker will get new tracker")
	command.Flags().StringArrayVarP(&c.trackers, "tracker", "", nil, "Set the tracker to add. Can be set multiple times")
	command.MarkFlagRequired("tracker")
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

func (c *addtrackersOptions) addtrackers(cmd *cobra.Command, args []string) error {
	clientName := args[0]
	infoHashes := args[1:]
	if c.category == "" && c.tag == "" && c.filter == "" {
		if _infoHashes, err := cli.ParseInfoHashesFromArgs(c.session.InShell, infoHashes); err != nil {
			return err
		} else {
			infoHashes = _infoHashes
		}
	}
	if len(c.trackers) == 0 {
		return fmt.Errorf("at least one --tracker flag must be set")
	}
	for _, tracker := range c.trackers {
		if !util.IsUrl(tracker) {
			return fmt.Errorf("the provided tracker %s is not a valid URL", tracker)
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
		condition := ""
		if c.oldTracker != "" {
			condition += fmt.Sprintf("If they currently have this tracker (domain or url): %q", c.oldTracker)
		}
		if !cli.AskYesNoConfirm(fmt.Sprintf(
			`Will update above %d torrents, add the following trackers to them (Remove their existing trackers: %t):
-----
%s
-----
%s`, len(torrents), c.removeExisting, strings.Join(c.trackers, "\n"), condition)) {
			return fmt.Errorf("abort")
		}
	}
	errorCnt := int64(0)
	for i, torrent := range torrents {
		fmt.Printf("(%d/%d) ", i+1, len(torrents))
		fmt.Printf("Add trackers to torrent %s (%s)\n", torrent.InfoHash, torrent.Name)
		err := clientInstance.AddTorrentTrackers(torrent.InfoHash, c.trackers, c.oldTracker, c.removeExisting)
		if err != nil {
			log.Errorf("Failed to add trackers: %v\n", err)
			errorCnt++
		}
	}
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
