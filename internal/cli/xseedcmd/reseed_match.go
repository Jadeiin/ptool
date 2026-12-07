package xseedcmd

import (
	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/xseed"
)

func newReseedMatchCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	var opts xseed.ReseedOptions
	command := &cobra.Command{
		Use:   "match <save-path>...",
		Short: "Match contents of local disk download folders using Reseed API.",
		Long: `Match contents of local disk download folders using Reseed API.
<save-path>...: the "save path" (download location) of BitTorrent client, e.g. "./Downloads".

If run without --download flag, it just prints found (xseed) torrent ids and exit.
By default only full match (success) torrents will be included,
use --all flag to include partial-match (warning) results.

To download found torrents to local, use --download flag,

By default it downloads torrents to "<config_dir>/reseed" dir, where the <config_dir>
is the folder that ptool.toml config file is located at. Use --download-dir to change it.

Existing torrents in local disk (already downloaded before) will be skipped (do NOT re-download it).

To add downloaded torrents to local client as xseed torrents, use "ptool xseedadd" cmd.

If --use-comment-meta flag is set, it will export <save-path> to downloaded .torrent files,
use "ptool add" cmd with same flag to directly add these torrents to local client with
their save-path in comment automatically applied automatically.
Also, for partial-match results, it's the prefered way to add them to local client as xseed torrent,
as "xseedadd" cmd will fail to find matched target for such torrent in client.`,
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: func(command *cobra.Command, args []string) error {
			env, err := xseedEnv(session, command)
			if err != nil {
				return err
			}
			return xseed.RunReseed(args, opts, env)
		},
	}
	command.Flags().BoolVarP(&opts.SlowMode, "slow", "", false, "Slow mode. wait after downloading each xseed torrent")
	command.Flags().BoolVarP(&opts.ShowJson, "json", "", false, "Show full info in json format for found torrents")
	command.Flags().BoolVarP(&opts.ShowRaw, "raw", "", false, "Show raw Reseed torrent id for found torrents")
	command.Flags().BoolVarP(&opts.UseCommentMeta, "use-comment-meta", "", false,
		`Used with "--download". Use "comment" field to export save path location to downloaded .torrent files`)
	command.Flags().BoolVarP(&opts.DoDownload, "download", "", false, "Download found xseed torrents to local")
	command.Flags().BoolVarP(&opts.All, "all", "a", false,
		"Display or download all found xseed torrents (include partial-match results)")
	command.Flags().Int64VarP(&opts.Timeout, "reseed-timeout", "", 15, "Timeout (seconds) for requesting Reseed API")
	command.Flags().Int64VarP(&opts.MaxConsecutiveFail, "max-consecutive-fail", "", 3,
		"After consecutive fails to download torrent from a site of this times, will skip that site afterwards. "+
			"Note a 404 error does NOT count as a fail. -1 = no limit (never skip)")
	command.Flags().StringVarP(&opts.DownloadDir, "download-dir", "", "",
		`Set the dir of downloaded .torrent files. By default it uses "<config_dir>/reseed"`)
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			switch info.LastArgFlag {
			case "download-dir":
				return suggest.DirArg(info.MatchingPrefix)
			default:
				return nil
			}
		}
		return suggest.DirArg(info.MatchingPrefix)
	})
	return command
}
