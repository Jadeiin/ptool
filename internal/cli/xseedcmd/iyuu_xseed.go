package xseedcmd

import (
	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/xseed"
)

func newIyuuXseedCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	var opts xseed.IYUUOptions
	command := &cobra.Command{
		Use:   "xseed {client}...",
		Short: "Cross seed using iyuu API.",
		Long: `Cross seed using iyuu API.
By default it will add xseed torrents from All sites unless --include-sites or --exclude-sites flag is set.`,
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: func(command *cobra.Command, args []string) error {
			env, err := xseedEnv(session, command)
			if err != nil {
				return err
			}
			return xseed.RunIYUU(args, opts, env)
		},
	}
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 2 {
			return nil
		}
		if info.LastArgIsFlag {
			return nil
		}
		if info.LastArgIndex != 2 {
			return nil
		}
		return completions.ClientArg(info.MatchingPrefix)
	})
	command.Flags().BoolVarP(&opts.SlowMode, "slow", "", false, "Slow mode. wait after handling each xseed torrent")
	command.Flags().BoolVarP(&opts.DryRun, "dry-run", "d", false, "Dry run. Do NOT actually add xseed torrents to client")
	command.Flags().BoolVarP(&opts.AddPaused, "add-paused", "", false, "Add xseed torrents to client in paused state")
	command.Flags().BoolVarP(&opts.Check, "check", "", false, "Let client do hash checking when adding xseed torrents")
	command.Flags().Int64VarP(&opts.MaxXseedTorrents, "max-torrents", "", -1,
		"Number limit of xseed torrents added. -1 == no limit")
	command.Flags().Int64VarP(&opts.MaxConsecutiveFail, "max-consecutive-fail", "", 3,
		"After consecutive fails to download torrent from a site of this times, will skip that site afterwards. "+
			"Note a 404 error does NOT count as a fail. -1 = no limit (never skip)")
	command.Flags().StringVarP(&opts.IncludeSites, "include-sites", "", "",
		"Only add xseed torrents from these sites or groups (comma-separated)")
	command.Flags().StringVarP(&opts.ExcludeSites, "exclude-sites", "", "",
		"Do NOT add xseed torrents from these sites or groups (comma-separated)")
	command.Flags().StringVarP(&opts.Category, "category", "", "", constants.HELP_ARG_CATEGORY_XSEED)
	command.Flags().StringVarP(&opts.Tag, "tag", "", "", constants.HELP_ARG_TAG_XSEED)
	command.Flags().StringVarP(&opts.Filter, "filter", "", "", "Only xseed torrents which name contains this")
	command.Flags().StringVarP(&opts.AddCategory, "add-category", "", "",
		"Manually set category of added xseed torrent. By Default it uses the original torrent's")
	command.Flags().StringVarP(&opts.AddTags, "add-tags", "", "", "Set tags of added xseed torrent (comma-separated)")
	command.Flags().StringVarP(&opts.MinTorrentSizeStr, "min-torrent-size", "", "1GiB",
		"Torrents with size smaller than (<) this value will NOT be xseeded. -1 == no limit")
	command.Flags().StringVarP(&opts.MaxTorrentSizeStr, "max-torrent-size", "", "-1",
		"Torrents with size larger than (>) this value will NOT be xseeded. -1 == no limit")
	cli.AddEnumFlagP(command, &opts.IyuuRequestServer, "request-server", "",
		cli.YesNoAutoFlag("Whether or not send request to iyuu server to update local xseed db"))
	return command
}
