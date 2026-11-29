package brush

import (
	"fmt"
	"math/rand"
	"path/filepath"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/client"
	"github.com/sagan/ptool/cmd"
	"github.com/sagan/ptool/cmd/brush/strategy"
	"github.com/sagan/ptool/config"
	"github.com/sagan/ptool/site"
	"github.com/sagan/ptool/stats"
	"github.com/sagan/ptool/util"
	"github.com/sagan/ptool/util/torrentutil"
)

var command = &cobra.Command{
	Use:         "brush {client} {site | group}...",
	Annotations: map[string]string{"cobra-prompt-dynamic-suggestions": "brush"},
	Short:       "Brush sites using client.",
	Long:        `Brush sites using client.`,
	Args:        cobra.MatchAll(cobra.MinimumNArgs(2), cobra.OnlyValidArgs),
	RunE:        brush,
}

var (
	dryRun    = false
	addPaused = false
	ordered   = false
	force     = false
	maxSites  = int64(0)
)

func init() {
	command.Flags().BoolVarP(&dryRun, "dry-run", "d", false, "Dry run. Do not actually controlling client")
	command.Flags().BoolVarP(&addPaused, "add-paused", "", false, "Add torrents to client in paused state")
	command.Flags().BoolVarP(&ordered, "ordered", "", false, "Brush sites provided in order")
	command.Flags().BoolVarP(&force, "force", "", false, `Force mode. Ignore "`+config.NOADD_TAG+`" flag tag in client`)
	command.Flags().Int64VarP(&maxSites, "max-sites", "", -1, "Allowed max succcess sites number, -1 == no limit")
	cmd.RootCmd.AddCommand(command)
}

