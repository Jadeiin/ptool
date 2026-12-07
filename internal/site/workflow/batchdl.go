package workflow

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"github.com/natefinch/atomic"
	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/site"
	torrentutil "github.com/sagan/ptool/internal/torrent"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/util/templates"
)

type BatchOptions struct {
	AddCategory        string
	AddCategoryAuto    bool
	AddClient          string
	AddPaused          bool
	AddRespectNoadd    bool
	AddSavePath        string
	AddTags            string
	AllowBreak         bool
	BaseUrl            string
	Dense              bool
	DoDownload         bool
	DownloadAll        bool
	DownloadDir        string
	Excludes           string
	Filter             string
	Format             string
	FreeOnly           bool
	FreeTimeAtLeastStr string
	IncludeDownloaded  bool
	Includes           []string
	LargestFlag        bool
	LatestFlag         bool
	MaxConsecutiveFail int64
	MaxSeeders         int64
	MaxTorrentSizeStr  string
	MaxTorrents        int64
	MaxTotalSizeStr    string
	MinSeeders         int64
	MinTorrentSizeStr  string
	NewestFlag         bool
	NoNeutral          bool
	NoPaid             bool
	Nohr               bool
	OnePage            bool
	OnlyDownloaded     bool
	OrderFlag          string
	PublishedAfterStr  string
	Rename             string
	SaveAppend         bool
	SaveFailFilename   string
	SaveFilename       string
	SaveJsonFilename   string
	SaveOkFilename     string
	ShowJson           bool
	SkipExisting       bool
	SlowMode           bool
	SortFlag           string
	StartPage          string
	Tag                string
}

type BatchEnvironment struct {
	Sites                   *site.Manager
	Clients                 *client.Manager
	PublicTorrentRatioLimit float64
	Output                  io.Writer
	Errors                  io.Writer
}

