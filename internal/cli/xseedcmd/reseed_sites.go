package xseedcmd

import (
	"fmt"
	"sort"

	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/xseed/reseed"
)

type reseedSitesOptions struct {
	session *app.Session
	filter  string
}

func newReseedSitesCommand(session *app.Session) *cobra.Command {
	c := &reseedSitesOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "sites",
		Short: "Show Reseed supported sites.",
		Long:  `Show Reseed supported sites.`,
		RunE:  c.sites,
	}
	command.Flags().StringVarP(&c.filter, "filter", "", "",
		"Filter sites. Only show sites which name / url contain this string")
	return command
}

func (c *reseedSitesOptions) sites(cmd *cobra.Command, args []string) error {
	if c.session.Config.Get().ReseedUsername == "" || c.session.Config.Get().ReseedPassword == "" {
		return fmt.Errorf("you must config reseedUsername & reseedPassword in ptool.toml to use reseed functions")
	}
	httpClient, err := c.session.HTTPClient()
	if err != nil {
		return err
	}
	token, err := reseed.Login(httpClient, c.session.Config.Get().ReseedUsername, c.session.Config.Get().ReseedPassword)
	if err != nil {
		return fmt.Errorf("failed to login to reseed server: %w", err)
	}
	sites, err := reseed.GetSites(httpClient, token)
	if err != nil {
		return fmt.Errorf("failed to get reseed sites: %w", err)
	}
	reseed2LocalMap := reseed.GenerateReseed2LocalSiteMap(sites, c.session.Config.Get().Sites, c.session.Sites)
	sort.Slice(sites, func(i, j int) bool {
		if reseed2LocalMap[sites[i].Name] != "" && reseed2LocalMap[sites[j].Name] == "" {
			return true
		}
		if reseed2LocalMap[sites[i].Name] == "" && reseed2LocalMap[sites[j].Name] != "" {
			return false
		}
		return sites[i].Name < sites[j].Name
	})

	if c.filter == "" {
		fmt.Printf("<all Reseed supported sites (%d). To narrow, use '--filter string' flag>\n", len(sites))
	} else {
		fmt.Printf("<Reseed supported sites. Applying '%s' filter>\n", c.filter)
	}
	fmt.Printf("%-15s  %-15s  %s\n", "ReseedSite", "PtoolSite", "SiteUrl")
	for _, site := range sites {
		localsite := reseed2LocalMap[site.Name]
		if c.filter != "" && !site.MatchFilter(c.filter) && !util.ContainsI(localsite, c.filter) {
			continue
		}
		if localsite == "" {
			localsite = "X (None)"
		}
		fmt.Printf("%-15s  %-15s  %s\n", site.Name, localsite, site.BaseUrl)
	}
	return nil
}