func brush(_ *cobra.Command, args []string) error {
	clientName := args[0]
	sitenames := config.ParseGroupAndOtherNamesWithoutDeduplicate(args[1:]...)
	clientInstance, err := client.CreateClient(clientName)
	if err != nil {
		return err
	}
	lock, err := config.LockConfigDirFile(fmt.Sprintf(config.CLIENT_LOCK_FILE, clientName))
	if err != nil {
		return err
	}
	defer lock.Unlock()
	if clientInstance.GetClientConfig().Type == "transmission" {
		log.Warnf("Warning: brush function of transmission client has NOT been tested")
	}
	if !ordered {
		rand.Shuffle(len(sitenames), func(i, j int) { sitenames[i], sitenames[j] = sitenames[j], sitenames[i] })
	}
	sitenames = util.UniqueSlice(sitenames)
	cntSuccessSite := int64(0)
	cntSkipSite := int64(0)
	cntAddTorrents := int64(0)
	cntDeleteTorrents := int64(0)
	recordStats := !dryRun && config.Get().BrushEnableStats
	statsFilename := filepath.Join(config.ConfigDir, config.STATS_FILENAME)
	var snapshot *torrentSnapshot

	for i, sitename := range sitenames {
		siteInstance, err := site.CreateSite(sitename)
		if err != nil {
			log.Errorf("Failed to get instance of site %s: %v", sitename, err)
			continue
		}
		log.Printf("Brush client %s site %s", clientInstance.GetName(), sitename)
		status, err := clientInstance.GetStatus()
		if err != nil {
			log.Printf("Failed to get client %s status: %v", clientInstance.GetName(), err)
			continue
		}
		noadd := !force && status.NoAdd
		var siteTorrents []*site.Torrent
		if uploadBandwidthFull(status) {
			log.Printf(
				"Client %s upload bandwidth is already full (Up speed/limit: %s/s/%s/s). Do not fetch site new torrents\n",
				clientInstance.GetName(),
				util.BytesSize(float64(status.UploadSpeed)),
				util.BytesSize(float64(status.UploadSpeedLimit)),
			)
		} else if !siteInstance.GetSiteConfig().BrushAllowHr && siteInstance.GetSiteConfig().GlobalHnR {
			log.Printf("Site %s enforces global HnR. Do not fetch site new torrents", sitename)
		} else if noadd {
			log.Printf("Client %s in NoAdd status. Do not fetch site new torrents", clientInstance.GetName())
		} else {
			siteTorrents, err = siteInstance.GetLatestTorrents(true)
			if err != nil {
				log.Printf("failed to fetch site %s torrents: %v", sitename, err)
			}
		}

		if snapshot == nil {
			snapshot, err = loadTorrentSnapshot(clientInstance)
			if err != nil {
				log.Printf("Failed to get client %s torrents: %v ", clientInstance.GetName(), err)
				continue
			}
		}
		brushSiteOption := strategy.GetBrushSiteOptions(siteInstance, util.Now())
		brushMaxTorrents := clientInstance.GetClientConfig().BrushMaxTorrents
		if siteInstance.GetSiteConfig().BrushAllowAddTorrentsPercent != 0 {
			p := float64(siteInstance.GetSiteConfig().BrushAllowAddTorrentsPercent) / 100.0
			brushMaxTorrents = int64(p * float64(clientInstance.GetClientConfig().BrushMaxTorrents))
		}

		currentTorrents := snapshot.countsBySite[sitename]
		brushSiteOption.AllowAddTorrents = brushMaxTorrents - currentTorrents
		brushClientOption := strategy.GetBrushClientOptions(clientInstance)
		result := strategy.Decide(status, snapshot.torrents, siteTorrents, brushSiteOption, brushClientOption)
		if !dryRun && len(result.DeleteTorrents) > 0 {
			// The cached snapshot may predate a category change in the client.
			status, snapshot, err = refreshTorrentSnapshot(clientInstance)
			if err != nil {
				log.Warnf("Failed to refresh client %s before deleting torrents: %v", clientInstance.GetName(), err)
				continue
			}
			noadd = !force && status.NoAdd
			availableSiteTorrents := siteTorrents
			if noadd || uploadBandwidthFull(status) {
				availableSiteTorrents = nil
			}
			currentTorrents = snapshot.countsBySite[sitename]
			brushSiteOption.AllowAddTorrents = brushMaxTorrents - currentTorrents
			brushSiteOption.Now = util.Now()
			result = strategy.Decide(status, snapshot.torrents, availableSiteTorrents, brushSiteOption, brushClientOption)
		}
		log.Printf("Site %s already have %d torrents, max %d, allow %d", sitename,
			currentTorrents, brushMaxTorrents, brushSiteOption.AllowAddTorrents)
		log.Printf(
			"Brush Options: minDiskSpace=%v, slowUploadSpeedTier=%v, torrentUploadSpeedLimit=%v/s,"+
				" maxDownloadingTorrents=%d, maxTorrents=%d, minRatio=%f",
			util.BytesSize(float64(brushClientOption.MinDiskSpace)),
			util.BytesSize(float64(brushClientOption.SlowUploadSpeedTier)),
			util.BytesSize(float64(brushSiteOption.TorrentUploadSpeedLimit)),
			brushClientOption.MaxDownloadingTorrents,
			brushClientOption.MaxTorrents,
			brushClientOption.MinRatio,
		)
		log.Printf(
			"Current client %s torrents: %d; Download speed / limit: %s/s / %s/s; "+
				"Upload speed / limit: %s/s / %s/s;Free disk space: %s;",
			clientInstance.GetName(),
			len(snapshot.torrents),
			util.BytesSize(float64(status.DownloadSpeed)),
			util.BytesSize(float64(status.DownloadSpeedLimit)),
			util.BytesSize(float64(status.UploadSpeed)),
			util.BytesSize(float64(status.UploadSpeedLimit)),
			util.BytesSize(float64(status.FreeSpaceOnDisk)),
		)
		log.Printf(
			"Fetched site %s torrents: %d; Client add / modify / stall / delete torrents: %d / %d / %d / %d. Msg: %s",
			siteInstance.GetName(),
			len(siteTorrents),
			len(result.AddTorrents),
			len(result.ModifyTorrents),
			len(result.StallTorrents),
			len(result.DeleteTorrents),
			result.Msg,
		)

		attemptedWrite := false
		// delete
		var deleteTorrentStats []*stats.TorrentStat
		var deleteTorrentInfoHashes []string
		log.Printf("Delete torrents:")
		for _, torrent := range result.DeleteTorrents {
			clientTorrent := snapshot.byHash[torrent.InfoHash]
			// double check
			if clientTorrent == nil || clientTorrent.Category != config.BRUSH_CAT {
				log.Warnf("Invalid torrent deletion target: %s", torrent.InfoHash)
				continue
			}
			duration := brushSiteOption.Now - clientTorrent.Atime
			log.Printf("Torrent %s (%v): %v", torrent.Name, torrent.InfoHash, torrent.Msg)
			log.Printf("Total Dl / Up: %s / %s; Lifespan: %s; Average lifespan Dl / Up speed: %s/s / %s/s",
				util.BytesSize(float64(clientTorrent.Downloaded)),
				util.BytesSize(float64(clientTorrent.Uploaded)),
				util.GetDurationString(duration),
				util.BytesSize(float64(clientTorrent.Downloaded)/float64(duration)),
				util.BytesSize(float64(clientTorrent.Uploaded)/float64(duration)),
			)
			if recordStats {
				deleteTorrentStats = append(deleteTorrentStats, &stats.TorrentStat{
					Client:     clientInstance.GetName(),
					Site:       clientTorrent.GetSiteFromTag(),
					InfoHash:   clientTorrent.InfoHash,
					Category:   clientTorrent.Category,
					Name:       clientTorrent.Name,
					Atime:      clientTorrent.Atime,
					Size:       clientTorrent.Size,
					Uploaded:   clientTorrent.Uploaded,
					Downloaded: clientTorrent.Downloaded,
					Msg:        torrent.Msg,
				})
			}
			deleteTorrentInfoHashes = append(deleteTorrentInfoHashes, clientTorrent.InfoHash)
		}
		if !dryRun && len(deleteTorrentInfoHashes) > 0 {
			attemptedWrite = true
			err := client.DeleteTorrentsAuto(clientInstance, deleteTorrentInfoHashes)
			log.Printf("Delete torrents result: error=%v", err)
			if err == nil {
				cntDeleteTorrents += int64(len(deleteTorrentInfoHashes))
				if recordStats {
					if err := stats.AppendTorrentStats(statsFilename, brushSiteOption.Now, 1, deleteTorrentStats); err != nil {
						log.Warnf("Failed to append torrent stats: %v", err)
					}
				}
			}
		}

		// stall
		for _, torrent := range result.StallTorrents {
			log.Printf("Stall client %s torrent: %v / %v / %v",
				clientInstance.GetName(), torrent.Name, torrent.InfoHash, torrent.Msg)
			if dryRun {
				continue
			}
			attemptedWrite = true
			err := clientInstance.ModifyTorrent(torrent.InfoHash, &client.TorrentOption{
				DownloadSpeedLimit: strategy.STALL_DOWNLOAD_SPEED,
			}, torrent.Meta)
			log.Printf("Stall torrent result: error=%v", err)
		}

		// resume
		if len(result.ResumeTorrents) > 0 {
			for _, torrent := range result.ResumeTorrents {
				log.Printf("Resume client %s torrent: %v / %v / %v",
					clientInstance.GetName(), torrent.Name, torrent.InfoHash, torrent.Msg)
			}
			if !dryRun {
				attemptedWrite = true
				err := clientInstance.ResumeTorrents(util.Map(result.ResumeTorrents,
					func(t strategy.AlgorithmOperationTorrent) string {
						return t.InfoHash
					}))
				log.Printf("Resume torrents result: error=%v", err)
			}
		}

		// modify
		for _, torrent := range result.ModifyTorrents {
			log.Printf("Modify client %s torrent: %v / %v / %v / %v ",
				clientInstance.GetName(), torrent.Name, torrent.InfoHash, torrent.Msg, torrent.Meta)
			if dryRun {
				continue
			}
			attemptedWrite = true
			err := clientInstance.ModifyTorrent(torrent.InfoHash, nil, torrent.Meta)
			log.Printf("Modify torrent result: error=%v", err)
		}

		// add
		addedRootDirs := map[string]bool{}
		for _, torrent := range result.AddTorrents {
			log.Printf("Add site %s torrent to client %s: %s / %s / %v",
				siteInstance.GetName(), clientInstance.GetName(), torrent.Name, torrent.Msg, torrent.Meta)
			if dryRun {
				continue
			}
			torrentdata, _, _, err := siteInstance.DownloadTorrent(torrent.DownloadUrl)
			if err != nil {
				log.Printf("Failed to download: %s. Skip \n", err)
				continue
			}
			tinfo, err := torrentutil.ParseTorrent(torrentdata)
			if err != nil {
				continue
			}
			pClientTorrent, _ := clientInstance.GetTorrent(tinfo.InfoHash)
			if pClientTorrent != nil {
				log.Printf("Already existing in client. skip\n")
				continue
			}
			if addedRootDirs[tinfo.RootDir] || clientInstance.TorrentRootPathExists(tinfo.RootDir) {
				log.Printf("torrent rootpath %s existing in client. skip\n", tinfo.RootDir)
				continue
			}
			log.Printf("torrent info: %s\n", tinfo.InfoHash)
			tags := []string{client.GenerateTorrentTagFromSite(siteInstance.GetName())}
			if tinfo.IsPrivate() {
				tags = append(tags, config.PRIVATE_TAG)
			} else {
				tags = append(tags, config.PUBLIC_TAG)
			}
			torrentOption := &client.TorrentOption{
				Name:             torrent.Name,
				Pause:            addPaused,
				Category:         config.BRUSH_CAT,
				Tags:             tags,
				UploadSpeedLimit: siteInstance.GetSiteConfig().TorrentUploadSpeedLimitValue,
			}
			attemptedWrite = true
			err = clientInstance.AddTorrent(torrentdata, torrentOption, torrent.Meta)
			log.Printf("Add torrent result: error=%v", err)
			if err == nil {
				addedRootDirs[tinfo.RootDir] = true
				cntAddTorrents++
			}
		}

		plannedAdditions := len(result.AddTorrents) > 0
		if attemptedWrite || (!dryRun && plannedAdditions) {
			// A site download can span a change to the client's _noadd tag.
			snapshot = nil
			clientInstance.PurgeCache()
		}
		if plannedAdditions {
			cntSuccessSite++
		} else {
			cntSkipSite++
		}
		if noadd {
			log.Printf("Client in NoAdd status. Skip follow sites.")
			cntSkipSite += int64(len(sitenames) - 1 - i)
			break
		}
		if maxSites >= 0 && cntSuccessSite >= maxSites {
			log.Printf("MaxSites reached. Stop brushing.")
			cntSkipSite += int64(len(sitenames) - 1 - i)
			break
		}
		if !result.CanAddMore {
			log.Printf("Client capacity is full. Stop brushing.")
			cntSkipSite += int64(len(sitenames) - 1 - i)
			break
		}
		if i < len(sitenames)-1 && attemptedWrite {
			util.Sleep(3)
		}
	}

	fmt.Printf("Finish brushing %d sites: successSites=%d, skipSites=%d; Added / Deleted torrents: %d / %d\n",
		len(sitenames), cntSuccessSite, cntSkipSite, cntAddTorrents, cntDeleteTorrents)
	if cntSuccessSite == 0 {
		return fmt.Errorf("no sites successed")
	}
	return nil
}

