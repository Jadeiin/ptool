package versioncmd

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/util/impersonateutil"
	"github.com/sagan/ptool/internal/version"
)

type versioncmdOptions struct {
	session     *app.Session
	impersonate string
	showJson    bool
}

func NewCommand(session *app.Session) *cobra.Command {
	c := &versioncmdOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "version",
		Short: "Display ptool version.",
		Long:  `Display ptool version.`,
		Args:  cobra.MatchAll(cobra.ExactArgs(0), cobra.OnlyValidArgs),
		RunE:  c.versioncmd,
	}
	command.Flags().BoolVarP(&c.showJson, "json", "", false, "Show output in json format")
	command.Flags().StringVarP(&c.impersonate, "show-impersonate", "", "", "Show details of specified impersonate and exit")
	return command
}

func (c *versioncmdOptions) versioncmd(cmd *cobra.Command, args []string) error {
	if c.impersonate != "" {
		impersonateProfile := impersonateutil.GetProfile(c.impersonate)
		if impersonateProfile == nil {
			return fmt.Errorf("impersonate '%s' not supported", c.impersonate)
		}
		impersonateProfile.Print()
		return nil
	}
	configFile := c.session.Config.Path()
	output := cmd.OutOrStdout()
	if c.showJson {
		versionStr, versionLabel, _ := strings.Cut(strings.TrimPrefix(version.Version, "v"), "-")
		versionNumbers := strings.Split(versionStr, ".")
		data := map[string]any{
			"Version":               version.Version,
			"VersionMajor":          util.ParseInt(versionNumbers[0]),
			"VersionMinor":          util.ParseInt(versionNumbers[1]),
			"VersionPatch":          util.ParseInt(versionNumbers[2]),
			"VersionLabel":          versionLabel,
			"Date":                  version.Date,
			"Commit":                version.Commit,
			"OsType":                runtime.GOOS,
			"OsArch":                runtime.GOARCH,
			"GoVersion":             runtime.Version(),
			"ConfigFile":            configFile,
			"ConfigDir":             c.session.Config.Dir(),
			"DefaultImpersonate":    impersonateutil.DEFAULT_IMPERSONATE,
			"SupportedImpersonates": impersonateutil.GetAllProfileNames(),
		}
		return util.PrintJson(output, data)
	}
	fmt.Fprintf(output, "ptool %s\n", version.Version)
	fmt.Fprintf(output, "- build/date: %s\n", version.Date)
	fmt.Fprintf(output, "- build/commit: %s\n", version.Commit)
	fmt.Fprintf(output, "- os/type: %s\n", runtime.GOOS)
	fmt.Fprintf(output, "- os/arch: %s\n", runtime.GOARCH)
	fmt.Fprintf(output, "- go/version: %s\n", runtime.Version())
	fmt.Fprintf(output, "- config_file: %s\n", configFile)
	fmt.Fprintf(output, "- config_dir: %s\n", c.session.Config.Dir())
	fmt.Fprintf(output, "- config/default_impersonate: %s\n", impersonateutil.DEFAULT_IMPERSONATE)
	fmt.Fprintf(output, "- config/supported_impersonates: %s, none\n", impersonateutil.GetAllProfileNames())
	return nil
}
