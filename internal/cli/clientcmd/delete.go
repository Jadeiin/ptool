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

type deleteOptions struct {
	session           *app.Session
	category          string
	filter            string
	force             bool
	maxTorrentSizeStr string
	minTorrentSizeStr string
	preserve          bool
	preserveXseed     bool
	showSum           bool
	tag               string
	tracker           string
}

func newDeleteCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &deleteOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:     "delete {client} [--category category] [--tag tag] [--filter filter] [infoHash]...",
		Aliases: []string{"del", "rm"},
		Short:   "Delete torrents from client.",
		Long: fmt.Sprintf(`Delete torrents from client.
%s.

It will ask for confirmation of deletion, unless --force flag is set.`, constants.HELP_INFOHASH_ARGS),
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: c.delete,
	}
	command.Flags().BoolVarP(&c.showSum, "sum", "", false, "Show torrents summary only")
	command.Flags().BoolVarP(&c.preserve, "preserve", "p", false,
		"Preserve (don't delete) torrent content files on the disk")
	command.Flags().BoolVarP(&c.preserveXseed, "preserve-if-xseed-exist", "P", false,
		"Preserve (don't delete) torrent content files on the disk if other xseed torrents exist")
	command.Flags().BoolVarP(&c.force, "force", "", false, "Force deletion. Do NOT prompt for confirm")
	command.Flags().StringVarP(&c.filter, "filter", "", "", constants.HELP_ARG_FILTER_TORRENT)
	command.Flags().StringVarP(&c.category, "category", "", "", constants.HELP_ARG_CATEGORY)
	command.Flags().StringVarP(&c.tag, "tag", "", "", constants.HELP_ARG_TAG)
	command.Flags().StringVarP(&c.tracker, "tracker", "", "", constants.HELP_ARG_TRACKER)
	command.Flags().StringVarP(&c.minTorrentSizeStr, "min-torrent-size", "", "-1", constants.HELP_ARG_MIN_TORRENT_SIZE)
	command.Flags().StringVarP(&c.maxTorrentSizeStr, "max-torrent-size", "", "-1", constants.HELP_ARG_MAX_TORRENT_SIZE)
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
		return completions.InfoHashArg(info.MatchingPrefix, info.Args[1])
	})
	return command
}

func (c *deleteOptions) delete(cmd *cobra.Command, args []string) error {
	if c.preserve && c.preserveXseed {
		return fmt.Errorf("--preserve and --preserve-if-xseed-exist flags are NOT compatible")
	}
	clientName := args[0]
	infoHashes := args[1:]
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}
	minTorrentSize, _ := util.RAMInBytes(c.minTorrentSizeStr)
	maxTorrentSize, _ := util.RAMInBytes(c.maxTorrentSizeStr)
	infohashesOnly := true
	if c.category != "" || c.tag != "" || c.filter != "" || c.tracker != "" || minTorrentSize >= 0 || maxTorrentSize >= 0 {
		infohashesOnly = false
	} else {
		if _infoHashes, err := cli.ParseInfoHashesFromArgs(c.session.InShell, infoHashes); err != nil {
			return err
		} else {
			infoHashes = _infoHashes
		}
		for _, infoHash := range infoHashes {
			if !client.IsValidInfoHash(infoHash) {
				infohashesOnly = false
				break
			}
		}
	}

	// the quick way, directly submit the deletion request to client
	if infohashesOnly && !c.preserveXseed {
		if len(infoHashes) == 0 {
			return fmt.Errorf("no torrent to delete")
		}
		if c.force {
			if err = clientInstance.DeleteTorrents(infoHashes, !c.preserve); err != nil {
				return fmt.Errorf("failed to delete torrents: %w", err)
			}
			return nil
		}
	}
	torrents, err := client.QueryTorrents(clientInstance, c.category, c.tag, c.filter, infoHashes...)
	if err != nil {
		return fmt.Errorf("failed to fetch client torrents: %w", err)
	}
	if c.tracker != "" || minTorrentSize >= 0 || maxTorrentSize >= 0 {
		torrents = util.Filter(torrents, func(t *client.Torrent) bool {
			if c.tracker != "" && !t.MatchTracker(c.tracker) ||
				minTorrentSize >= 0 && t.Size < minTorrentSize ||
				maxTorrentSize >= 0 && t.Size > maxTorrentSize {
				return false
			}
			return true
		})
	}
	// if preserve-xseed flag is set, the torrents which contains other-not-delete xseed torrents
	var torrentsWithXseed []*client.Torrent
	if c.preserveXseed {
		torrents, torrentsWithXseed, err = client.FilterTorrentsXseed(clientInstance, torrents)
		if err != nil {
			return err
		}
	}
	if len(torrents) == 0 && len(torrentsWithXseed) == 0 {
		log.Infof("No matched torrents found")
		return nil
	}
	if !c.force {
		if len(torrents) > 0 {
			sum := int64(1)
			if c.showSum {
				sum = 2
			}
			client.PrintTorrents(os.Stdout, torrents, "", sum, false)
			fmt.Printf("Above %d torrents will be deteled (Delete disk files = %t)\n", len(torrents), !c.preserve)
			fmt.Printf("\n")
		}
		if len(torrentsWithXseed) > 0 {
			client.PrintTorrents(os.Stdout, torrentsWithXseed, "", 1, false)
			fmt.Printf("Above %d torrents will be deleted, they have non-delete xseed torrents exists,\n"+
				"so their disk files will NOT be deleted.\n", len(torrentsWithXseed))
			fmt.Printf("\n")
		}
		if !cli.AskYesNoConfirm("") {
			return fmt.Errorf("abort")
		}
	}
	if len(torrentsWithXseed) > 0 {
		infoHashes := util.Map(torrentsWithXseed, func(t *client.Torrent) string { return t.InfoHash })
		err = clientInstance.DeleteTorrents(infoHashes, false)
		if err != nil {
			return fmt.Errorf("failed to delete torrents: %w", err)
		}
		fmt.Printf("%d torrents deleted (delete files = false).\n", len(torrentsWithXseed))
	}
	if len(torrents) > 0 {
		infoHashes := util.Map(torrents, func(t *client.Torrent) string { return t.InfoHash })
		err = clientInstance.DeleteTorrents(infoHashes, !c.preserve)
		if err != nil {
			return fmt.Errorf("failed to delete torrents: %w", err)
		}
		fmt.Printf("%d torrents deleted (delete files = %t).\n", len(torrents), !c.preserve)
	}
	return nil
}