func uploadBandwidthFull(status *client.Status) bool {
	return status.UploadSpeedLimit > 0 && (status.UploadSpeedLimit < strategy.SLOW_UPLOAD_SPEED ||
		float64(status.UploadSpeed)/float64(status.UploadSpeedLimit) >= strategy.BANDWIDTH_FULL_PERCENT)
}

type torrentSnapshot struct {
	torrents     []*client.Torrent
	byHash       map[string]*client.Torrent
	countsBySite map[string]int64
}

func refreshTorrentSnapshot(instance client.Client) (*client.Status, *torrentSnapshot, error) {
	instance.PurgeCache()
	status, err := instance.GetStatus()
	if err != nil {
		return nil, nil, err
	}
	snapshot, err := loadTorrentSnapshot(instance)
	return status, snapshot, err
}

func loadTorrentSnapshot(instance client.Client) (*torrentSnapshot, error) {
	torrents, err := instance.GetTorrents("", config.BRUSH_CAT, true)
	if err != nil {
		return nil, err
	}
	snapshot := &torrentSnapshot{
		torrents:     torrents,
		byHash:       make(map[string]*client.Torrent, len(torrents)),
		countsBySite: make(map[string]int64),
	}
	for _, torrent := range torrents {
		snapshot.byHash[torrent.InfoHash] = torrent
		snapshot.countsBySite[torrent.GetSiteFromTag()]++
	}
	return snapshot, nil
}
