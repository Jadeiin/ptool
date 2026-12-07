package configcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cookiecloud"
)

func newCookiecloudSyncCommand(session *app.Session) *cobra.Command {
	var opts cookiecloud.SyncOptions
	command := &cobra.Command{
		Use:   "sync",
		Short: "Sync cookies with cookiecloud servers.",
		Long: `Sync cookies with cookiecloud servers.
It will get latest cookies from cookiecloud servers, use them to update ptool config file,
replace the site cookie that is no longer valid with the new valid one.

To be qualified for updating, a site must meet both the following conditions:
1. It's current cookie in ptool config file is invalid.
2. It's new cookie fetched from any cookiecloud server is valid.

It will ask for confirm before updating config file, unless --force flag is set.
Be aware that all existing comments in config file will be LOST when updating config file.`,
		RunE: func(command *cobra.Command, args []string) error {
			return cookiecloud.Sync(opts, cookiecloudEnv(session, command))
		},
	}
	command.Flags().BoolVarP(&opts.Force, "force", "", false,
		"Do update the config file without confirm. Be aware that all existing comments in config file will be LOST")
	command.Flags().StringVarP(&opts.SiteFlag, "site", "", "",
		"Comma-separated site or group names. If not set, All sites in config file will be checked and updated")
	command.Flags().StringVarP(&opts.Profile, "profile", "", "",
		"Comma-separated cookiecloud profile names. If not set, All cookiecloud profiles in config file will be used")
	return command
}
