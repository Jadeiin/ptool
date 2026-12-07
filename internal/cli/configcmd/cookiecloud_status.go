package configcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cookiecloud"
)

func newCookiecloudStatusCommand(session *app.Session) *cobra.Command {
	var opts cookiecloud.StatusOptions
	command := &cobra.Command{
		Use:   "status",
		Short: "Show cookiecloud servers status.",
		Long:  `Show cookiecloud servers status.`,
		RunE: func(command *cobra.Command, args []string) error {
			return cookiecloud.Status(opts, cookiecloudEnv(session, command))
		},
	}
	command.Flags().StringVarP(&opts.Profile, "profile", "", "",
		"Comma-separated list. Set the used cookiecloud profile name(s). "+
			"If not set, All cookiecloud profiles in config will be used")
	return command
}
