package sitecmd

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strings"
	"text/template"
	"time"

	"github.com/influxdata/go-prompt"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/site"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/util/templates"
)

type searchOptions struct {
	session            *app.Session
	baseUrl            string
	dense              bool
	excludes           string
	filter             string
	format             string
	includes           []string
	largestFlag        bool
	maxResults         int64
	maxTorrentSizeStr  string
	minSeeders         int64
	minTorrentSizeStr  string
	newestFlag         bool
	perSiteMaxResults  int64
	publishedAfterStr  string
	publishedBeforeStr string
	showIdOnly         bool
	showJson           bool
}

func newSearchCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &searchOptions{
		session:  session,
		includes: []string{},
	}
	command := &cobra.Command{
		Use:   "search {siteOrGroups} {keyword}...",
		Short: "Search torrents by keyword in sites.",
		Long: `Search torrents by keyword in sites.
{siteOrGroups}: Comma-separated list of sites or groups. Use "_all" to search all sites.

By default, it displays found torrents of site in the list, which has several fields like "Name" and "Free".

The "Name" field by default displays the truncated prefix of the torrent name in site.
If "--dense" flag is set, it will instead display the full name of the torrent as well as it's description and tags.

The "Free" field displays some icon texts:
* ✓ : Torrent is free leech.
* $ : Torrent is paid. It will cost you bonus points when first time downloading it or announcing it in client.
* 2.0 : Torrent counts uploading as double.
* (1d12h) (e.g.) : The remaining time of torrent discount (free or 2.0 uploading).
* N : Neutral torrent, does not count uploading / downloading / bonus points.
* Z : Zero-traffic torrent, does not count uploading / downloading.

The "P" (progress) field also displays some icon texts:
- If you have never downloaded this torrent before, displays a "-".
- If you had ever downloaded or seeded this torrent before, display a "✓".
- If you are currently downloading or seeding this torrent, display a "*%".

You can also customize the output format of search result torrent using "--format string" flag.
The data passed to the template is the "site.Torrent" struct:

// https://github.com/sagan/ptool/blob/master/site/site.go
type Torrent struct {
	Name               string
	Description        string
	Id                 string // optional torrent id in the site
	InfoHash           string
	DownloadUrl        string
	DownloadMultiplier float64
	UploadMultiplier   float64
	DiscountEndTime    int64
	Time               int64 // torrent timestamp
	Size               int64
	IsSizeAccurate     bool
	Seeders            int64
	Leechers           int64
	Snatched           int64
	HasHnR             bool     // true if has any type of HR
	IsActive           bool     // true if torrent is or had ever been downloaded / seeding
	IsCurrentActive    bool     // true if torrent is currently downloading / seeding. If true, so will be IsActive
	Paid               bool     // "付费"种子: (第一次)下载或汇报种子时扣除魔力/积分
	Bought             bool     // 适用于付费种子：已购买
	Neutral            bool     // 中性种子：不计算上传、下载、做种魔力
	Tags               []string // labels, e.g. category and other meta infos.
}

The render result is trim spaced.
E.g. '--format "{{.Id}} {{.Name}} {{.Size}}"'

If "--json" flag is set, it prints the whole search result (found torrents
along with search meta data) in json object format instead.`,
		Args: cobra.MatchAll(cobra.MinimumNArgs(2), cobra.OnlyValidArgs),
		RunE: c.search,
	}
	command.Flags().BoolVarP(&c.dense, "dense", "d", false, "Dense mode: show full torrent title & subtitle")
	command.Flags().BoolVarP(&c.largestFlag, "largest", "l", false, "Sort search result by torrent size in desc order")
	command.Flags().BoolVarP(&c.newestFlag, "newest", "n", false, "Sort search result by torrent time in desc order")
	command.Flags().BoolVarP(&c.showJson, "json", "", false, "Show output in json format")
	command.Flags().BoolVarP(&c.showIdOnly, "show-id-only", "", false, "Output found torrent ids only")
	command.Flags().Int64VarP(&c.maxResults, "max-results", "", 100,
		"Number limit of search result of all sites combined. -1 == no limit")
	command.Flags().Int64VarP(&c.perSiteMaxResults, "per-site-max-results", "", -1,
		"Number limit of search result of any single site. -1 == no limit")
	command.Flags().StringVarP(&c.baseUrl, "base-url", "", "",
		`Manually set the base url of search page. "%s" can be used as search keyboard placeholder. `+
			`E.g. "special.php", "adult.php?incldead=1&search=%s"`)
	command.Flags().Int64VarP(&c.minSeeders, "min-seeders", "", 1,
		"Skip torrent with seeders less than (<) this value. -1 == no limit")
	command.Flags().StringVarP(&c.minTorrentSizeStr, "min-torrent-size", "", "-1", constants.HELP_ARG_MIN_TORRENT_SIZE)
	command.Flags().StringVarP(&c.maxTorrentSizeStr, "max-torrent-size", "", "-1", constants.HELP_ARG_MAX_TORRENT_SIZE)
	command.Flags().StringVarP(&c.publishedAfterStr, "published-after", "", "",
		`Only showing torrent that was published after (>=) this time. `+constants.HELP_ARG_TIMES)
	command.Flags().StringVarP(&c.publishedBeforeStr, "published-before", "", "",
		`Only showing torrent that was published before (<) this time. `+constants.HELP_ARG_TIMES)
	command.Flags().StringVarP(&c.filter, "filter", "", "", "Filter search result additionally by title or subtitle")
	command.Flags().StringVarP(&c.format, "format", "", "", `Set the output format of each site torrent. `+
		`Available variable placeholders: {{.Id}}, {{.Size}} and more. `+constants.HELP_ARG_TEMPLATE)
	command.Flags().StringArrayVarP(&c.includes, "include", "", nil,
		"Comma-separated list that ONLY torrent which title or subtitle contains any one in the list will be included. "+
			"Can be provided multiple times, in which case every list MUST be matched")
	command.Flags().StringVarP(&c.excludes, "exclude", "", "",
		"Comma-separated list that torrent which title or subtitle contains any one in the list will be skipped")
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			return nil
		}
		if info.LastArgIndex != 1 {
			return nil
		}
		return completions.SiteOrGroupArg(info.MatchingPrefix)
	})
	return command
}

