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

type iyuuSitesOptions struct {
	session      *app.Session
	filter       string
	showBindable bool
}

func newIyuuSitesCommand(session *app.Session) *cobra.Command {
	c := &iyuuSitesOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "sites [{-b | -a}] [--filter filter]",
		Short: "Show iyuu sites list.",
		Long:  `Show iyuu sites list.`,
		RunE:  c.sites,
	}
	command.Flags().BoolVarP(&c.showBindable, "bindable", "b", false, "Show bindable sites")
	command.Flags().StringVarP(&c.filter, "filter", "", "",
		"Filter sites. Only show sites which name / url / comment contain this string")
	return command
}

func (c *iyuuSitesOptions) sites(cmd *cobra.Command, args []string) error {
	httpClient, err := c.session.HTTPClient()
	if err != nil {
		return err
	}
	if c.showBindable {
		bindableSites, err := iyuu.IyuuApiGetRecommendSites(httpClient, c.session.Config.Get().GetIyuuDomain())
		if err != nil {
			return fmt.Errorf("failed to get iyuu bindable sites: %w", err)
		}
		fmt.Printf("%-20s  %7s  %20s  %-s\n", "SiteName", "SiteId", "BindParams", "Comment")
		for _, site := range bindableSites {
			if c.filter != "" && (!util.ContainsI(site.Site, c.filter) && fmt.Sprint(site.Id) != c.filter) {
				continue
			}
			fmt.Printf("%-20s  %7d  %20s  %-s\n", site.Site, site.Id, site.Bind_check, site.Nickname)
		}
		return nil
	}

	log.Tracef("iyuu token: %s", c.session.Config.Get().IyuuToken)
	if c.session.Config.Get().IyuuToken == "" {
		return fmt.Errorf("you must config iyuuToken in ptool.toml to use iyuu functions")
	}

	iyuuApiSites, err := iyuu.IyuuApiSites(httpClient, c.session.Config.Get().GetIyuuDomain(), c.session.Config.Get().IyuuToken)
	if err != nil {
		return fmt.Errorf("failed to get iyuu sites: %w", err)
	}
	iyuuSites := util.Map(iyuuApiSites, func(site *iyuu.IyuuApiSite) iyuu.Site {
		return site.ToSite()
	})
	log.Printf("Iyuu sites: len(sites)=%v\n", len(iyuuSites))
	iyuu2LocalSiteMap := iyuu.GenerateIyuu2LocalSiteMap(iyuuSites, c.session.Config.Get().SitesEnabled, c.session.Sites)
	if c.filter == "" {
		fmt.Printf("<all iyuu supported sites (%d). To narrow, use '--filter string' flag>\n", len(iyuuSites))
	} else {
		fmt.Printf("<iyuu supported sites. Applying '%s' filter>\n", c.filter)
	}
	fmt.Printf("%-10s  %-15s  %-6s  %-15s  %-30s  %-25s\n",
		"IyuuName", "IyuuSite", "IyuuId", "PtoolSite", "IyuuSiteUrl", "IyuuDlPage")
	for _, iyuuSite := range iyuuSites {
		if iyuu2LocalSiteMap[iyuuSite.Sid] == "" {
			continue
		}
		if c.filter != "" && !iyuuSite.MatchFilter(c.filter) {
			continue
		}
		util.PrintStringInWidth(os.Stdout, iyuuSite.Nickname, 10, true)
		fmt.Printf("  %-15s  %-6d  %-15s  %-30s  %-25s\n", iyuuSite.Name, iyuuSite.Sid,
			iyuu2LocalSiteMap[iyuuSite.Sid], iyuuSite.Url, iyuuSite.DownloadPage)
	}
	for _, iyuuSite := range iyuuSites {
		if iyuu2LocalSiteMap[iyuuSite.Sid] != "" {
			continue
		}
		if c.filter != "" && !iyuuSite.MatchFilter(c.filter) {
			continue
		}
		util.PrintStringInWidth(os.Stdout, iyuuSite.Nickname, 10, true)
		fmt.Printf("  %-15s  %-6d  %-15s  %-30s  %-25s\n", iyuuSite.Name, iyuuSite.Sid,
			"X (None)", iyuuSite.Url, iyuuSite.DownloadPage)
	}
	return nil
}
