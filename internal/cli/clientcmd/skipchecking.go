package clientcmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/client/operations"
	"github.com/sagan/ptool/internal/constants"
)

type skipcheckingOptions struct {
	session  *app.Session
	category string
	filter   string
	tag      string
}

func newSkipcheckingCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &skipcheckingOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:     "skipchecking {client} {info-hash}...",
		Aliases: []string{"skipcheck"},
		Short:   "Skip checking torrents in BitTorrent client",
		Long: fmt.Sprintf(`Skip checking torrents in BitTorrent client.
	%s.

It works in the following procedures:

1. Export torrent in client which is currently in checking state.
2. Delete exported torrents from client (torrent content files in disk are NOT deleted).
3. Add back exported torrents to client and skip checking.`,
			constants.HELP_INFOHASH_ARGS),
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: c.skipchecking,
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
		return completions.InfoHashOrFilterArg(info.MatchingPrefix, info.Args[1])
	})
	return command
}

func (c *skipcheckingOptions) skipchecking(cmd *cobra.Command, args []string) (err error) {
	clientName := args[0]
	infoHashes := args[1:]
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
		return fmt.Errorf("failed to query client torrents: %w", err)
	}
	tmppath := filepath.Join(c.session.Config.Dir(), "sc")
	if err = os.MkdirAll(tmppath, constants.PERM_DIR); err != nil {
		return fmt.Errorf("failed to create tmp dir %q: %w", tmppath, err)
	}

	skipped := int64(0)
	for _, torrent := range torrents {
		if torrent.State != "checking" || torrent.Ctime == 0 {
			continue
		}
		filepath := filepath.Join(tmppath, clientName+"."+torrent.InfoHash+".torrent")
		contents, _, err := operations.ExportClientTorrent(clientInstance, torrent, filepath, true)
		if err != nil {
			return fmt.Errorf("failed to export torrent %s (%s): %v", torrent.Name, torrent.InfoHash, err)
		}
		fmt.Printf("Skip %s (%s) (%s)\n", torrent.Name, torrent.InfoHash, filepath)
		if err = clientInstance.DeleteTorrents([]string{torrent.InfoHash}, false); err != nil {
			return fmt.Errorf("failed to delete torrent from client: %v", err)
		}
		err = clientInstance.AddTorrent(cmd.Context(), contents, &client.TorrentOption{
			SavePath:     torrent.SavePath,
			Category:     torrent.Category,
			Tags:         torrent.Tags,
			SkipChecking: true,
		}, nil)
		if err != nil {
			return fmt.Errorf(`failed to add torrent to client: %v. Please run `+
				`"ptool add %q %q --use-comment-meta --skip-check" manually to add back torrent to client`,
				err, clientName, filepath)
		}
		skipped++
		os.Remove(filepath)
	}

	fmt.Printf("skipped checking %d torrents\n", skipped)
	return nil
}
