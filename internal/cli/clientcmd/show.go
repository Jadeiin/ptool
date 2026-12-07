package clientcmd

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
	"text/template"
	"time"

	"github.com/influxdata/go-prompt"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/util/templates"
)

type showOptions struct {
	session            *app.Session
	activeSinceStr     string
	addedAfterStr      string
	category           string
	completedBeforeStr string
	contentPath        string
	dense              bool
	excludeTag         string
	excludes           string
	filter             string
	format             string
	largestFlag        bool
	maxTorrentSizeStr  string
	maxTorrents        int64
	maxTotalSizeStr    string
	minTorrentSizeStr  string
	newestFlag         bool
	notActiveSinceStr  string
	orderFlag          string
	partial            bool
	savePath           string
	savePathPrefix     string
	showAll            bool
	showFiles          bool
	showInfoHashOnly   bool
	showJson           bool
	showRaw            bool
	showSum            bool
	showTrackers       bool
	sortFlag           string
	tag                string
	tracker            string
}

func newShowCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &showOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "show {client} [--category category] [--tag tag] [--filter filter] [infoHash]...",
		Short: "Show torrents of client.",
		Long: `Show torrents of client.
[infoHash]...: Args list, info-hash list of torrents. It's possible to use state filter to select multiple torrents:
  _all, _active, _done, _undone, _downloading, _seeding, _paused, _completed, _error.
If both filter flags (--category & --tag & --filter) and args are not set, it will display current active torrents.
If at least one filter flag is set but no arg is provided, the args is assumed to be "_all"

By default, it displays found torrents of client in the list, which has several fields like "Name" and "State".

The "Name" field by default displays the truncated prefix of the torrent name in client.
If "--dense" flag is set, it will instead display the full name of the torrent,
as well as it's category & tags & content path infos.

The "State" field displays some icon texts:
* ✓ : Torrent is downloaded completely (finished).
* - : Torrent is paused and incomplete (unfinished).
* ↓ : Torrent is in downloading state.
* ↑ : Torrent is in seeding (uploading) state.
* 80% (e.g.) : The current download progress of the torrent.
* ! : Torrent is in error state.
* ? : Torrent state is unknown.
* _ : Torrent contents files are partially selected for downloading.

Specially, if all args is an (1) single info-hash, it displays the details of that torrent instead of the list.

If "--json" flag is set, it prints torrents info in json (array) format.

You can also customize the output format of each torrent using "--format string" flag.
The data passed to the template is the "client.Torrent" struct:

// https://github.com/sagan/ptool/blob/master/client/client.go
type Torrent struct {
	InfoHash           string
	Name               string
	TrackerDomain      string // e.g. tracker.m-team.cc
	TrackerBaseDomain  string // e.g. m-team.cc
	Tracker            string
	State              string // simplified state: seeding|downloading|completed|paused|checking|error|unknown
	LowLevelState      string // original state value returned by bt client
	Atime              int64  // timestamp torrent added
	Ctime              int64  // timestamp torrent completed. <=0 if not completed.
	ActivityTime       int64  // timestamp of torrent latest activity (a chunk being downloaded / uploaded)
	Category           string
	SavePath           string
	ContentPath        string
	Tags               []string
	Downloaded         int64
	DownloadSpeed      int64
	DownloadSpeedLimit int64 // -1 means no limit
	Uploaded           int64
	UploadSpeed        int64
	UploadedSpeedLimit int64 // -1 means no limit
	Size               int64 // size of torrent files that selected for downloading
	SizeTotal          int64 // Total size of all file in the torrent (including unselected ones)
	SizeCompleted      int64
	Seeders            int64 // Cnt of seeders (including self client, if it's seeding), returned by tracker
	Leechers           int64
	Meta               map[string]int64
}

The template render result will be trim spaced.

E.g. '--format "{{.InfoHash}}  {{.ContentPath}}"'`,
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: c.show,
	}
	command.Flags().Int64VarP(&c.maxTorrents, "max-torrents", "", -1,
		"Show at most this number of torrents. -1 == no limit")
	command.Flags().BoolVarP(&c.dense, "dense", "d", false, "Dense mode: show full torrent title & subtitle")
	command.Flags().BoolVarP(&c.largestFlag, "largest", "l", false,
		`Show largest torrents first. Equivalent to "--sort size --order desc"`)
	command.Flags().BoolVarP(&c.newestFlag, "newest", "n", false,
		`Show newest torrents first. Equivalent to "--sort time --order desc"`)
	command.Flags().BoolVarP(&c.showAll, "all", "a", false, `Show all torrents. Equivalent to passing a "_all" arg`)
	command.Flags().BoolVarP(&c.showRaw, "raw", "", false, "Show torrent size in raw format")
	command.Flags().BoolVarP(&c.showJson, "json", "", false, "Show output in json format")
	command.Flags().BoolVarP(&c.showInfoHashOnly, "show-info-hash-only", "", false, "Output torrents info hash only")
	command.Flags().BoolVarP(&c.showSum, "sum", "", false, "Show torrents summary only")
	command.Flags().BoolVarP(&c.showTrackers, "show-trackers", "", false, "Show torrent trackers info")
	command.Flags().BoolVarP(&c.showFiles, "show-files", "", false, "Show torrent content files info")
	command.Flags().BoolVarP(&c.partial, "partial", "", false,
		"Only showing torrents that are partially selected for downloading")
	command.Flags().StringVarP(&c.maxTotalSizeStr, "max-total-size", "", "-1",
		"Show at most torrents with total contents size of this value. -1 == no limit")
	command.Flags().StringVarP(&c.addedAfterStr, "added-after", "", "",
		`Only showing torrent that was added to client after (>=) this time. `+constants.HELP_ARG_TIMES)
	command.Flags().StringVarP(&c.completedBeforeStr, "completed-before", "", "",
		`Only showing torrent that was downloaded completed before (<) this time. `+constants.HELP_ARG_TIMES)
	command.Flags().StringVarP(&c.activeSinceStr, "active-since", "", "",
		`Only showing torrent that has activity since (>=) this time. `+constants.HELP_ARG_TIMES)
	command.Flags().StringVarP(&c.notActiveSinceStr, "not-active-since", "", "",
		`Only showing torrent that does NOT has activity since (>=) this time. `+constants.HELP_ARG_TIMES)
	command.Flags().StringVarP(&c.filter, "filter", "", "", constants.HELP_ARG_FILTER_TORRENT)
	command.Flags().StringVarP(&c.category, "category", "", "", constants.HELP_ARG_CATEGORY)
	command.Flags().StringVarP(&c.tag, "tag", "", "", constants.HELP_ARG_TAG)
	command.Flags().StringVarP(&c.excludeTag, "exclude-tag", "", "", `Comma-separated tag list. `+
		`Torrent which tags contain any one in the list will be excluded. Use "`+
		constants.NONE+`" to exlude untagged torrents`)
	command.Flags().StringVarP(&c.tracker, "tracker", "", "", constants.HELP_ARG_TRACKER)
	command.Flags().StringVarP(&c.savePath, "save-path", "", "",
		`Filter torrent by it's save path. E.g. "/root/Downloads"`)
	command.Flags().StringVarP(&c.savePathPrefix, "save-path-prefix", "", "",
		`Filter torrent by it's save path prefix. E.g. "/root/Downloads" will match any torrent which save path `+
			`is "/root/Downloads" or any sub path inside it like "/root/Downloads/Videos"`)
	command.Flags().StringVarP(&c.contentPath, "content-path", "", "",
		`Filter torrent by it's content path. E.g. "/root/Downloads/[BDMV]Clannad"`)
	command.Flags().StringVarP(&c.minTorrentSizeStr, "min-torrent-size", "", "-1", constants.HELP_ARG_MIN_TORRENT_SIZE)
	command.Flags().StringVarP(&c.maxTorrentSizeStr, "max-torrent-size", "", "-1", constants.HELP_ARG_MAX_TORRENT_SIZE)
	command.Flags().StringVarP(&c.excludes, "exclude", "", "",
		"Comma-separated list that torrent which name contains any one in the list will be skipped")
	command.Flags().StringVarP(&c.format, "format", "", "", `Manually set the output format of each client torrent. `+
		`Available variable placeholders: {{.InfoHash}}, {{.Size}} and more. `+constants.HELP_ARG_TEMPLATE)
	cli.AddEnumFlagP(command, &c.sortFlag, "sort", "", cli.ClientTorrentSortFlag)
	cli.AddEnumFlagP(command, &c.orderFlag, "order", "", cli.OrderFlag)
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			switch info.LastArgFlag {
			case "order":
				return suggest.EnumFlagArg(info.MatchingPrefix, cli.OrderFlag)
			case "sort":
				return suggest.EnumFlagArg(info.MatchingPrefix, cli.ClientTorrentSortFlag)
			default:
				return nil
			}
		}
		if info.LastArgIndex == 1 {
			return completions.ClientArg(info.MatchingPrefix)
		}
		return completions.InfoHashOrFilterArg(info.MatchingPrefix, info.Args[1])
	})
	return command
}

