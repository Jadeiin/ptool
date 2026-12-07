package site

import (
	"fmt"
	"slices"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/site/catalog"
	"github.com/sagan/ptool/internal/util"
)

func (m *Manager) GetConfigSiteNameByDomain(domain string) (string, error) {
	return findConfiguredSite(m.config.Get().SitesEnabled, func(site *config.SiteConfigStruct) bool {
		return config.MatchSite(domain, site)
	})
}

func (m *Manager) GetConfigSiteNameByTypes(types ...string) (string, error) {
	return findConfiguredSite(m.config.Get().SitesEnabled, func(site *config.SiteConfigStruct) bool {
		return slices.Contains(types, site.Type)
	})
}

func findConfiguredSite(sites []*config.SiteConfigStruct, match func(*config.SiteConfigStruct) bool) (string, error) {
	var first, last *config.SiteConfigStruct
	for _, site := range sites {
		if match(site) {
			if first == nil {
				first = site
			}
			last = site
		}
	}
	if first == nil {
		return "", nil
	}
	if first != last {
		return "", fmt.Errorf("ambiguous result - multiple sites in config match: names of first and last match: %s, %s",
			first.GetName(), last.GetName())
	}
	return first.GetName(), nil
}

func (m *Manager) GuessSiteByDomain(domain string, defaultSite string) (string, error) {
	if err := m.config.Load(); err != nil {
		return "", err
	}
	// prefer defaultSite
	defaultSiteConfig := m.config.GetSiteConfig(defaultSite)
	if defaultSiteConfig != nil && config.MatchSite(domain, defaultSiteConfig) {
		return defaultSiteConfig.GetName(), nil
	}
	sitename, err := m.GetConfigSiteNameByDomain(domain)
	if sitename != "" || err != nil {
		return sitename, err
	}

	siteTypes := catalog.FindSiteTypesByDomain(domain)
	if defaultSiteConfig != nil && slices.Contains(siteTypes, defaultSiteConfig.Type) {
		return defaultSite, nil
	}
	return m.GetConfigSiteNameByTypes(siteTypes...)
}

// Try to match trackers of a torrent with a site in ptool.toml config file.
// If trackers do NOT match any site in ptool.toml, return "",nil;
// if trackers match with multiple sites in ptool.toml, return "" and an "ambiguous result" error.
func (m *Manager) GuessSiteByTrackers(trackers []string, defaultSite string) (string, error) {
	for _, tracker := range trackers {
		domain := util.GetUrlDomain(tracker)
		if domain == "" {
			continue
		}
		sitename, err := m.GuessSiteByDomain(domain, defaultSite)
		if sitename != "" || err != nil {
			return sitename, err
		}
	}
	return "", nil
}
