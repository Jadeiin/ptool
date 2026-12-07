package xseedcmd

import (
	"fmt"
	"os"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/xseed/iyuu"
)

func newIyuuStatusCommand(session *app.Session) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show iyuu user status.",
		Long: `Show iyuu user status.

The output is returned by iyuu server and printed as opaque json object, ptool does not interpret it.
The command always exits with 0 as long as iyuu returns a http 200 response.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			log.Tracef("iyuu token: %s", session.Config.Get().IyuuToken)
			if session.Config.Get().IyuuToken == "" {
				return fmt.Errorf("you must config iyuuToken in ptool.toml to use iyuu functions")
			}

			httpClient, err := session.HTTPClient()
			if err != nil {
				return err
			}
			data, err := iyuu.IyuuApiUsersProfile(httpClient, session.Config.Get().GetIyuuDomain(), session.Config.Get().IyuuToken)
			log.Warnf("Iyuu status: error=%v", err)
			util.PrintJson(os.Stdout, data)
			return err
		},
	}
}
