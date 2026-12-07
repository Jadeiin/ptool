package cookiecloud

import (
	"fmt"
	"net/url"
	"strings"

	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/site"
	"github.com/sagan/ptool/internal/util"
)

type GetOptions struct {
	CheckSite bool
	Format    string
	Profile   string
	ShowAll   bool
}

func Get(args []string, opts GetOptions, env Environment) error {
	errorCnt := int64(0)
	cookiecloudProfiles := ParseProfile(env.Config, opts.Profile)
	if len(cookiecloudProfiles) == 0 {
		return fmt.Errorf("no cookiecloud profile specified or found")
	}
	cookiecloudDatas := []Ccdata_struct{}
	for _, profile := range cookiecloudProfiles {
		data, err := GetCookiecloudData(env.Network.Diagnostics, profile.Server, profile.Uuid, profile.Password,
			env.Network.EffectiveProxy(profile.Proxy), util.FirstNonZeroIntegerArg(env.Network.Timeout, profile.Timeout))
		if err != nil {
			log.Errorf("Cookiecloud server %s (uuid %s) connection failed: %v\n", profile.Server, profile.Uuid, err)
			errorCnt++
		} else {
			log.Infof("Cookiecloud server %s (uuid %s) connection ok: cookies of %d domains found\n",
				profile.Server, profile.Uuid, len(data.Cookie_data))
			cookiecloudDatas = append(cookiecloudDatas, Ccdata_struct{
				Label: fmt.Sprintf("%s-%s", util.GetUrlDomain(profile.Server), profile.Uuid),
				Sites: profile.Sites,
				Data:  data,
			})
		}
	}
	if len(cookiecloudDatas) == 0 {
		return fmt.Errorf("no cookiecloud server can be connected")
	}
	siteOrDomainOrUrls := env.Config.ParseGroupAndOtherNames(args...)

	successSites := map[string]bool{}
	fmt.Fprintf(env.Output, "%-20s  %-20s  %-5s  %s\n", "Site/Url/Hostname", "CookieCloud", "Flags", "Cookie")
	for _, siteOrDomainOrUrl := range siteOrDomainOrUrls {
		domainOrUrl := ""
		var siteConfig *config.SiteConfigStruct
		if siteConfig = env.Config.GetSiteConfig(siteOrDomainOrUrl); siteConfig != nil {
			siteInstance, err := env.Sites.CreateSite(siteOrDomainOrUrl)
			if err != nil {
				log.Debugf("Failed to create site %s", siteOrDomainOrUrl)
			} else {
				domainOrUrl = util.ParseUrlHostname(siteInstance.GetSiteConfig().Url)
			}
		} else {
			domainOrUrl = siteOrDomainOrUrl
		}
		var cookieScope = domainOrUrl // the valid scope of cookies
		if domainOrUrl == "" {
			fmt.Fprintf(env.Output, "%-20s  %-20s  %-5s  %s\n",
				util.First(util.StringPrefixInWidth(siteOrDomainOrUrl, 20)), "", "", "// Error: empty hostname")
			errorCnt++
			continue
		} else if !util.IsUrl(domainOrUrl) && !util.IsHostname(domainOrUrl) {
			fmt.Fprintf(env.Output, "%-20s  %-20s  %-5s  %s\n",
				util.First(util.StringPrefixInWidth(siteOrDomainOrUrl, 20)), "", "", "// Error: invalid site, url or hostname")
			errorCnt++
			continue
		} else if util.IsUrl(domainOrUrl) {
			urlObj, err := url.Parse(domainOrUrl)
			if err == nil {
				cookieScope = urlObj.Hostname()
				if !opts.ShowAll && urlObj.Path != "/" {
					cookieScope += urlObj.Path
				}
			}
		}
		if opts.ShowAll {
			cookieScope += " <all>"
		}
		for _, cookiecloudData := range cookiecloudDatas {
			cookie, _, _ := cookiecloudData.Data.GetEffectiveCookie(domainOrUrl, opts.ShowAll, opts.Format)
			if cookie == "" {
				log.Debugf("No cookie found for %s in cookiecloud %s", siteOrDomainOrUrl, cookiecloudData.Label)
				continue
			}
			checkFlag := 0
			if opts.CheckSite && siteConfig != nil && !successSites[siteOrDomainOrUrl] && !siteConfig.NoCookie {
				candidate := *siteConfig
				candidate.Cookie = cookie
				checkFlag = 1
				if sitestatus, err := probeCookie(env.Sites, siteOrDomainOrUrl, &candidate); err != nil {
					log.Debugf("Failed to check site %s with cookie from %s: %v", siteOrDomainOrUrl, cookiecloudData.Label, err)
				} else if !sitestatus.IsOk() {
					log.Debugf("Cookie of site %s from cookiecloud %s is invalid", siteOrDomainOrUrl, cookiecloudData.Label)
				} else {
					successSites[siteOrDomainOrUrl] = true
					checkFlag = 2
				}
			}
			cookieStr := cookie + " // " + cookieScope
			var flags []string
			if opts.CheckSite && siteConfig != nil {
				if checkFlag == 0 {
					flags = append(flags, "-")
				} else if checkFlag == 1 {
					flags = append(flags, "✕")
				} else if checkFlag == 2 {
					flags = append(flags, "✓")
				}
			}
			fmt.Fprintf(env.Output, "%-20s  %-20s  %-5s  %s\n", util.First(util.StringPrefixInWidth(siteOrDomainOrUrl, 20)),
				util.First(util.StringPrefixInWidth(cookiecloudData.Label, 20)), strings.Join(flags, ""), cookieStr)
		}
	}

	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}

func probeCookie(sites *site.Manager, name string, settings *config.SiteConfigStruct) (*site.Status, error) {
	instance, closeProbe, err := sites.CreateTemporarySite(name, settings)
	if err != nil {
		return nil, err
	}
	defer closeProbe()
	return instance.GetStatus()
}
