package xseedcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
)

func newIyuuCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	command := &cobra.Command{
		Use:   "iyuu",
		Short: "Cross seed automation tool using IYUU (https://github.com/ledccn/IYUUAutoReseed) API.",
		Long:  `Cross seed automation tool using IYUU (https://github.com/ledccn/IYUUAutoReseed) API.`,
	}
	command.AddCommand(
		newIyuuBindCommand(session),
		newIyuuSitesCommand(session),
		newIyuuStatusCommand(session),
		newIyuuXseedCommand(session, completions),
		newIyuuXseedtestCommand(session),
	)
	return command
}
