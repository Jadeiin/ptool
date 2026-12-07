package xseedcmd

import (
	"fmt"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/xseed/iyuu"
)

type iyuuXseedtestOptions struct {
	session  *app.Session
	infoHash string
}

func newIyuuXseedtestCommand(session *app.Session) *cobra.Command {
	c := &iyuuXseedtestOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "xseedtest",
		Short: "Cross seed test.",
		Long:  `Cross seed test.`,
		RunE:  c.xseed,
	}
	command.Flags().StringVarP(&c.infoHash, "info-hash", "", "", "Torrent info hash")
	return command
}

func (c *iyuuXseedtestOptions) xseed(cmd *cobra.Command, args []string) error {
	log.Tracef("iyuu token: %s", c.session.Config.Get().IyuuToken)
	if c.session.Config.Get().IyuuToken == "" {
		return fmt.Errorf("you must config iyuuToken in ptool.toml to use iyuu functions")
	}

	if c.infoHash != "" {
		httpClient, err := c.session.HTTPClient()
		if err != nil {
			return err
		}
		iyuuSites, _ := iyuu.IyuuApiSites(httpClient, c.session.Config.Get().GetIyuuDomain(), c.session.Config.Get().IyuuToken)
		sid_sha1, _ := iyuu.IyuuApiReportExisting(httpClient, c.session.Config.Get().GetIyuuDomain(), c.session.Config.Get().IyuuToken, iyuuSites)
		iyuu.IyuuApiHash(httpClient, c.session.Config.Get().GetIyuuDomain(), c.session.Config.Get().IyuuToken, []string{c.infoHash}, sid_sha1)
	}
	return nil
}
