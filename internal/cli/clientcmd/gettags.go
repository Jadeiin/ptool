package clientcmd

import (
	"fmt"
	"strings"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
)

func newGettagsCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	command := &cobra.Command{
		Use:   "gettags {client}",
		Short: "Get all tags of client.",
		Long:  `Get all tags of client.`,
		Args:  cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientInstance, err := session.Clients.CreateClient(args[0])
			if err != nil {
				return fmt.Errorf("failed to create client: %w", err)
			}
			tags, err := clientInstance.GetTags()
			if err != nil {
				return fmt.Errorf("failed to get tags: %w", err)
			}
			fmt.Printf("%s\n", strings.Join(tags, ", "))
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
