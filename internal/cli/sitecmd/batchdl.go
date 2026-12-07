package sitecmd

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/site/workflow"
)

func newBatchdlCommand(session *app.Session, completions *suggest.Suggestions, requestShutdown func()) *cobra.Command {
	var opts workflow.BatchOptions
	command := &cobra.Command{
		Use:     "batchdl {site} [--download | --add-client client] [--base-url torrents_page_url]",
		Aliases: []string{"ebookgod"},
		Short:   "Batch display or download torrents from a site.",
		Long: `Batch display or download torrents from a site.
By default it displays all non-dead torrents of site that have not been download before, in size asc order,
one page by page infinitely, until reachs the end of all site torrents. Press Ctrl+C to stop in the middle.
If --download flag is set, it will download found torrents to dir specified by "--download dir" flag (default ".").
If --add-client flag is set, it will directly add found torrents to the specified client.

For the default format of displayed torrents list, see help of "ptool search" command.

If "--json" flag is set, it prints torrents info in json format instead, one torrent json object each line.

You can also customize the output format of each torrent using "--format string" flag.
The data passed to the template is the "site.Torrent" struct, see help of "search" cmd.
The render result is trim spaced.
E.g. '--format "{{.Id}} {{.Name}} {{.Size}}"'

To query site torrents by any other order than size asc, use "--sort" and "--order" flags.

It supports resuming from the page that last time this command is interrupted,
using "--start-page" flag, set it to the "LastPage" value last time this command outputed in the end.

It supports saving info of found torrents to disk file in json format,
or exporting the id list of found torrents, using "--save-*" flags.

To set the name of added torrent in client or filename of downloaded torrent, use "--rename string" flag.
The template supports the following variables:
* size : Torrent size in string (e.g. "42GiB")
* id :  Torrent id in site
* site : Torrent site name
* filename : Original torrent filename without ".torrent" extension
* filename128 : The prefix of filename which is at max 128 bytes
* name : Torrent name
* name128 : The prefix of torrent name which is at max 128 bytes
* torrentInfo : The parsed "TorrentMeta" struct of torrent. See help of "parsetorrent" cmd
E.g. '--rename "{{.site}}.{{.id}} - {{.name128}}.torrent"'

It will output the summary of downloads result in the end:
* Torrents : Torrents downloaded
* AllTorrents : All torrents fetched, including not-downloaded (skipped)
* LastPage : The last processed site page. To continue (resume) downloading torrents from here,
  run the same command again with "--start-page page" flag set to this value
* ErrorCnt : Count of all types of errors (failed to download torrent or add torrent to client)`,
		Args: cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		RunE: func(command *cobra.Command, args []string) error {
			ctx, stop := batchSignalContext(command.Context())
			defer func() {
				if stop() == syscall.SIGTERM {
					requestShutdown()
				}
			}()
			return workflow.BatchDownload(ctx, args[0], opts, workflow.BatchEnvironment{
				Sites: session.Sites, Clients: session.Clients, PublicTorrentRatioLimit: session.Config.Get().PublicTorrentRatioLimit,
				Output: command.OutOrStdout(), Errors: command.ErrOrStderr(),
			})
		},
	}
	command.Flags().BoolVarP(&opts.ShowJson, "json", "", false,
		"Show output in json format (each line be the json object of a torrent)")
	command.Flags().BoolVarP(&opts.DoDownload, "download", "", false, "Do download found torrents to local")
	command.Flags().BoolVarP(&opts.SlowMode, "slow", "", false, "Slow mode. wait after downloading each torrent")
	command.Flags().BoolVarP(&opts.SkipExisting, "skip-existing", "", false,
		`Used with "--download". Do NOT re-download torrent that same name file already exists in local dir. `+
			`If this flag is set, the download torrent filename ("--rename" flag) will be fixed to `+
			`"[site].[id].torrent" (e.g. "mteam.12345.torrent") format`)
	command.Flags().BoolVarP(&opts.DownloadAll, "all", "a", false,
		`Display or download all torrents of site. Equivalent to "--include-downloaded --min-seeders -1"`)
	command.Flags().BoolVarP(&opts.OnePage, "one-page", "", false, "Only fetch one page torrents")
	command.Flags().BoolVarP(&opts.AddPaused, "add-paused", "", false, "Add torrents to client in paused state")
	command.Flags().BoolVarP(&opts.Dense, "dense", "d", false, "Dense mode: show full torrent title & subtitle")
	command.Flags().BoolVarP(&opts.FreeOnly, "free", "", false, "Skip non-free torrent")
	command.Flags().BoolVarP(&opts.NoPaid, "no-paid", "", false, "Skip paid (cost bonus points) torrent")
	command.Flags().BoolVarP(&opts.NoNeutral, "no-neutral", "", false,
		"Skip neutral (do not count uploading & downloading & seeding bonus) torrent")
	command.Flags().BoolVarP(&opts.LargestFlag, "largest", "l", false,
		`Sort site torrents by size in desc order. Equivalent to "--sort size --order desc"`)
	command.Flags().BoolVarP(&opts.LatestFlag, "latest", "L", false,
		`Only display or download latest (top page) torrents of site. `+
			`Equivalent to "--sort none --start-page 0 --one-page"`)
	command.Flags().BoolVarP(&opts.NewestFlag, "newest", "n", false,
		`Only display or download newest torrents of site. Equivalent to "--sort time --order desc --one-page"`)
	command.Flags().BoolVarP(&opts.AddRespectNoadd, "add-respect-noadd", "", false,
		`Used with "--add-client". Check and respect "`+config.NOADD_TAG+
			`" flag tag in client. If the tag exists in client, skip the execution (do not add any torrent to client)`)
	command.Flags().BoolVarP(&opts.Nohr, "no-hr", "", false,
		"Skip torrent that has any type of HnR (Hit and Run) restriction")
	command.Flags().BoolVarP(&opts.AllowBreak, "break", "", false,
		"Break (stop finding more torrents) if all torrents of current page do not meet criterion")
	command.Flags().BoolVarP(&opts.IncludeDownloaded, "include-downloaded", "", false,
		"If set, it will also display or download torrents that had been downloaded before")
	command.Flags().BoolVarP(&opts.OnlyDownloaded, "only-downloaded", "", false,
		"Only display or download torrent that had been downloaded before")
	command.Flags().BoolVarP(&opts.AddCategoryAuto, "add-category-auto", "", false,
		"Automatically set category of added torrent to corresponding sitename")
	command.Flags().BoolVarP(&opts.SaveAppend, "save-append", "", false,
		`Used with "--save-*" flags, write to those files in append mode`)
	command.Flags().Int64VarP(&opts.MaxTorrents, "max-torrents", "", -1,
		"Number limit of torrents handled. -1 == no limit (Press Ctrl+C to stop)")
	command.Flags().StringVarP(&opts.MinTorrentSizeStr, "min-torrent-size", "", "-1", constants.HELP_ARG_MIN_TORRENT_SIZE)
	command.Flags().StringVarP(&opts.MaxTorrentSizeStr, "max-torrent-size", "", "-1", constants.HELP_ARG_MAX_TORRENT_SIZE)
	command.Flags().StringVarP(&opts.MaxTotalSizeStr, "max-total-size", "", "-1",
		"Will at most download torrents with total contents size of this value. -1 == no limit")
	command.Flags().Int64VarP(&opts.MinSeeders, "min-seeders", "", 1,
		"Skip torrent with seeders less than (<) this value. -1 == no limit")
	command.Flags().Int64VarP(&opts.MaxSeeders, "max-seeders", "", -1,
		"Skip torrent with seeders more than (>) this value. -1 == no limit")
	command.Flags().Int64VarP(&opts.MaxConsecutiveFail, "max-consecutive-fail", "", 3,
		"Stop after consecutive fails to download torrent from site of this times. -1 == no limit (never stop)")
	command.Flags().StringVarP(&opts.FreeTimeAtLeastStr, "free-time", "", "",
		`Used with "--free". Set the allowed minimal remaining torrent free time. e.g. 12h, 1d`)
	command.Flags().StringVarP(&opts.PublishedAfterStr, "published-after", "", "",
		`If set, only display or download torrent that was published after (>=) this. `+constants.HELP_ARG_TIMES)
	command.Flags().StringVarP(&opts.Filter, "filter", "", "",
		"If set, only display or download torrent which title or subtitle contains this string")
	command.Flags().StringVarP(&opts.Tag, "tag", "", "",
		"Comma-separated list. If set, only display or download torrent which tags contain any one in the list")
	command.Flags().StringArrayVarP(&opts.Includes, "include", "", nil,
		"Comma-separated list(s). If set, only torrents which title or subtitle contains any one in the list will be "+
			"displayed or downloaded. Can be set multiple times, in which case every list MUST be matched")
	command.Flags().StringVarP(&opts.Excludes, "exclude", "", "",
		"Comma-separated list that torrent which title of subtitle contains any one in the list will be skipped")
	command.Flags().StringVarP(&opts.StartPage, "start-page", "", "",
		"Start fetching torrents from here (should be the returned LastPage value last time you run this command). "+
			`To force start from the first / top page, set it to "0"`)
	command.Flags().StringVarP(&opts.DownloadDir, "download-dir", "", ".",
		`Used with "--download". Set the local dir of downloaded torrents. Default == current dir`)
	command.Flags().StringVarP(&opts.AddClient, "add-client", "", "", `Add found torrents to this client`)
	command.Flags().StringVarP(&opts.AddCategory, "add-category", "", "",
		`Used with "--add-client". Set the category when adding torrent to client`)
	command.Flags().StringVarP(&opts.AddTags, "add-tags", "", "",
		`Used with "--add-client". Set the tags when adding torrent to client (comma-separated)`)
	command.Flags().StringVarP(&opts.AddSavePath, "add-save-path", "", "",
		`Used with "--add-client". Set contents save path of added torrents`)
	command.Flags().StringVarP(&opts.BaseUrl, "base-url", "", "",
		`Manually set the base url of torrents list page. e.g. "special.php", "torrents.php?cat=100"`)
	command.Flags().StringVarP(&opts.Rename, "rename", "", "", `Rename downloaded or added torrents. `+
		`Available variable placeholders: {{.site}}, {{.id}} and more. `+constants.HELP_ARG_TEMPLATE)
	command.Flags().StringVarP(&opts.Format, "format", "", "", `Set the output format of each site torrent. `+
		`Available variable placeholders: {{.Id}}, {{.Size}} and more. `+constants.HELP_ARG_TEMPLATE)
	command.Flags().StringVarP(&opts.SaveFilename, "save-list-file", "", "",
		"Filename. Write the id list of found torrents to it. File will be truncated unless --save-apend flag is set")
	command.Flags().StringVarP(&opts.SaveOkFilename, "save-ok-list-file", "", "",
		"Filename. Write the id list of success torrents to it. File will be truncated unless --save-apend flag is set")
	command.Flags().StringVarP(&opts.SaveFailFilename, "save-fail-list-file", "", "",
		"Filename. Write the id list of failed torrents to it. File will be truncated unless --save-apend flag is set")
	command.Flags().StringVarP(&opts.SaveJsonFilename, "save-json-file", "", "",
		"Filename. Write the full info of found torrents to it in json format. "+
			"If --save-append flag is not set, file will be truncated and the whole contents of it will be a "+
			"valid json of array of torrent objects; If --save-append flag is set, each line of the file will be "+
			"json of torrent object")
	cli.AddEnumFlagP(command, &opts.SortFlag, "sort", "", cli.SiteTorrentSortFlag)
	cli.AddEnumFlagP(command, &opts.OrderFlag, "order", "", cli.OrderFlag)
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			switch info.LastArgFlag {
			case "add-client":
				return completions.ClientArg(info.MatchingPrefix)
			case "order":
				return suggest.EnumFlagArg(info.MatchingPrefix, cli.OrderFlag)
			case "sort":
				return suggest.EnumFlagArg(info.MatchingPrefix, cli.SiteTorrentSortFlag)
			default:
				return nil
			}
		}
		if info.LastArgIndex != 1 {
			return nil
		}
		return completions.SiteArg(info.MatchingPrefix)
	})
	return command
}

// Stop reports the first signal after the batch finishes. A second signal
// terminates even when the shell also listens for signals.
func batchSignalContext(parent context.Context) (context.Context, func() os.Signal) {
	ctx, cancel := context.WithCancel(parent)
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	stopped := make(chan struct{})
	var firstSignal os.Signal
	go func() {
		defer close(stopped)
		firstSignal = <-signals
		if firstSignal == nil {
			return
		}
		cancel()
		if sig, ok := <-signals; ok {
			os.Exit(128 + int(sig.(syscall.Signal)))
		}
	}()
	return ctx, func() os.Signal {
		signal.Stop(signals)
		close(signals)
		<-stopped
		cancel()
		return firstSignal
	}
}