type SearchResult struct {
	site     string
	torrents []*site.Torrent
	err      error
}

func (c *searchOptions) search(cmd *cobra.Command, args []string) error {
	var err error
	if util.CountNonZeroVariables(c.showIdOnly, c.showJson, c.format) > 1 {
		return fmt.Errorf("--json, --show-id-only, --format flags are NOT compatible")
	}
	var includesList [][]string
	for _, include := range c.includes {
		includesList = append(includesList, util.SplitCsv(include))
	}
	excludesList := util.SplitCsv(c.excludes)
	minTorrentSize, _ := util.RAMInBytes(c.minTorrentSizeStr)
	maxTorrentSize, _ := util.RAMInBytes(c.maxTorrentSizeStr)
	now := time.Now()
	var publishedAfter, publishedBefore int64
	if c.publishedAfterStr != "" {
		publishedAfter, err = util.ParseTimeWithNow(c.publishedAfterStr, nil, now)
		if err != nil {
			return fmt.Errorf("invalid published-after: %w", err)
		}
	}
	if c.publishedBeforeStr != "" {
		publishedBefore, err = util.ParseTimeWithNow(c.publishedBeforeStr, nil, now)
		if err != nil {
			return fmt.Errorf("invalid published-before: %w", err)
		}
	}

	sitenames := c.session.Config.ParseGroupAndOtherNames(util.SplitCsv(args[0])...)
	keyword := strings.Join(args[1:], " ")
	siteInstancesMap := map[string]site.Site{}
	var outputTemplate *template.Template
	if c.format != "" {
		if outputTemplate, err = templates.GetTemplate(c.format); err != nil {
			return fmt.Errorf("invalid format template: %v", err)
		}
	}

	for _, sitename := range sitenames {
		siteInstance, err := c.session.Sites.CreateSite(sitename)
		if err != nil {
			return fmt.Errorf("failed to create site %s: %w", sitename, err)
		}
		siteInstancesMap[sitename] = siteInstance
	}
	ch := make(chan SearchResult, len(sitenames))
	for _, sitename := range sitenames {
		go func(sitename string) {
			torrents, err := siteInstancesMap[sitename].SearchTorrents(keyword, c.baseUrl)
			ch <- SearchResult{sitename, torrents, err}
		}(sitename)
	}

	torrents := []*site.Torrent{}
	errorStr := ""
	cntSuccessSites := int64(0)
	cntNoResultSites := int64(0)
	cntErrorSites := int64(0)
	cntTorrents := int64(0)
	for range sitenames {
		searchResult := <-ch
		if searchResult.err != nil {
			cntErrorSites++
			errorStr += fmt.Sprintf("failed to search site %s: %v", searchResult.site, searchResult.err)
		} else if len(searchResult.torrents) == 0 {
			cntNoResultSites++
		} else {
			cntSuccessSites++
			cntTorrents += int64(len(searchResult.torrents))
			siteTorrents := searchResult.torrents
			if c.largestFlag {
				sort.Slice(siteTorrents, func(i, j int) bool {
					if siteTorrents[i].Size != siteTorrents[j].Size {
						return siteTorrents[i].Size > siteTorrents[j].Size
					}
					return siteTorrents[i].Seeders > siteTorrents[j].Seeders
				})
			}
			if c.perSiteMaxResults >= 0 && len(siteTorrents) > int(c.perSiteMaxResults) {
				siteTorrents = siteTorrents[:c.perSiteMaxResults]
			}
			for _, torrent := range siteTorrents {
				if c.minSeeders >= 0 && torrent.Seeders < c.minSeeders ||
					minTorrentSize > 0 && torrent.Size < minTorrentSize ||
					maxTorrentSize > 0 && torrent.Size > maxTorrentSize ||
					publishedAfter > 0 && torrent.Time < publishedAfter ||
					publishedBefore > 0 && torrent.Time >= publishedBefore ||
					c.filter != "" && !torrent.MatchFilter(c.filter) ||
					!torrent.MatchFiltersAndOr(includesList) ||
					torrent.MatchFiltersOr(excludesList) {
					continue
				}
				torrents = append(torrents, torrent)
			}
		}
	}
	if c.largestFlag {
		sort.Slice(torrents, func(i, j int) bool {
			if torrents[i].Size != torrents[j].Size {
				return torrents[i].Size > torrents[j].Size
			}
			return torrents[i].Seeders > torrents[j].Seeders
		})
	} else if c.newestFlag {
		sort.Slice(torrents, func(i, j int) bool {
			if torrents[i].Time != torrents[j].Time {
				return torrents[i].Time > torrents[j].Time
			}
			return torrents[i].Seeders > torrents[j].Seeders
		})
	}
	if c.maxResults >= 0 && len(torrents) > int(c.maxResults) {
		torrents = torrents[:c.maxResults]
	}
	if outputTemplate != nil {
		for _, torrent := range torrents {
			buf := &bytes.Buffer{}
			if err := outputTemplate.Execute(buf, torrent); err == nil {
				fmt.Println(strings.TrimSpace(buf.String()))
			} else {
				log.Errorf("Torrent render error: %v", err)
			}
		}
		return nil
	} else if c.showJson {
		data := map[string]any{
			"successSites":  cntSuccessSites,
			"noResultSites": cntNoResultSites,
			"errorSites":    cntErrorSites,
			"errors":        errorStr,
			"torrents":      torrents,
		}
		return util.PrintJson(os.Stdout, data)
	} else if c.showIdOnly {
		for _, torrent := range torrents {
			fmt.Printf("%s\n", torrent.Id)
		}
		return nil
	}
	fmt.Printf("// Done searching %d sites. Success / NoResult / Error sites: %d / %d / %d. "+
		"Showing %d results filtered from %d hits\n", cntSuccessSites+cntErrorSites+cntNoResultSites, cntSuccessSites,
		cntNoResultSites, cntErrorSites, len(torrents), cntTorrents)
	if errorStr != "" {
		log.Warnf("Errors encountered: %s", errorStr)
	}
	fmt.Printf("\n")
	site.PrintTorrents(os.Stdout, torrents, "", now.Unix(), false, c.dense, nil)
	return nil
}
