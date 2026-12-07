package configcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cookiecloud"
)

func newCookiecloudCommand(session *app.Session) *cobra.Command {
	command := &cobra.Command{
		Use:     "cookiecloud",
		Aliases: []string{"cc"},
		Short:   "Use cookiecloud to sync site cookies or import sites.",
		Long: `Use cookiecloud to sync site cookies or import sites.
To use this feature, add the cookiecloud servers to config file, e.g. :

ptool.toml
----------
[[cookieclouds]]
server = 'https://cookiecloud.example.com'
uuid = 'uuid'
password = 'password'
----------

See also:
* CookieCloud: https://github.com/easychen/CookieCloud`,
		Args: cobra.MatchAll(cobra.ExactArgs(0), cobra.OnlyValidArgs),
	}
	command.AddCommand(
		newCookiecloudGetCommand(session),
		newCookiecloudImportsitesCommand(session),
		newCookiecloudStatusCommand(session),
		newCookiecloudSyncCommand(session),
	)
	return command
}

func cookiecloudEnv(session *app.Session, command *cobra.Command) cookiecloud.Environment {
	return cookiecloud.Environment{
		Config:     session.Config,
		Sites:      session.Sites,
		Network:    session.Network,
		Output:     command.OutOrStdout(),
		Confirm:    cli.AskYesNoConfirm,
		ApplySites: session.SiteChanges,
	}
}
