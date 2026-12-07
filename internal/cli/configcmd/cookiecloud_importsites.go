package configcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cookiecloud"
)

func newCookiecloudImportsitesCommand(session *app.Session) *cobra.Command {
	var opts cookiecloud.ImportOptions
	command := &cobra.Command{
		Use:   "import",
		Short: "Import sites from cookies of cookiecloud servers.",
		Long: `Import sites from cookies of cookiecloud servers.
It will get latest cookies from cookiecloud servers, find sites that do NOT exist in config file currently,
Test their cookies are valid, then add them to config file.

It will ask for confirm before updating config file, unless --force flag is set.
Be aware that all existing comments in config file will be LOST when updating config file.`,
		RunE: func(command *cobra.Command, args []string) error {
			return cookiecloud.Import(opts, cookiecloudEnv(session, command))
		},
	}
	command.Flags().BoolVarP(&opts.Force, "force", "", false,
		"Do update the config file without confirm. Be aware that all existing comments in config file will be LOST")
	command.Flags().BoolVarP(&opts.NoCheck, "skip-check", "", false, "Skip site cookie validity checking prior to importing")
	command.Flags().StringVarP(&opts.Profile, "profile", "", "",
		"Comma-separated, Set the used cookiecloud profile name(s). "+
			"If not set, All cookiecloud profiles in config will be used")
	command.Flags().StringVarP(&opts.SiteProxy, "site-proxy", "", "", "Set the proxy for imported sites")
	command.Flags().StringVarP(&opts.SiteImpersonate, "site-impersonate", "", "", "Set the impersonate for imported sites")
	command.Flags().StringVarP(&opts.SiteUa, "site-ua", "", "", "Set the user-agent for imported sites")
	command.Flags().StringVarP(&opts.SiteJa3, "site-ja3", "", "", "Set the client TLS ja3 fingerprint for imported sites")
	return command
}
