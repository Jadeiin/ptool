package clientcmd

import (
	"fmt"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
)

func newCreatetagsCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	command := &cobra.Command{
		Use:     "createtags {client} {tags}...",
		Aliases: []string{"createtag"},
		Short:   "Create tags in client.",
		Long:    `Create tags in client.`,
		Args:    cobra.MatchAll(cobra.MinimumNArgs(2), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientInstance, err := session.Clients.CreateClient(args[0])
			if err != nil {
				return fmt.Errorf("failed to create client: %w", err)
			}
			if err := clientInstance.CreateTags(args[1:]...); err != nil {
				return fmt.Errorf("Failed to create tags: %w", err)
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
		if info.LastArgIndex != 1 {
			return nil
		}
		return completions.ClientArg(info.MatchingPrefix)
	})
	return command
}
