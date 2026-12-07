package configcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cookiecloud"
)

func newCookiecloudGetCommand(session *app.Session) *cobra.Command {
	var opts cookiecloud.GetOptions
	command := &cobra.Command{
		Use:   "get {site | group | domain | url}...",
		Short: "Get cookie for sites or domains from data of cookiecloud servers.",
		Long: `Get cookie for sites or domains from data of cookiecloud servers.
Each arg can be a site or group name, a domain (or IP), or a url. It will query cookiecloud servers
and display all found cookies of the corresponding arg in list.

If --all flag is NOT set (the default case), only cookies which path attribute constitutes the prefix of
the url's path will be included (in the case of arg being a domain or IP, it's path is assumed to be "/").
If --all flag is set, all cookies associated with the domain of arg will be included, the result is only
useful / meanful in the case of "js" format.

By default it will show site cookies in http request "Cookie" header format.
If --format flag is set to "js", it will show cookies in a JavaScript "document.cookie=''" code snippet format,
which is suitable for pasting to the browser developer console to set the cookies of corresponding site.`,
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: func(command *cobra.Command, args []string) error {
			return cookiecloud.Get(args, opts, cookiecloudEnv(session, command))
		},
	}
	cli.AddEnumFlagP(command, &opts.Format, "format", "", &cli.EnumFlag{
		Description: "Cookies output format",
		Options: [][2]string{
			{"http", `http request "Cookie" header`},
			{"js", `JavaScript 'document.cookie=""' code snippet`},
		},
	})
	command.Flags().BoolVarP(&opts.ShowAll, "all", "a", false,
		"Show all cookies associated with the domain (no path checking)")
	command.Flags().BoolVarP(&opts.CheckSite, "check", "", false,
		`If arg is a sitename, check the validity of it's cookie. `+
			`Valid and invalid cookie will display a "✓" or "✕" flag respectively. `+
			`Note it will stop when the cookie of a site from any CookieCloud profile successed, `+
			`skip checking remaining cookies of that site that are fetched from other CookieCloud profiles`)
	command.Flags().StringVarP(&opts.Profile, "profile", "", "",
		"Comma-separated list. Set the used cookiecloud profile name(s). "+
			"If not set, All cookiecloud profiles in config will be used")
	return command
}
