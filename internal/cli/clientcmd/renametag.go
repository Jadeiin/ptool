package clientcmd

import (
	"fmt"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/util"
)

func newRenametagCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	command := &cobra.Command{
		Use:     "renametag {client} {old-tag(s)} {new-tag}",
		Aliases: []string{"renametags"},
		Short:   "Rename tag in client.",
		Long: `Rename tag in client.
Note currently it works by adding new tag to torrents and then deleting old tag(s) from client.
{old-tag(s)}: comma-separated list, all tags in list will be "renamed" to new tag`,
		Args: cobra.MatchAll(cobra.ExactArgs(3), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientName, oldTag, newTag := args[0], args[1], args[2]
			if oldTag == "" || newTag == "" {
				return fmt.Errorf("old-tag and new-tag can NOT be empty")
			}
			clientInstance, err := session.Clients.CreateClient(clientName)
			if err != nil {
				return fmt.Errorf("failed to create client: %w", err)
			}
			torrents, err := client.QueryTorrents(clientInstance, "", oldTag, "")
			if err != nil {
				return fmt.Errorf("failed to query client torrents of old-tag: %w", err)
			}
			if len(torrents) > 0 {
				infoHashes := util.Map(torrents, func(t *client.Torrent) string { return t.InfoHash })
				if err := clientInstance.AddTagsToTorrents(infoHashes, []string{newTag}); err != nil {
					return fmt.Errorf("failed to add new-tag to client torrents: %w", err)
				}
			} else if err := clientInstance.CreateTags(newTag); err != nil {
				return fmt.Errorf("failed to create new-tag in client: %w", err)
			}
			if err := clientInstance.DeleteTags(util.SplitCsv(oldTag)...); err != nil {
				return fmt.Errorf("failed to delete old-tag(s) from client: %w", err)
			}
			return nil
		},
	}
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
		return nil
	})
	return command
}
