package cookiecloud

import (
	"fmt"

	"github.com/sagan/ptool/internal/util"
)

type StatusOptions struct {
	Profile string
}

func Status(opts StatusOptions, env Environment) error {
	errorCnt := int64(0)
	cookiecloudProfiles := ParseProfile(env.Config, opts.Profile)
	if len(cookiecloudProfiles) == 0 {
		return fmt.Errorf("no cookiecloud profile specified or found")
	}
	for _, profile := range cookiecloudProfiles {
		data, err := GetCookiecloudData(env.Network.Diagnostics, profile.Server, profile.Uuid, profile.Password,
			env.Network.EffectiveProxy(profile.Proxy), util.FirstNonZeroIntegerArg(env.Network.Timeout, profile.Timeout))
		if err != nil {
			fmt.Fprintf(env.Output, "✕cookiecloud server %s (uuid %s) test failed: %v\n",
				util.ParseUrlHostname(profile.Server), profile.Uuid, err)
			errorCnt++
		} else {
			fmt.Fprintf(env.Output, "✓cookiecloud server %s (uuid %s) test ok: cookies of %d domains found\n",
				util.ParseUrlHostname(profile.Server), profile.Uuid, len(data.Cookie_data))
		}
	}
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
