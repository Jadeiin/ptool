package sitecmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/site/catalog"
	"github.com/sagan/ptool/internal/util"
)

type sitesOptions struct {
	filter   string
	showAll  bool
	showJson bool
}

func newSitesCommand() *cobra.Command {
	c := &sitesOptions{}
	command := &cobra.Command{
		Use:   "sites [--filter filter]",
		Short: "Show internal supported PT sites list which can be used with this software.",
		Long: `Show internal supported PT sites list which can be used with this software.
By default it does NOT display obsolete / legacy site that is currently / already dead,
unless --all flag is set.`,
		Args: cobra.MatchAll(cobra.ExactArgs(0), cobra.OnlyValidArgs),
		RunE: c.sites,
	}
	command.Flags().BoolVarP(&c.showJson, "json", "", false, "Show output in json format")
	command.Flags().BoolVarP(&c.showAll, "all", "a", false, "Show all sites (including dead / obsolete / legacy sites)")
	command.Flags().StringVarP(&c.filter, "filter", "", "",
		"Filter sites. Only show sites which name / url / comment contain this string")
	command.AddCommand(
		newSitesShowCommand(),
	)
	return command
}

func (c *sitesOptions) sites(cmd *cobra.Command, args []string) error {
	if c.showJson {
		siteDatas := []map[string]any{}
		for _, name := range catalog.SITENAMES {
			if c.filter != "" && !catalog.SITES[name].MatchFilter(c.filter) {
				continue
			}
			siteData := util.StructToMap(*catalog.SITES[name], true, false)
			siteData["name"] = name
			siteDatas = append(siteDatas, siteData)
		}
		util.PrintJson(os.Stdout, siteDatas)
		return nil
	}
	fmt.Printf("<internal supported sites by this program (dead: X; globalHnR: !)>\n")
	if c.filter == "" {
		fmt.Printf(`<to filter, use "--filter string" flag>` + "\n")
	} else {
		fmt.Printf("<applying filter '%s'>\n", c.filter)
	}
	fmt.Printf("%-15s  %-15s  %-30s  %13s  %-5s  %s\n", "Type", "Aliases", "Url", "Schema", "Flags", "Comment")
	for _, name := range catalog.SITENAMES {
		siteInfo := catalog.SITES[name]
		if siteInfo.Dead && !c.showAll {
			continue
		}
		if c.filter != "" && !siteInfo.MatchFilter(c.filter) {
			continue
		}
		flags := []string{}
		if siteInfo.Dead {
			flags = append(flags, "X")
		}
		if siteInfo.GlobalHnR {
			flags = append(flags, "!")
		}
		fmt.Printf("%-15s  %-15s  %-30s  %13s  %-5s  %s\n", name, strings.Join(siteInfo.Aliases, ","),
			siteInfo.Url, siteInfo.Type, strings.Join(flags, ""), siteInfo.Comment)
	}
	return nil
}