func BatchDownload(ctx context.Context, sitename string, opts BatchOptions, env BatchEnvironment) error {
	if ctx.Err() != nil {
		return nil
	}
	siteInstance, err := env.Sites.CreateSite(sitename)
	if err != nil {
		return err
	}
	if util.CountNonZeroVariables(opts.DownloadAll, opts.OnlyDownloaded, opts.IncludeDownloaded) > 1 {
		return fmt.Errorf("--all, --only-downloaded and --include-downloaded flags are NOT compatible")
	}
	if opts.DownloadAll {
		opts.IncludeDownloaded = true
		opts.OnlyDownloaded = false
		opts.MinSeeders = -1
	}
	if util.CountNonZeroVariables(opts.LargestFlag, opts.LatestFlag, opts.NewestFlag) > 1 {
		return fmt.Errorf("--largest, --latest and --newest flags are NOT compatible")
	}
	if util.CountNonZeroVariables(opts.DoDownload, opts.AddClient) > 1 {
		return fmt.Errorf("--download and --add-client flags are NOT compatible")
	}
	if util.CountNonZeroVariables(opts.ShowJson, opts.Format) > 1 {
		return fmt.Errorf("--json and --format flags are NOT compatible")
	}
	if !opts.DoDownload && (opts.SkipExisting || opts.DownloadDir != ".") {
		return fmt.Errorf(`found flags that are can only be used with "--download"`)
	} else if opts.AddClient == "" && util.CountNonZeroVariables(
		opts.AddCategoryAuto, opts.AddCategory, opts.AddClient, opts.AddPaused, opts.AddRespectNoadd, opts.AddSavePath) > 0 {
		return fmt.Errorf(`found flags that are can only be used with "--add-client"`)
	}
	if !opts.DoDownload && opts.AddClient == "" && (opts.SaveOkFilename != "" || opts.SaveFailFilename != "") {
		return fmt.Errorf(`found flags that are can only be used with "--download" or "--add-client"`)
	}
	if util.CountNonZeroVariables(opts.SkipExisting, opts.Rename) > 1 {
		return fmt.Errorf("--skip-existing and --rename flags are NOT compatible")
	}
	if opts.LargestFlag {
		opts.SortFlag = "size"
		opts.OrderFlag = "desc"
	} else if opts.LatestFlag {
		opts.SortFlag = constants.NONE
		opts.StartPage = "0"
		opts.OnePage = true
	} else if opts.NewestFlag {
		opts.SortFlag = "time"
		opts.OrderFlag = "desc"
		opts.OnePage = true
	}
	var tagList = util.SplitCsv(opts.Tag)
	var excludesList = util.SplitCsv(opts.Excludes)
	var includesList [][]string
	for _, include := range opts.Includes {
		includesList = append(includesList, util.SplitCsv(include))
	}
	minTorrentSize, _ := util.RAMInBytes(opts.MinTorrentSizeStr)
	maxTorrentSize, _ := util.RAMInBytes(opts.MaxTorrentSizeStr)
	maxTotalSize, _ := util.RAMInBytes(opts.MaxTotalSizeStr)
	desc := false
	if opts.OrderFlag == "desc" {
		desc = true
	}
	freeTimeAtLeast := int64(0)
	if opts.FreeTimeAtLeastStr != "" {
		t, err := util.ParseTimeDuration(opts.FreeTimeAtLeastStr)
		if err != nil {
			return fmt.Errorf("invalid --free-time value %s: %w", opts.FreeTimeAtLeastStr, err)
		}
		freeTimeAtLeast = t
	}
	var publishedAfter int64
	if opts.PublishedAfterStr != "" {
		publishedAfter, err = util.ParseTime(opts.PublishedAfterStr, nil)
		if err != nil {
			return fmt.Errorf("invalid published-after: %w", err)
		}
	}
	if opts.Nohr && siteInstance.GetSiteConfig().GlobalHnR {
		log.Errorf("No torrents will be downloaded: site %s enforces global HnR policy",
			siteInstance.GetName(),
		)
		return nil
	}
	var clientInstance client.Client
	var clientAddTorrentOption *client.TorrentOption
	var clientAddFixedTags []string
	if opts.AddClient != "" {
		clientInstance, err = env.Clients.CreateClient(opts.AddClient)
		if err != nil {
			return fmt.Errorf("failed to create client %s: %w", opts.AddClient, err)
		}
		status, err := clientInstance.GetStatus(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return fmt.Errorf("failed to get client %s status: %w", clientInstance.GetName(), err)
		}
		if opts.AddRespectNoadd && status.NoAdd {
			log.Warnf("Client has _noadd flag and --add-respect-noadd flag is set. Abort task")
			return nil
		}
		clientAddTorrentOption = &client.TorrentOption{
			Pause:    opts.AddPaused,
			SavePath: opts.AddSavePath,
		}
		clientAddFixedTags = []string{client.GenerateTorrentTagFromSite(siteInstance.GetName())}
		if opts.AddTags != "" {
			clientAddFixedTags = append(clientAddFixedTags, util.SplitCsv(opts.AddTags)...)
		}
	}
	flowControlInterval := config.DEFAULT_SITE_FLOW_CONTROL_INTERVAL
	if siteInstance.GetSiteConfig().FlowControlInterval > 0 {
		flowControlInterval = siteInstance.GetSiteConfig().FlowControlInterval
	}
	var saveFile, saveOkFile, saveFailFile, saveJsonFile *os.File
	var saveFiles = []**os.File{&saveFile, &saveOkFile, &saveFailFile, &saveJsonFile}
	defer func() {
		for _, file := range saveFiles {
			if *file != nil {
				(*file).Close()
			}
		}
	}()
	for i, filename := range []string{opts.SaveFilename, opts.SaveOkFilename, opts.SaveFailFilename, opts.SaveJsonFilename} {
		if filename != "" {
			if opts.SaveAppend {
				*saveFiles[i], err = os.OpenFile(filename, os.O_APPEND|os.O_CREATE|os.O_WRONLY, constants.PERM)
			} else {
				*saveFiles[i], err = os.OpenFile(filename, os.O_TRUNC|os.O_CREATE|os.O_WRONLY, constants.PERM)
			}
			if err != nil {
				return fmt.Errorf("failed to create save file %s: %w", filename, err)
			}
		}
	}
	var renameTemplate, outputTemplate *template.Template
	if opts.Rename != "" {
		if renameTemplate, err = templates.GetTemplate(opts.Rename); err != nil {
			return fmt.Errorf("invalid rename template: %v", err)
		}
	}
	if opts.Format != "" {
		if outputTemplate, err = templates.GetTemplate(opts.Format); err != nil {
			return fmt.Errorf("invalid format template: %v", err)
		}
	}

	if saveJsonFile != nil && !opts.SaveAppend {
		saveJsonFile.WriteString("[\n")
	}

	cntTorrents := int64(0)
	cntAllTorrents := int64(0)
	totalSize := int64(0)
	totalAllSize := int64(0)
	errorCnt := int64(0)
	consecutiveFail := int64(0)
	var torrents []*site.Torrent
	var marker = opts.StartPage
	var lastMarker = ""
	doneHandle := func() {
		fmt.Fprintf(env.Errors,
			"\n"+`Done. Torrents / AllTorrents / LastPage: %s (%d) / %s (%d) / "%s"; ErrorCnt: %d`+"\n",
			util.BytesSize(float64(totalSize)),
			cntTorrents,
			util.BytesSize(float64(totalAllSize)),
			cntAllTorrents,
			lastMarker,
			errorCnt,
		)
		if saveJsonFile != nil && !opts.SaveAppend {
			saveJsonFile.WriteString("]\n")
		}
	}
	defer doneHandle()
mainloop:
	for ctx.Err() == nil {
		now := util.Now()
		lastMarker = marker
		log.Printf("Get torrents with page parker '%s'", marker)
		torrents, marker, err = siteInstance.GetAllTorrents(ctx, opts.SortFlag, desc, marker, opts.BaseUrl)
		if ctx.Err() != nil {
			break
		}
		cntTorrentsThisPage := 0

		if err != nil {
			log.Errorf("Failed to fetch page %s torrents: %v", lastMarker, err)
			break
		}
		if len(torrents) == 0 {
			log.Warnf("No torrents found in page %s (may be an error). Abort", lastMarker)
			break
		}
		cntAllTorrents += int64(len(torrents))
		for i, torrent := range torrents {
			if ctx.Err() != nil {
				break mainloop
			}
			totalAllSize += torrent.Size
			if minTorrentSize >= 0 && torrent.Size < minTorrentSize {
				log.Debugf("Skip torrent %s due to size %d < minTorrentSize", torrent.Name, torrent.Size)
				if opts.SortFlag == "size" && desc {
					break mainloop
				} else {
					continue
				}
			}
			if maxTorrentSize >= 0 && torrent.Size > maxTorrentSize {
				log.Debugf("Skip torrent %s due to size %d > maxTorrentSize", torrent.Name, torrent.Size)
				if opts.SortFlag == "size" && !desc {
					break mainloop
				} else {
					continue
				}
			}
			if publishedAfter > 0 && torrent.Time < publishedAfter {
				log.Debugf("Skip torrent %s due to too old", torrent.Name)
				if opts.SortFlag == "time" && desc {
					break mainloop
				} else {
					continue
				}
			}
			if !opts.OnlyDownloaded && !opts.IncludeDownloaded && torrent.IsActive {
				log.Debugf("Skip active torrent %s", torrent.Name)
				continue
			}
			if opts.OnlyDownloaded && !torrent.IsActive {
				log.Debugf("Skip non-active torrent %s", torrent.Name)
				continue
			}
			if opts.MinSeeders >= 0 && torrent.Seeders < opts.MinSeeders {
				log.Debugf("Skip torrent %s due to too few seeders", torrent.Name)
				if opts.SortFlag == "seeders" && desc {
					break mainloop
				} else {
					continue
				}
			}
			if opts.MaxSeeders >= 0 && torrent.Seeders > opts.MaxSeeders {
				log.Debugf("Skip torrent %s due to too more seeders", torrent.Name)
				if opts.SortFlag == "seeders" && !desc {
					break mainloop
				} else {
					continue
				}
			}
			if opts.Filter != "" && !torrent.MatchFilter(opts.Filter) {
				log.Debugf("Skip torrent %s due to filter %s does NOT match", torrent.Name, opts.Filter)
				continue
			}
			if len(tagList) > 0 && !torrent.HasAnyTag(tagList) {
				log.Debugf("Skip torrent %s due to it does not contain any tag of %v", torrent.Name, tagList)
				continue
			}
			if torrent.MatchFiltersOr(excludesList) {
				log.Debugf("Skip torrent %s due to excludes matches", torrent.Name)
				continue
			}
			if !torrent.MatchFiltersAndOr(includesList) {
				log.Debugf("Skip torrent %s due to includes does NOT match", torrent.Name)
				continue
			}
			if opts.FreeOnly {
				if torrent.DownloadMultiplier != 0 {
					log.Debugf("Skip non-free torrent %s", torrent.Name)
					continue
				}
				if freeTimeAtLeast > 0 && torrent.DiscountEndTime > 0 && torrent.DiscountEndTime < now+freeTimeAtLeast {
					log.Debugf("Skip torrent %s which remaining free time is too short", torrent.Name)
					continue
				}
			}
			if opts.Nohr && torrent.HasHnR {
				log.Debugf("Skip HR torrent %s", torrent.Name)
				continue
			}
			if opts.NoPaid && torrent.Paid && !torrent.Bought {
				log.Debugf("Skip paid torrent %s", torrent.Name)
				continue
			}
			if opts.NoNeutral && torrent.Neutral {
				log.Debugf("Skip neutral torrent %s", torrent.Name)
				continue
			}
			if maxTotalSize >= 0 && totalSize+torrent.Size > maxTotalSize {
				log.Debugf("Skip torrent %s which would break max total size limit", torrent.Name)
				if opts.SortFlag == "size" && !desc {
					break mainloop
				} else {
					continue
				}
			}
			if opts.MaxTorrents >= 0 && cntTorrents+1 > opts.MaxTorrents {
				break mainloop
			}
			if maxTotalSize >= 0 && totalSize+torrent.Size > maxTotalSize {
				break mainloop
			}
			if saveFile != nil {
				saveFile.WriteString(torrent.Id + "\n")
			}
			if saveJsonFile != nil {
				if !opts.SaveAppend && cntTorrents > 0 {
					saveJsonFile.WriteString(",")
				}
				if err = util.PrintJson(saveJsonFile, torrent); err != nil {
					log.Errorf("Failed to print json of torrent %v: %v", torrent, err)
				}
			}
			cntTorrents++
			cntTorrentsThisPage++
			totalSize += torrent.Size
			if !opts.DoDownload && opts.AddClient == "" {
				if outputTemplate != nil {
					buf := &bytes.Buffer{}
					if err := outputTemplate.Execute(buf, torrent); err == nil {
						fmt.Fprintln(env.Output, strings.TrimSpace(buf.String()))
					} else {
						log.Errorf("Torrent render error: %v", err)
					}
				} else if opts.ShowJson {
					util.PrintJson(env.Output, torrent)
				} else {
					site.PrintTorrents(env.Output, []*site.Torrent{torrent}, "", now, cntTorrents != 1, opts.Dense, nil)
				}
				continue
			}
			var err error
			filename := ""
			if opts.DoDownload && opts.SkipExisting && torrent.Id != "" {
				filename = fmt.Sprintf("%s.%s.torrent", sitename, torrent.ID())
				if util.FileExistsWithOptionalSuffix(filepath.Join(opts.DownloadDir, filename),
					constants.ProcessedFilenameSuffixes...) {
					log.Debugf("Skip downloading local-existing torrent %s (%s)", torrent.Name, torrent.Id)
					continue
				}
			}
			if i > 0 && opts.SlowMode && !waitForBatchRequest(ctx, 3*time.Second) {
				break mainloop
			}
			if ctx.Err() != nil {
				break mainloop
			}
			var torrentContent []byte
			var _filename string
			if torrent.DownloadUrl != "" {
				torrentContent, _filename, _, err = siteInstance.DownloadTorrent(ctx, torrent.DownloadUrl)
			} else {
				torrentContent, _filename, _, err = siteInstance.DownloadTorrent(ctx, torrent.Id)
			}
			if ctx.Err() != nil {
				break mainloop
			}
			if err != nil {
				fmt.Fprintf(env.Errors, "torrent %s (%s): failed to download: %v\n", torrent.Id, torrent.Name, err)
				consecutiveFail++
				if opts.MaxConsecutiveFail >= 0 && consecutiveFail > opts.MaxConsecutiveFail {
					log.Errorf("Abort due to too many consecutive fails to download torrent from site")
					break mainloop
				}
			} else {
				consecutiveFail = 0
				if tinfo, err := torrentutil.ParseTorrent(torrentContent); err != nil {
					fmt.Fprintf(env.Errors, "torrent %s (%s): failed to parse: %v\n", torrent.Id, torrent.Name, err)
				} else {
					if opts.DoDownload {
						if filename == "" {
							if renameTemplate != nil {
								name, err := torrentutil.RenameTorrent(renameTemplate, sitename, torrent.Id, _filename, tinfo, false)
								if err == nil {
									filename = name
								} else {
									filename = _filename
									log.Errorf("torrent %s rename template render failed and is not renamed: %v", torrent.Id, err)
								}
							} else {
								filename = _filename
							}
						}
						err = atomic.WriteFile(filepath.Join(opts.DownloadDir, filename), bytes.NewReader(torrentContent))
						if err != nil {
							fmt.Fprintf(env.Errors, "torrent %s: failed to write to %s/file %s: %v\n",
								torrent.Id, opts.DownloadDir, _filename, err)
						} else {
							fmt.Fprintf(env.Errors, "torrent %s - %s (%s): downloaded to %s/%s\n", torrent.Id, torrent.Name,
								util.BytesSize(float64(torrent.Size)), opts.DownloadDir, filename)
						}
					} else if opts.AddClient != "" {
						tags := []string{}
						tags = append(tags, clientAddFixedTags...)
						ratioLimit := float64(0)
						if tinfo.IsPrivate() {
							tags = append(tags, config.PRIVATE_TAG)
						} else {
							tags = append(tags, config.PUBLIC_TAG)
							ratioLimit = env.PublicTorrentRatioLimit
						}
						if torrent.HasHnR || siteInstance.GetSiteConfig().GlobalHnR {
							tags = append(tags, config.HR_TAG)
						}
						clientAddTorrentOption.Tags = tags
						clientAddTorrentOption.RatioLimit = ratioLimit
						if opts.AddCategoryAuto {
							clientAddTorrentOption.Category = sitename
						} else {
							clientAddTorrentOption.Category = opts.AddCategory
						}
						if opts.Rename != "" {
							if renameTemplate != nil {
								name, err := torrentutil.RenameTorrent(renameTemplate, sitename, torrent.Id, _filename, tinfo, false)
								if err == nil {
									clientAddTorrentOption.Name = name
								} else {
									log.Errorf("torrent %s rename template render failed and is not renamed: %v", torrent.Id, err)
								}
							}
						}
						err = clientInstance.AddTorrent(ctx, torrentContent, clientAddTorrentOption, nil)
						if err != nil {
							if ctx.Err() != nil {
								break mainloop
							}
							fmt.Fprintf(env.Errors, "torrent %s (%s): failed to add to client: %v\n", torrent.Id, torrent.Name, err)
						} else {
							fmt.Fprintf(env.Errors, "torrent %s - %s (%s) (seeders=%d, time=%s): added to client\n", torrent.Id,
								torrent.Name, util.BytesSize(float64(torrent.Size)),
								torrent.Seeders, util.FormatDuration(now-torrent.Time))
						}
					}
				}
			}
			if err != nil {
				errorCnt++
				if saveFailFile != nil {
					saveFailFile.WriteString(torrent.Id + "\n")
				}
			} else {
				if saveOkFile != nil {
					saveOkFile.WriteString(torrent.Id + "\n")
				}
			}
		} // current page torrents loop
		if opts.OnePage || marker == "" {
			break
		}
		if cntTorrentsThisPage == 0 {
			if opts.AllowBreak {
				break
			} else {
				log.Warnf("Warning, current page %s has no torrents that fulfil all conditions.", lastMarker)
			}
		}
		log.Warnf("Finish handling page %s. Torrents(Size/Cnt) | AllTorrents(Size/Cnt) till now: %s/%d | %s/%d. "+
			"Will process next page %s in %d seconds. Press Ctrl + C to stop",
			lastMarker, util.BytesSize(float64(totalSize)), cntTorrents,
			util.BytesSize(float64(totalAllSize)), cntAllTorrents, marker, flowControlInterval)
		if !waitForBatchRequest(ctx, time.Duration(flowControlInterval)*time.Second) {
			break
		}
	} // main loop
	if ctx.Err() != nil && errorCnt > 0 {
		return fmt.Errorf("%d errors before download was interrupted", errorCnt)
	}
	return nil
}

func waitForBatchRequest(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
	return ctx.Err() == nil
}
