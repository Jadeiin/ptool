package clientcmd

import (
	"fmt"
	"strings"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/util"
)

type getcategoriesOptions struct {
	session       *app.Session
	showNamesOnly bool
}

func newGetcategoriesCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &getcategoriesOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "getcategories {client}",
		Short: "Get all categories of client.",
		Long:  `Get all categories of client.`,
		Args:  cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		RunE:  c.getcategories,
	}
	command.Flags().BoolVarP(&c.showNamesOnly, "show-names-only", "", false, "Show category names only")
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

func (c *getcategoriesOptions) getcategories(cmd *cobra.Command, args []string) error {
	clientName := args[0]
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}

	cats, err := clientInstance.GetCategories()
	if err != nil {
		return fmt.Errorf("failed to get categories: %w", err)
	}
	if c.showNamesOnly {
		fmt.Printf("%s\n", strings.Join(util.Map(cats, func(cat *client.TorrentCategory) string {
			return cat.Name
		}), ", "))
	} else {
		fmt.Printf("%-20s  %s\n", "Name", "SavePath")
		for _, cat := range cats {
			fmt.Printf("%-20s  %s\n", cat.Name, cat.SavePath)
		}
	}
	return nil
}
