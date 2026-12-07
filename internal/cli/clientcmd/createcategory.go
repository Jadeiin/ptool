package clientcmd

import (
	"fmt"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/constants"
)

type createcategoryOptions struct {
	session  *app.Session
	savePath string
}

func newCreatecategoryCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &createcategoryOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "createcategory {client} {category} [--save-path path]",
		Short: "Create or edit category in client.",
		Long: `Create category in client. If category already exists, edit it.
Use --save-path to set (or modify) the save path of the category.`,
		Args: cobra.MatchAll(cobra.ExactArgs(2), cobra.OnlyValidArgs),
		RunE: c.createcategory,
	}
	command.Flags().StringVarP(&c.savePath, "save-path", "", "",
		`Set the save path of the category. Can use "`+constants.NONE+`" to set it back to default empty value`)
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

func (c *createcategoryOptions) createcategory(cmd *cobra.Command, args []string) error {
	clientName := args[0]
	category := args[1]
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}

	err = clientInstance.MakeCategory(category, c.savePath)
	if err != nil {
		return fmt.Errorf("failed to create category: %w", err)
	}
	return nil
}