func (c *showOptions) show(cmd *cobra.Command, args []string) error {
	clientName := args[0]
	infoHashes := args[1:]
	if cnt := util.CountNonZeroVariables(c.showSum, c.showJson, c.showInfoHashOnly, c.format, c.showFiles,
		c.showTrackers); cnt > 1 && (cnt > 2 || (!(c.showSum && c.showJson) && !(c.showFiles && c.showTrackers))) {
		return fmt.Errorf(`--sum, --json, --format, --show-files, --show-trackers flags are NOT compatible ` +
			`(unless the first two and the last two)`)
	}
	if util.CountNonZeroVariables(c.savePath, c.savePathPrefix, c.contentPath) > 1 {
		return fmt.Errorf("--save-path, --save-path-prefix and --content-path flags are NOT compatible")
	}
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}
	if c.largestFlag && c.newestFlag {
		return fmt.Errorf("--largest and --newest flags are NOT compatible")
	}
	if c.largestFlag {
		c.sortFlag = "size"
		c.orderFlag = "desc"
	} else if c.newestFlag {
		c.sortFlag = "time"
		c.orderFlag = "desc"
	}
	desc := false
	if c.orderFlag == "desc" {
		desc = true
	}
	if c.savePath != "" {
		c.savePath = path.Clean(c.savePath)
	}
	if c.savePathPrefix != "" {
		c.savePathPrefix = path.Clean(c.savePathPrefix)
	}
	if c.contentPath != "" {
		c.contentPath = path.Clean(c.contentPath)
	}
	minTorrentSize, _ := util.RAMInBytes(c.minTorrentSizeStr)
	maxTorrentSize, _ := util.RAMInBytes(c.maxTorrentSizeStr)
	maxTotalSize, _ := util.RAMInBytes(c.maxTotalSizeStr)
	var addedAfter, completedBefore, activeSince, notActiveSince int64
	now := time.Now()
	if c.addedAfterStr != "" {
		addedAfter, err = util.ParseTimeWithNow(c.addedAfterStr, nil, now)
		if err != nil {
			return fmt.Errorf("invalid added-after: %w", err)
		}
	}
	if c.completedBeforeStr != "" {
		completedBefore, err = util.ParseTimeWithNow(c.completedBeforeStr, nil, now)
		if err != nil {
			return fmt.Errorf("invalid completed-before: %w", err)
		}
	}
	if c.activeSinceStr != "" {
		activeSince, err = util.ParseTimeWithNow(c.activeSinceStr, nil, now)
		if err != nil {
			return fmt.Errorf("invalid active-since: %w", err)
		}
	}
	if c.notActiveSinceStr != "" {
		notActiveSince, err = util.ParseTimeWithNow(c.notActiveSinceStr, nil, now)
		if err != nil {
			return fmt.Errorf("invalid not-active-since: %w", err)
		}
	}
	if addedAfter > 0 && completedBefore > 0 && addedAfter > completedBefore {
		return fmt.Errorf("--added-after must NOT be after --completed-before flag")
	}
	if activeSince > 0 && notActiveSince > 0 && activeSince >= notActiveSince {
		return fmt.Errorf("--active-since must be before --not-active-since flag")
	}
	excludesList := util.SplitCsv(c.excludes)
	var outputTemplate *template.Template
	if c.format != "" {
		if outputTemplate, err = templates.GetTemplate(c.format); err != nil {
			return fmt.Errorf("invalid format template: %v", err)
		}
	}

	hasFilterCondition := c.savePath != "" || c.savePathPrefix != "" || c.contentPath != "" ||
		c.tracker != "" || minTorrentSize >= 0 || maxTorrentSize >= 0 || addedAfter > 0 || completedBefore > 0 ||
		activeSince > 0 || notActiveSince > 0 || c.partial || c.excludes != "" || c.excludeTag != ""
	noConditionFlags := c.category == "" && c.tag == "" && c.filter == "" && !hasFilterCondition
	var torrents []*client.Torrent
	if c.showAll {
		torrents, err = client.QueryTorrents(clientInstance, "", "", "")
	} else if noConditionFlags && len(infoHashes) == 0 {
		torrents, err = client.QueryTorrents(clientInstance, "", "", "", "_active")
	} else if noConditionFlags && len(infoHashes) == 1 && !strings.HasPrefix(infoHashes[0], "_") &&
		c.format == "" && !c.showJson && !c.showSum {
		// display single torrent details
		if !client.IsValidInfoHash(infoHashes[0]) {
			return fmt.Errorf("%s is not a valid infoHash", infoHashes[0])
		}
		torrent, err := clientInstance.GetTorrent(infoHashes[0])
		if err != nil {
			return fmt.Errorf("failed to get torrent %s details: %w", infoHashes[0], err)
		}
		if torrent == nil {
			return fmt.Errorf("torrent %s not found", infoHashes[0])
		}
		torrent.Print()
		if c.showTrackers {
			fmt.Printf("\n")
			trackers, err := clientInstance.GetTorrentTrackers(infoHashes[0])
			if err != nil {
				log.Errorf("Failed to get torrent trackers: %v", err)
			} else {
				client.PrintTorrentTrackers(trackers)
			}
		}
		if c.showFiles {
			fmt.Printf("\n")
			files, err := clientInstance.GetTorrentContents(infoHashes[0])
			if err != nil {
				log.Errorf("Failed to get torrent contents: %v", err)
			} else {
				client.PrintTorrentFiles(files, c.showRaw)
			}
		}
		return nil
	} else {
		torrents, err = client.QueryTorrents(clientInstance, c.category, c.tag, c.filter, infoHashes...)
	}
	if err != nil {
		return fmt.Errorf("failed to fetch client torrents: %w", err)
	}
	if hasFilterCondition {
		torrents = util.Filter(torrents, func(t *client.Torrent) bool {
			if c.savePath != "" && t.SavePath != c.savePath ||
				c.savePathPrefix != "" && t.SavePath != c.savePathPrefix && !strings.HasPrefix(t.SavePath, c.savePathPrefix+`/`) &&
					!strings.HasPrefix(t.SavePath, c.savePathPrefix+`\`) ||
				c.contentPath != "" && t.ContentPath != c.contentPath ||
				c.excludes != "" && t.MatchFiltersOr(excludesList) ||
				c.tracker != "" && !t.MatchTracker(c.tracker) ||
				minTorrentSize >= 0 && t.Size < minTorrentSize ||
				maxTorrentSize >= 0 && t.Size > maxTorrentSize ||
				addedAfter > 0 && t.Atime < addedAfter ||
				completedBefore > 0 && (t.Ctime <= 0 || t.Ctime >= completedBefore) ||
				activeSince > 0 && t.ActivityTime < activeSince ||
				notActiveSince > 0 && t.ActivityTime >= notActiveSince ||
				c.excludeTag != "" && t.HasAnyTag(c.excludeTag) ||
				c.partial && t.Size == t.SizeTotal {
				return false
			}
			return true
		})
	}
	if c.sortFlag != "" && c.sortFlag != constants.NONE {
		sort.Slice(torrents, func(i, j int) bool {
			switch c.sortFlag {
			case "name":
				return torrents[i].Name < torrents[j].Name
			case "size":
				return torrents[i].Size < torrents[j].Size
			case "speed":
				return torrents[i].DownloadSpeed+torrents[i].UploadSpeed <
					torrents[j].DownloadSpeed+torrents[j].UploadSpeed
			case "state":
				if torrents[i].State != torrents[j].State {
					return torrents[i].State < torrents[j].State
				}
				return torrents[i].LowLevelState < torrents[j].LowLevelState
			case "time":
				return torrents[i].Atime < torrents[j].Atime
			case "activity-time":
				return torrents[i].ActivityTime < torrents[j].ActivityTime
			case "tracker":
				if torrents[i].TrackerDomain != torrents[j].TrackerDomain {
					return torrents[i].TrackerDomain < torrents[j].TrackerDomain
				}
				return torrents[i].Atime < torrents[j].Atime
			}
			return i < j
		})
		if desc {
			for i, j := 0, len(torrents)-1; i < j; i, j = i+1, j-1 {
				torrents[i], torrents[j] = torrents[j], torrents[i]
			}
		}
	}
	if c.maxTorrents >= 0 && len(torrents) > int(c.maxTorrents) {
		torrents = torrents[:c.maxTorrents]
	}
	if maxTotalSize >= 0 {
		i := 0
		size := int64(0)
		for _, torrent := range torrents {
			if size+torrent.Size > maxTotalSize {
				break
			}
			i++
			size += torrent.Size
		}
		torrents = torrents[:i]
	}

	if outputTemplate != nil {
		for _, torrent := range torrents {
			buf := &bytes.Buffer{}
			err := outputTemplate.Execute(buf, torrent)
			if err == nil {
				fmt.Println(strings.TrimSpace(buf.String()))
			} else {
				log.Errorf("Torrent render error: %v", err)
			}
		}
	} else if c.showJson {
		return util.PrintJson(os.Stdout, torrents)
	} else if c.showInfoHashOnly {
		sep := ""
		for _, torrent := range torrents {
			fmt.Printf("%s%s", sep, torrent.InfoHash)
			sep = " "
		}
	} else {
		clientStatus, err := clientInstance.GetStatus(cmd.Context())
		if err != nil {
			log.Errorf("Failed to get client status: %v", err)
			fmt.Printf("Client %s | Showing %d torrents\n\n", clientInstance.GetName(), len(torrents))
		} else {
			fmt.Printf("Client %s | %s | %s | %s | Showing %d torrents\n\n",
				clientInstance.GetName(),
				fmt.Sprintf("↑Spd/Lmt: %s / %s/s", util.BytesSize(float64(clientStatus.UploadSpeed)),
					util.BytesSize(float64(clientStatus.UploadSpeedLimit))),
				fmt.Sprintf("↓Spd/Lmt: %s / %s/s", util.BytesSize(float64(clientStatus.DownloadSpeed)),
					util.BytesSize(float64(clientStatus.DownloadSpeedLimit))),
				fmt.Sprintf("FreeSpace/UnfinishedDL: %s / %s", util.BytesSize(float64(clientStatus.FreeSpaceOnDisk)),
					util.BytesSize(float64(clientStatus.UnfinishedDownloadingSize))),
				len(torrents),
			)
		}
		showSummary := int64(1)
		if c.showSum {
			showSummary = 2
		}
		client.PrintTorrents(os.Stdout, torrents, "", showSummary, c.dense)
	}
	return nil
}
