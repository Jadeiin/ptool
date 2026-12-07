package clientcmd

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"text/template"

	"github.com/influxdata/go-prompt"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/client/operations"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/site/catalog"
	torrentutil "github.com/sagan/ptool/internal/torrent"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/util/templates"
)

type addOptions struct {
	session            *app.Session
	addCategory        string
	addCategoryAuto    bool
	addPaused          bool
	addRawUrl          bool
	addTags            string
	defaultSite        string
	deleteAdded        bool
	forceLocal         bool
	mapSavePaths       []string
	ratioLimit         float64
	rename             string
	renameAdded        bool
	savePath           string
	seedingTimeLimit   int64
	sequentialDownload bool
	skipCheck          bool
	slowMode           bool
	useCommentMeta     bool
}

func newAddCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &addOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:     "add {client} {torrentFilename | torrentId | torrentUrl}...",
		Aliases: []string{"addlocal"},
		Short:   "Add torrents to client.",
		Long: fmt.Sprintf(`Add torrents to client.
First arg is client. The following args is the args list.
%s.
It also supports "magnet:" urls.

By default, if the arg is a http(s) url, it will try to parse it as a site torrent url,
download the .torrent file to local and verify it's a valid metainfo file,
then adding the downloaded .torrent file contents to the BitTorrent client.
If "--raw" flag is set, it skips above procedures and directly submits the url to the BitTorrent client.

To set the name of added torrent in client, use "--rename string" flag,
The template supports the following variables:
* size : Torrent contents size string (e.g. "42GiB")
* id :  Torrent id in site
* site : Torrent site name
* filename : Original torrent filename without ".torrent" extension
* filename128 : The prefix of filename which is at max 128 bytes
* name : Torrent name
* name128 : The prefix of torrent name which is at max 128 bytes
* torrentInfo : The parsed "TorrentMeta" struct of torrent. See help of "parsetorrent" cmd
E.g. '--rename "{{.site}}.{{.id}} {{.name}}"'

Flags:
* --ratio-limit & --seeding-time-limit : See help of "modifytorrent" cmd for more info

If --use-comment-meta flag is set, ptool will extract torrent's category & tags & savePath meta info
from the 'comment' field of .torrent file (parsed in json '{tags, category, save_path, comment}' format).
The "ptool export" command has the same flag that saves meta info to 'comment' field when exporting torrents.`,
			constants.HELP_TORRENT_ARGS),
		Args: cobra.MatchAll(cobra.MinimumNArgs(2), cobra.OnlyValidArgs),
		RunE: c.add,
	}
	command.Flags().BoolVarP(&c.addRawUrl, "raw", "", false,
		`Directly submit http(s) url arg to BitTorrent client (do not try to parse url and download .torrent file)`)
	command.Flags().BoolVarP(&c.slowMode, "slow", "", false, "Slow mode. wait after adding each torrent")
	command.Flags().BoolVarP(&c.useCommentMeta, "use-comment-meta", "", false,
		`Use "comment" field of .torrent file to extract category, tags, savePath and other meta info and apply them`)
	command.Flags().BoolVarP(&c.skipCheck, "skip-check", "", false, "Skip hash checking when adding torrents")
	command.Flags().BoolVarP(&c.addPaused, "add-paused", "", false, "Add torrents to client in paused state")
	command.Flags().BoolVarP(&c.addCategoryAuto, "add-category-auto", "", false,
		"Automatically set category of added torrent to corresponding sitename")
	command.Flags().BoolVarP(&c.sequentialDownload, "sequential-download", "", false,
		"(qbittorrent only) Enable sequential download")
	command.Flags().BoolVarP(&c.renameAdded, "rename-added", "", false,
		"Rename successfully added .torrent file to *"+constants.FILENAME_SUFFIX_ADDED+
			" unless it's name already has that suffix")
	command.Flags().BoolVarP(&c.deleteAdded, "delete-added", "", false, "Delete successfully added *.torrent file")
	command.Flags().BoolVarP(&c.forceLocal, "force-local", "", false, "Force treat all arg as local torrent filename")
	command.Flags().Int64VarP(&c.seedingTimeLimit, "seeding-time-limit", "", 0,
		"If != 0, the max amount of time (seconds) the torrent should be seeded. Negative value has special meaning")
	command.Flags().Float64VarP(&c.ratioLimit, "ratio-limit", "", 0,
		"If != 0, the max ratio (Up/Dl) the torrent should be seeded until. Negative value has special meaning")
	command.Flags().StringVarP(&c.rename, "rename", "", "", `Rename added torrents. `+
		`Available variable placeholders: {{.site}}, {{.id}} and more. `+constants.HELP_ARG_TEMPLATE)
	command.Flags().StringVarP(&c.addCategory, "add-category", "", "", "Set category of added torrents")
	command.Flags().StringVarP(&c.savePath, "add-save-path", "", "", "Set save path of added torrents")
	command.Flags().StringVarP(&c.defaultSite, "site", "", "", "Set default site of added torrents")
	command.Flags().StringVarP(&c.addTags, "add-tags", "", "", "Add tags to added torrent (comma-separated)")
	command.Flags().StringArrayVarP(&c.mapSavePaths, "map-save-path", "", nil,
		`Used with "--use-comment-meta". Map save path from torrent comment to the file system of BitTorrent client. `+
			`Format: "comment_save_path|client_save_path". `+constants.HELP_ARG_PATH_MAPPERS)
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			switch info.LastArgFlag {
			case "site":
				return completions.SiteArg(info.MatchingPrefix)
			default:
				return nil
			}
		}
		if info.LastArgIndex > 1 {
			return suggest.FileArg(info.MatchingPrefix, ".torrent", false)
		}
		return completions.ClientArg(info.MatchingPrefix)
	})
	return command
}

