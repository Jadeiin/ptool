package catalog

import (
	"net/url"
	"regexp"

	"github.com/sagan/ptool/internal/util"
)

// public Bittorrent sites. add cmd supports adding torrent url of these sites

type PublicBittorrentSite struct {
	Name                    string
	Domains                 []string // first one of Domains is considered as primary domain
	TrackerDomains          []string
	TorrentDownloadUrl      string         // placeholders: {{origin}}, {{domain}}, {{id}}
	TorrentUrlIdRegexp      *regexp.Regexp // extract torrent id (in "id" subgroup) from url
	TorrentDownloadInterval int64          // min interval between downloading 2 torrents (miliseconds)
}

var (
	PublicSites = []*PublicBittorrentSite{
		{
			Name:    "nyaa",
			Domains: []string{"sukebei.nyaa.si", "nyaa.si"},
			// https://sukebei.nyaa.si/upload
			// https://nyaa.si/upload
			TrackerDomains:          []string{"sukebei.tracker.wf", "nyaa.tracker.wf"},
			TorrentUrlIdRegexp:      regexp.MustCompile(`\bview/(?P<id>\d+)\b`),
			TorrentDownloadUrl:      `{{origin}}/download/{{id}}.torrent`,
			TorrentDownloadInterval: 5000, // nyaa 限流。每几秒钟内只能下载1个种子
		},
	}
	// site name & domain (main or tracker) => site
	PublicSitesMap = indexPublicSites()
)

func indexPublicSites() map[string]*PublicBittorrentSite {
	sites := make(map[string]*PublicBittorrentSite)
	for _, btsite := range PublicSites {
		sites[btsite.Name] = btsite
		for _, domain := range btsite.Domains {
			sites[domain] = btsite
		}
		for _, domain := range btsite.TrackerDomains {
			sites[domain] = btsite
		}
	}
	return sites
}

// Get a public site by a website or tracker url or domain.
// defaultSite is a site name or domain.
// If none of extraDomainOrUrls matches with a existing site, use defaultSite as fallback.
func GetPublicSite(defaultSite string, extraDomainOrUrls ...string) *PublicBittorrentSite {
	for _, domain := range extraDomainOrUrls {
		if util.IsUrl(domain) {
			if urlObj, err := url.Parse(domain); err != nil {
				continue
			} else {
				domain = urlObj.Hostname()
			}
		}
		if PublicSitesMap[domain] != nil {
			return PublicSitesMap[domain]
		}
	}
	if PublicSitesMap[defaultSite] != nil {
		return PublicSitesMap[defaultSite]
	}
	return nil
}
