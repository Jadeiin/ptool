package cookiecloud

import (
	"fmt"
	"slices"
	"strings"

	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/util"
)

type SyncOptions struct {
	Force    bool
	Profile  string
	SiteFlag string
}

type siteCheckResult struct {
	sitename string
	url      string
	flag     int
	msg      string
}

func Sync(opts SyncOptions, env Environment) error {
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
	var sitenames []string
	if opts.SiteFlag == "" {
		sitenames = []string{}
		for _, site := range env.Config.Get().SitesEnabled {
			sitenames = append(sitenames, site.GetName())
		}
	} else {
		sitenames = env.Config.ParseGroupAndOtherNames(util.SplitCsv(opts.SiteFlag)...)
	}

	updatesites := []*config.SiteConfigStruct{}
	// sitename => flag.
	// flag: 0 - 初始；1 - 当前配置cookie有效；2 - 站点不存在或当前无法访问；3-当前配置cookie无效；4-已更新cookie;
	// 5-该网站不使用 cookie 鉴权(跳过)。
	var siteFlags = make(map[string]int)
	var siteUrls = make(map[string]string)
	ch := make(chan *siteCheckResult, len(sitenames))
	for _, sitename := range sitenames {
		go func(sitename string, ch chan<- *siteCheckResult) {
			siteconfig := env.Config.GetSiteConfig(sitename)
			if siteconfig == nil {
				ch <- &siteCheckResult{
					sitename: sitename,
					flag:     2,
					msg:      "site not found in config",
				}
				return
			}
			if siteconfig.Dead || siteconfig.NoCookie {
				ch <- &siteCheckResult{
					sitename: sitename,
					flag:     5,
					msg:      "site is dead or does not use cookie",
				}
				return
			}
			siteInstance, closeProbe, err := env.Sites.CreateTemporarySite(sitename, siteconfig)
			if err != nil {
				ch <- &siteCheckResult{
					sitename: sitename,
					flag:     3,
					msg:      fmt.Sprintf("site current cookie is invalid (create instance err: %v)", err),
				}
				return
			}
			log.Tracef("Checking site %s", sitename)
			sitestatus, err := siteInstance.GetStatus()
			closeProbe()
			if err != nil {
				if util.AsNetworkError(err) {
					ch <- &siteCheckResult{
						sitename: sitename,
						url:      siteInstance.GetSiteConfig().Url,
						flag:     2,
						msg:      fmt.Sprintf("site is inaccessible currently (get status error: %v)", err),
					}
				} else {
					ch <- &siteCheckResult{
						sitename: sitename,
						url:      siteInstance.GetSiteConfig().Url,
						flag:     3,
						msg:      fmt.Sprintf("site current cookie is invalid (get status error: %v)", err),
					}
				}
			} else if !sitestatus.IsOk() {
				ch <- &siteCheckResult{
					sitename: sitename,
					url:      siteInstance.GetSiteConfig().Url,
					flag:     3,
					msg:      "site status is not OK (cookie may be invalid)",
				}
			} else {
				ch <- &siteCheckResult{
					sitename: sitename,
					url:      siteInstance.GetSiteConfig().Url,
					flag:     1,
					msg:      fmt.Sprintf("site current cookie is valid (username: %s)", sitestatus.UserName),
				}
			}
		}(sitename, ch)
	}
	for i := 0; i < len(sitenames); i++ {
		result := <-ch
		symbol := ""
		switch result.flag {
		case 1:
			symbol = "✓"
		case 2:
			symbol = "!"
		case 3:
			symbol = "✕"
		case 5:
			symbol = "-"
		}
		siteFlags[result.sitename] = result.flag
		siteUrls[result.sitename] = result.url
		log.Infof("%s site %s: %s // remaining sites: %d", symbol, result.sitename, result.msg, len(sitenames)-i-1)
	}
	nowStr := util.FormatTime(util.Now())
	for _, sitename := range sitenames {
		if siteFlags[sitename] != 3 {
			continue
		}
		siteconfig := env.Config.GetSiteConfig(sitename)
		for _, cookiecloudData := range cookiecloudDatas {
			if cookiecloudData.Sites != nil &&
				!slices.Contains(env.Config.ParseGroupAndOtherNames(cookiecloudData.Sites...), sitename) {
				continue
			}
			newcookie, rawCookies, err := cookiecloudData.Data.GetEffectiveCookie(siteUrls[sitename], false, "http")
			if newcookie == "" || !slices.ContainsFunc(rawCookies, func(rc *Cookie) bool {
				return !rc.IsCDN()
			}) {
				log.Debugf("No cookie found for %s site from cookiecloud %s (url=%s, error: %v)",
					sitename, cookiecloudData.Label, siteUrls[sitename], err)
				continue
			}
			log.Debugf("Found cookie for %s sitename from cookiecloud %s", sitename, cookiecloudData.Label)
			newsiteconfig := &config.SiteConfigStruct{}
			util.Assign(newsiteconfig, siteconfig, nil)
			newsiteconfig.Cookie = newcookie
			siteInstance, closeProbe, err := env.Sites.CreateTemporarySite(sitename, newsiteconfig)
			if err != nil {
				log.Debugf("Site %s new cookie from cookiecloud %s is invalid (create instance error: %v",
					sitename, cookiecloudData.Label, err)
				continue
			}
			sitestatus, err := siteInstance.GetStatus()
			closeProbe()
			if err != nil {
				log.Debugf("Site %s new cookie from cookiecloud %s is invalid (status error=%v)",
					sitename, cookiecloudData.Label, err)
				continue
			}
			if !sitestatus.IsOk() {
				log.Debugf("Site %s new cookie from cookiecloud %s is invalid (invalid status)",
					sitename, cookiecloudData.Label)
				continue
			}
			log.Infof("✓✓site %s new cookie from cookiecloud %s is OK (username: %s)",
				sitename, cookiecloudData.Label, sitestatus.UserName)
			siteFlags[sitename] = 4
			newsiteconfig.AutoComment = fmt.Sprintf(
				`cookie updated by "ptool cookiecloud sync" at %s from cookiecloud %s`,
				nowStr, cookiecloudData.Label)
			updatesites = append(updatesites, newsiteconfig)
			break
		}
	}
	sitesValid := []string{}
	sitesInaccessible := []string{}
	sitesInvalid := []string{}
	sitesUpdated := []string{}
	sitesSkip := []string{}
	for sitename, siteflag := range siteFlags {
		switch siteflag {
		case 1:
			sitesValid = append(sitesValid, sitename)
		case 2:
			sitesInaccessible = append(sitesInaccessible, sitename)
		case 3:
			sitesInvalid = append(sitesInvalid, sitename)
		case 4:
			sitesUpdated = append(sitesUpdated, sitename)
		case 5:
			sitesSkip = append(sitesSkip, sitename)
		}
	}

	fmt.Fprintf(env.Output, "Summary (all %d sites):\n", len(sitenames))
	fmt.Fprintf(env.Output, "✓Sites current-cookie-valid (%d): %s\n", len(sitesValid), strings.Join(sitesValid, ", "))
	fmt.Fprintf(env.Output, "!Sites inaccessible-now (%d): %s\n", len(sitesInaccessible), strings.Join(sitesInaccessible, ", "))
	fmt.Fprintf(env.Output, "✕Sites invalid-cookie (no new valid cookie found) (%d): %s\n",
		len(sitesInvalid), strings.Join(sitesInvalid, ", "))
	fmt.Fprintf(env.Output, "-Sites skipped (%d): %s\n", len(sitesSkip), strings.Join(sitesSkip, ", "))
	fmt.Fprintf(env.Output, "✓✓Sites success-with-new-cookie (%d): %s\n", len(sitesUpdated), strings.Join(sitesUpdated, ", "))

	fmt.Fprintf(env.Output, "\n")
	if len(updatesites) > 0 {
		configFile := env.Config.Path()
		if !opts.Force && !env.Confirm(fmt.Sprintf(
			"Will update the config file (%s). Be aware that all existing comments will be LOST", configFile)) {
			return fmt.Errorf("abort")
		}
		err := env.ApplySites(updatesites)
		if err == nil {
			fmt.Fprintf(env.Output, "Successfully update config file %s\n", configFile)
			return nil
		} else {
			return fmt.Errorf("failed to update config file %s : %w", configFile, err)
		}
	} else {
		fmt.Fprintf(env.Output, "!No new cookie found for any site\n")
	}

	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