func (c *addOptions) add(cmd *cobra.Command, args []string) error {
	clientName := args[0]
	if c.renameAdded && c.deleteAdded {
		return fmt.Errorf("--rename-added and --delete-added flags are NOT compatible")
	}
	if !c.useCommentMeta && len(c.mapSavePaths) > 0 {
		return fmt.Errorf("--map-save-path must be used with --use-comment-meta flag")
	}
	torrents, stdinTorrentContents, err := cli.ParseTorrentsFromArgs(c.session.InShell, args[1:])
	if err != nil {
		return err
	}
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}
	option := &client.TorrentOption{
		Pause:              c.addPaused,
		SkipChecking:       c.skipCheck,
		SequentialDownload: c.sequentialDownload,
		RatioLimit:         c.ratioLimit,
		SeedingTimeLimit:   c.seedingTimeLimit,
	}
	fixedTags := util.SplitCsv(c.addTags)
	var savePathMapper *operations.PathMapper
	if len(c.mapSavePaths) > 0 {
		savePathMapper, err = operations.NewPathMapper(c.mapSavePaths)
		if err != nil {
			return fmt.Errorf("invalid map-save-path(s): %w", err)
		}
	}
	var renameTemplate *template.Template
	if c.rename != "" {
		if renameTemplate, err = templates.GetTemplate(c.rename); err != nil {
			return fmt.Errorf("invalid rename template: %v", err)
		}
	}

	errorCnt := int64(0)
	cntAdded := int64(0)
	sizeAdded := int64(0)

	for i, torrent := range torrents {
		if i > 0 && c.slowMode {
			util.Sleep(3)
		}
		fmt.Printf("(%d/%d) ", i+1, len(torrents))
		option.Category = ""
		option.Tags = nil
		option.SavePath = ""
		// handle as a special case
		if util.IsPureTorrentUrl(torrent) || (c.addRawUrl && util.IsUrl(torrent)) {
			option.Category = c.addCategory
			option.Tags = fixedTags
			option.SavePath = c.savePath
			isPublicTorrentUrl := false
			if util.IsPureTorrentUrl(torrent) {
				// All magnet: link should be public torrent.
				isPublicTorrentUrl = true
			} else if urlObj, err := url.Parse(torrent); err == nil {
				if sitename, _ := c.session.Sites.GuessSiteByDomain(urlObj.Host, ""); sitename != "" {
					option.Tags = append(option.Tags, client.GenerateTorrentTagFromSite(sitename))
				} else if publicSite := catalog.GetPublicSite(urlObj.Host); publicSite != nil {
					isPublicTorrentUrl = true
					option.Tags = append(option.Tags, client.GenerateTorrentTagFromSite(publicSite.Name))
				}
			}
			if isPublicTorrentUrl {
				option.Tags = append(option.Tags, config.PUBLIC_TAG)
				if c.ratioLimit == 0 {
					option.RatioLimit = c.session.Config.Get().PublicTorrentRatioLimit
				}
			} else {
				option.Tags = append(option.Tags, config.PRIVATE_TAG)
			}
			if err = clientInstance.AddTorrent(cmd.Context(), []byte(torrent), option, nil); err != nil {
				fmt.Printf("✕ %s: failed to add to client: %v\n", torrent, err)
				errorCnt++
			} else {
				fmt.Printf("✓ %s\n", torrent)
			}
			continue
		}
		// Note: tinfo coule be nil here. It's a workaround as anacrolix/torrent failed to parse some torrents.
		content, tinfo, siteInstance, sitename, filename, id, isLocal, err :=
			c.session.Torrents.GetTorrentContent(c.session.InShell, torrent, c.defaultSite, c.forceLocal, false, stdinTorrentContents, true, nil)
		if err != nil {
			fmt.Printf("✕ %s: %v\n", torrent, err)
			errorCnt++
			continue
		}
		size := int64(0)
		infoHash := ""
		contentPath := ""
		if tinfo != nil {
			size = tinfo.Size
			infoHash = tinfo.InfoHash
			contentPath = tinfo.ContentPath
		}
		hr := false
		if siteInstance != nil {
			hr = siteInstance.GetSiteConfig().GlobalHnR
		}
		if c.useCommentMeta {
			if tinfo == nil {
				fmt.Printf("✕ %s: can NOT parse comment meta (invalid torrent)\n", torrent)
				errorCnt++
				continue
			} else if commentMeta := tinfo.DecodeComment(); commentMeta == nil {
				fmt.Printf("✕ %s: failed to parse comment meta\n", torrent)
				errorCnt++
				continue
			} else {
				log.Debugf("Found and use torrent %s comment meta %v", torrent, commentMeta)
				option.Category = commentMeta.Category
				option.Tags = commentMeta.Tags
				option.SavePath = commentMeta.SavePath
				if option.SavePath != "" && savePathMapper != nil {
					if _savePath, match := savePathMapper.Before2After(option.SavePath); !match {
						fmt.Printf("✕ %s: failed to map comment meta save path %q\n", torrent, option.SavePath)
						errorCnt++
						continue
					} else {
						option.SavePath = _savePath
					}
				}
				tinfo.SetComment(commentMeta.Comment)
				if data, err := tinfo.ToBytes(); err == nil {
					content = data
				}
			}
		}
		// it category & tags & savePath options are not set by comment-meta, set them with flag values
		if option.Category == "" {
			if c.addCategoryAuto {
				if sitename != "" {
					option.Category = sitename
				} else if c.addCategory != "" {
					option.Category = c.addCategory
				} else {
					option.Category = config.FALLBACK_CAT
				}
			} else {
				option.Category = c.addCategory
			}
		}
		if option.Tags == nil {
			if tinfo != nil {
				if tinfo.IsPrivate() {
					option.Tags = append(option.Tags, config.PRIVATE_TAG)
				} else {
					option.Tags = append(option.Tags, config.PUBLIC_TAG)
				}
			}
			if sitename != "" {
				option.Tags = append(option.Tags, client.GenerateTorrentTagFromSite(sitename))
			}
			if hr {
				option.Tags = append(option.Tags, config.HR_TAG)
			}
			option.Tags = append(option.Tags, fixedTags...)
			if renameTemplate != nil {
				name, err := torrentutil.RenameTorrent(renameTemplate, sitename, id, filename, tinfo, false)
				if err == nil {
					option.Name = name
				} else {
					log.Errorf("torrent %s rename template render failed and is not renamed: %v", torrent, err)
				}
			}
		}
		if c.ratioLimit == 0 {
			if tinfo == nil || tinfo.IsPrivate() {
				option.RatioLimit = 0
			} else {
				option.RatioLimit = c.session.Config.Get().PublicTorrentRatioLimit
			}
		}
		if option.SavePath == "" {
			option.SavePath = c.savePath
		}
		err = clientInstance.AddTorrent(cmd.Context(), content, option, nil)
		if err != nil {
			fmt.Printf("✕ %s (site=%s): failed to add torrent to client: %v // %s (%s)\n",
				torrent, sitename, err, contentPath, util.BytesSize(float64(size)))
			errorCnt++
			continue
		}
		if isLocal && torrent != "-" {
			if c.renameAdded && !strings.HasSuffix(torrent, constants.FILENAME_SUFFIX_ADDED) {
				if err := os.Rename(torrent, util.TrimAnySuffix(torrent,
					constants.ProcessedFilenameSuffixes...)+constants.FILENAME_SUFFIX_ADDED); err != nil {
					log.Debugf("Failed to rename %s to *%s: %v", torrent, constants.FILENAME_SUFFIX_ADDED, err)
				}
			} else if c.deleteAdded {
				if err := os.Remove(torrent); err != nil {
					log.Debugf("Failed to delete %s: %v // %s", torrent, err, contentPath)
				}
			}
		}
		cntAdded++
		sizeAdded += size
		fmt.Printf("✓ %s (site=%s). infoHash=%s // %s (%s)\n",
			torrent, sitename, infoHash, contentPath, util.BytesSize(float64(size)))
	}
	fmt.Fprintf(os.Stderr, "\n// Done. Added torrent (Size/Cnt): %s / %d; ErrorCnt: %d\n",
		util.BytesSize(float64(sizeAdded)), cntAdded, errorCnt)
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
