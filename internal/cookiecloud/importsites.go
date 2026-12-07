package cookiecloud

import (
	"fmt"
	"slices"
	"strings"

	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/site/catalog"
	"github.com/sagan/ptool/internal/util"
)

type ImportOptions struct {
	Force           bool
	NoCheck         bool
	Profile         string
	SiteImpersonate string
	SiteJa3         string
	SiteProxy       string
	SiteUa          string
}

func Import(opts ImportOptions, env Environment) error {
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
				Data:  data,
			})
		}
	}
	if len(cookiecloudDatas) == 0 {
		return fmt.Errorf("no cookiecloud server can be connected")
	}

	addSites := []*config.SiteConfigStruct{}
	tplExistingFlags := map[string]bool{}
	for _, tplname := range catalog.SITENAMES {
		tplInfo := catalog.SITES[tplname]
		for _, site := range env.Config.Get().Sites {
			if site.Type == tplname || slices.Contains(tplInfo.Aliases, site.Type) {
				tplExistingFlags[tplname] = true
				break
			}
		}
		if sitename, _ := env.Sites.GuessSiteByDomain(util.ParseUrlHostname(tplInfo.Url), ""); sitename != "" {
			tplExistingFlags[tplname] = true
		}
	}
	nowStr := util.FormatTime(util.Now())
	for _, cookiecloudData := range cookiecloudDatas {
		for _, tplname := range catalog.SITENAMES {
			if tplExistingFlags[tplname] {
				continue
			}
			if catalog.SITES[tplname].Dead || catalog.SITES[tplname].NoCookie {
				log.Debugf("Internal site %s is dead or does not use cookie authorization, skip it", tplname)
				continue
			}
			cookie, rawCookies, _ := cookiecloudData.Data.GetEffectiveCookie(catalog.SITES[tplname].Url, false, "http")
			if cookie == "" || !slices.ContainsFunc(rawCookies, func(rc *Cookie) bool {
				return !rc.IsCDN()
			}) {
				continue
			}
			newsiteconfig := &config.SiteConfigStruct{Type: tplname, Cookie: cookie, Proxy: opts.SiteProxy,
				Impersonate: opts.SiteImpersonate, UserAgent: opts.SiteUa, Ja3: opts.SiteJa3}
			if !opts.NoCheck {
				siteInstance, closeProbe, err := env.Sites.CreateTemporarySite(tplname, newsiteconfig)
				if err != nil {
					log.Debugf("New Site %s from cookiecloud %s is invalid (create instance error: %v",
						tplname, cookiecloudData.Label, err)
					continue
				}
				sitestatus, err := siteInstance.GetStatus()
				closeProbe()
				if err != nil {
					log.Debugf("New Site %s from cookiecloud %s is invalid (status error=%v)",
						tplname, cookiecloudData.Label, err)
					continue
				}
				if !sitestatus.IsOk() {
					log.Debugf("New Site %s from cookiecloud %s is invalid (invalid status)",
						tplname, cookiecloudData.Label)
					continue
				}
				log.Infof("✓✓New site %s from cookiecloud %s is valid (username: %s)",
					tplname, cookiecloudData.Label, sitestatus.UserName)
			}
			sitename := ""
			if env.Config.GetSiteConfig(tplname) != nil {
				i := 1
				for {
					sitename = fmt.Sprint(tplname, i)
					if env.Config.GetSiteConfig(sitename) == nil {
						break
					}
					i++
				}
			}
			log.Infof("Add new site type=%s, name=%s", tplname, sitename)
			addSites = append(addSites, &config.SiteConfigStruct{
				Name:   sitename,
				Type:   tplname,
				Cookie: cookie,
				AutoComment: fmt.Sprintf(`imported by "ptool cookiecloud import" at %s from cookiecloud %s`,
					nowStr, cookiecloudData.Label),
			})
			tplExistingFlags[tplname] = true
		}
	}

	if len(addSites) > 0 {
		fmt.Fprintf(env.Output, "✓new sites found (%d): %s\n", len(addSites),
			strings.Join(util.Map(addSites, func(site *config.SiteConfigStruct) string {
				sitename := site.Type
				if site.Name != "" {
					sitename = fmt.Sprintf("%s (as %s)", sitename, site.Name)
				}
				return sitename
			}), ", "))
		configFile := env.Config.Path()
		if !opts.Force && !env.Confirm(
			fmt.Sprintf("Will update the config file (%s). Be aware that all existing comments will be LOST",
				configFile)) {
			return fmt.Errorf("abort")
		}
		err := env.ApplySites(addSites)
		if err == nil {
			fmt.Fprintf(env.Output, "Successfully update config file %s\n", configFile)
			return nil
		} else {
			return fmt.Errorf("failed to update config file %s : %w", configFile, err)
		}
	} else {
		fmt.Fprintf(env.Output, "!No new sites found in cookiecloud datas\n")
	}

	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
