package xseedcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/xseed"
)

func Commands(session *app.Session, completions *suggest.Suggestions) []*cobra.Command {
	return []*cobra.Command{
		newIyuuCommand(session, completions),
		newReseedCommand(session, completions),
		newXseedaddCommand(session, completions),
		newXseedcheckCommand(session, completions),
	}
}

func xseedEnv(session *app.Session, command *cobra.Command) (xseed.Environment, error) {
	httpClient, err := session.HTTPClient()
	if err != nil {
		return xseed.Environment{}, err
	}
	return xseed.Environment{
		HTTP:     httpClient,
		Config:   session.Config,
		Clients:  session.Clients,
		Sites:    session.Sites,
		Torrents: session.Torrents,
		Output:   command.OutOrStdout(),
		Errors:   command.ErrOrStderr(),
	}, nil
}
