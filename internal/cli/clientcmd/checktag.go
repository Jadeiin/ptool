package clientcmd

import (
	"fmt"
	"slices"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/util"
)

func newChecktagCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	command := &cobra.Command{
		Use:   "checktag {client} {tag}",
		Short: "Check whether tag(s) exists in client.",
		Long: `Check whether tag(s) exists in client.
{tag}: comma-separated tag list.

If any one of {tag} list exists in client, exit with 0; Otherwise exit with a non-zero code.`,
		Args: cobra.MatchAll(cobra.ExactArgs(2), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientName := args[0]
			tag := args[1]
			clientInstance, err := session.Clients.CreateClient(clientName)
			if err != nil {
				return fmt.Errorf("failed to create client: %w", err)
			}
			tags := util.SplitCsv(tag)

			clientTags, err := clientInstance.GetTags()
			if err != nil {
				return fmt.Errorf("failed to get client %s tags: %w", clientName, err)
			}
			ok := false
			for _, tag := range tags {
				if slices.Contains(clientTags, tag) {
					fmt.Printf("✓ tag %s exists in client %s\n", tag, clientName)
					ok = true
				} else {
					fmt.Printf("✕ tag %s does NOT exist in client %s\n", tag, clientName)
				}
			}
			if !ok {
				return fmt.Errorf("none of tags %v exists in client %s", tags, clientName)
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
