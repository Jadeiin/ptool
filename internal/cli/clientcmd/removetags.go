package clientcmd

import (
	"fmt"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/util"
)

type removetagsOptions struct {
	session  *app.Session
	category string
	filter   string
	tag      string
}

func newRemovetagsCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &removetagsOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:     "removetags {client} {tags} [--category category] [--tag tag] [--filter filter] [infoHash]...",
		Aliases: []string{"removetag"},
		Short:   "Remove tags from torrents in client.",
		Long: fmt.Sprintf(`Remove tags from torrents in client.
First arg ({tags}) is comma-seperated tags list. The followings args is the args list.
%s.`, constants.HELP_INFOHASH_ARGS),
		Args: cobra.MatchAll(cobra.MinimumNArgs(2), cobra.OnlyValidArgs),
		RunE: c.removetags,
	}
	command.Flags().StringVarP(&c.filter, "filter", "", "", constants.HELP_ARG_FILTER_TORRENT)
	command.Flags().StringVarP(&c.category, "category", "", "", constants.HELP_ARG_CATEGORY)
	command.Flags().StringVarP(&c.tag, "tag", "", "", constants.HELP_ARG_TAG)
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
		if info.LastArgIndex >= 3 {
			return completions.InfoHashOrFilterArg(info.MatchingPrefix, info.Args[1])
		}
		return nil
	})
	return command
}

func (c *removetagsOptions) removetags(cmd *cobra.Command, args []string) error {
	clientName := args[0]
	tags := util.SplitCsv(args[1])
	infoHashes := args[2:]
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

	infoHashes, err = client.SelectTorrents(clientInstance, c.category, c.tag, c.filter, infoHashes...)
	if err != nil {
		return err
	}
	if infoHashes == nil {
		err = clientInstance.RemoveTagsFromAllTorrents(tags)
		if err != nil {
			return err
		}
	} else if len(infoHashes) > 0 {
		err = clientInstance.RemoveTagsFromTorrents(infoHashes, tags)
		if err != nil {
			return err
		}
	}
	return nil
}
