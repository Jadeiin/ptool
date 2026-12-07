package clientcmd

import (
	"fmt"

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

type recheckOptions struct {
	session  *app.Session
	category string
	filter   string
	force    bool
	tag      string
}

func newRecheckCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &recheckOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "recheck {client} [--category category] [--tag tag] [--filter filter] [infoHash]...",
		Short: "Recheck torrents of client.",
		Long: fmt.Sprintf(`Recheck torrents of client.
%s.`, constants.HELP_INFOHASH_ARGS),
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: c.recheck,
	}
	command.Flags().StringVarP(&c.filter, "filter", "", "", constants.HELP_ARG_FILTER_TORRENT)
	command.Flags().StringVarP(&c.category, "category", "", "", constants.HELP_ARG_CATEGORY)
	command.Flags().StringVarP(&c.tag, "tag", "", "", constants.HELP_ARG_TAG)
	command.Flags().BoolVarP(&c.force, "force", "", false, "Do recheck torrents without asking for confirm")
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

func (c *recheckOptions) recheck(cmd *cobra.Command, args []string) error {
	clientName := args[0]
	infoHashes := args[1:]
	infohashesOnly := true
	if c.category != "" || c.tag != "" || c.filter != "" {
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
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}
	if infohashesOnly {
		if len(infoHashes) == 0 {
			return fmt.Errorf("no torrent to recheck")
		}
		if c.force {
			if err = clientInstance.RecheckTorrents(infoHashes); err != nil {
				return fmt.Errorf("failed to recheck torrents: %w", err)
			}
			return nil
		}
	}

	torrents, err := client.QueryTorrents(clientInstance, c.category, c.tag, c.filter, infoHashes...)
	if err != nil {
		return fmt.Errorf("failed to fetch client torrents: %w", err)
	}
	if len(torrents) == 0 {
		log.Infof("No matched torrents found")
		return nil
	}
	if !c.force {
		size := int64(0)
		for _, torrent := range torrents {
			size += torrent.Size
		}
		if !cli.AskYesNoConfirm(fmt.Sprintf(
			"Will recheck %d (%s) torrents. Note the checking process can NOT be stopped once started",
			len(torrents), util.BytesSizeAround(float64(size)))) {
			return fmt.Errorf("abort")
		}
	}
	infoHashes = util.Map(torrents, func(t *client.Torrent) string { return t.InfoHash })
	return clientInstance.RecheckTorrents(infoHashes)
}
