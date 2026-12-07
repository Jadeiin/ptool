package xseedcmd

import (
	"fmt"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/xseed/iyuu"
)

type iyuuBindOptions struct {
	session *app.Session
	passkey string
	site    string
	uid     int64
}

func newIyuuBindCommand(session *app.Session) *cobra.Command {
	c := &iyuuBindOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "bind --site {iyuu_site_name} --uid {site_uid} --passkey {site_passkey}",
		Short: "Bind (authenticate) iyuu service using PT site passkey.",
		Long: `Bind (authenticate) iyuu service using PT site passkey.

Example:
  ptool iyuu bind --site zhuque --uid 123456 --passkey 0123456789abcdef

* --site {iyuu_site_name} : iyuu site name. Use "ptool iyuu sites -b" to list all bindable sites.
* --uid {site_uid} : the uid (user id) of corresponding site
* --passkey {site_passkey} : the passkey (or equivalent) of corresponding site`,
		RunE: c.bind,
	}
	command.Flags().StringVarP(&c.site, "site", "", "", "(Required) Iyuu sitename used for binding. e.g. zhuque")
	command.Flags().Int64VarP(&c.uid, "uid", "", 0, "(Required) Site uid")
	command.Flags().StringVarP(&c.passkey, "passkey", "", "", "(Required) Site passkey (or equivalent key)")
	command.MarkFlagRequired("site")
	command.MarkFlagRequired("uid")
	command.MarkFlagRequired("passkey")
	return command
}

func (c *iyuuBindOptions) bind(cmd *cobra.Command, args []string) error {
	log.Tracef("iyuu token: %s", c.session.Config.Get().IyuuToken)
	if c.session.Config.Get().IyuuToken == "" {
		return fmt.Errorf("you must config iyuuToken in ptool.toml to use iyuu functions")
	}

	httpClient, err := c.session.HTTPClient()
	if err != nil {
		return err
	}
	var sid int64
	bindableSites, err := iyuu.IyuuApiGetRecommendSites(httpClient, c.session.Config.Get().GetIyuuDomain())
	if err != nil {
		return fmt.Errorf("failed to get iyuu bindable sites: %w", err)
	}
	for _, bindableSite := range bindableSites {
		if bindableSite.Site == c.site {
			sid = bindableSite.Id
			break
		}
	}
	if sid == 0 {
		return fmt.Errorf("site %s is unbindable on iyuu", c.site)
	}

	data, err := iyuu.IyuuApiBind(httpClient, c.session.Config.Get().GetIyuuDomain(), c.session.Config.Get().IyuuToken, c.site, sid, c.uid, c.passkey)
	fmt.Printf("Iyuu api status: error=%v, user=%v", err, data)
	return err
}
