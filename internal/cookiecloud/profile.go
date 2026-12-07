package cookiecloud

import (
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/util"
)

func ParseProfile(store *config.Store, profile string) []*config.CookiecloudConfigStruct {
	cookiecloudProfiles := []*config.CookiecloudConfigStruct{}
	if profile == "" {
		for _, profile := range store.Get().Cookieclouds {
			if profile.Disabled {
				continue
			}
			cookiecloudProfiles = append(cookiecloudProfiles, profile)
		}
	} else {
		names := util.SplitCsv(profile)
		for _, name := range names {
			profile := store.GetCookiecloudConfig(name)
			if profile != nil {
				cookiecloudProfiles = append(cookiecloudProfiles, profile)
			}
		}
	}
	return cookiecloudProfiles
}
