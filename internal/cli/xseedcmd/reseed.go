package xseedcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
)

func newReseedCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	command := &cobra.Command{
		Use:   "reseed",
		Short: "Cross seed automation tool using Reseed (https://github.com/tongyifan/Reseed-backend) API.",
		Long:  `Cross seed automation tool using Reseed (https://github.com/tongyifan/Reseed-backend) API.`,
	}
	command.AddCommand(
		newReseedMatchCommand(session, completions),
		newReseedSitesCommand(session),
		newReseedStatusCommand(session),
	)
	return command
}
