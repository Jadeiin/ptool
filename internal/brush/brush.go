package brush

import (
	"context"
	"fmt"
	"io"
	"math/rand"

	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/brush/stats"
	"github.com/sagan/ptool/internal/brush/strategy"
	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/site"
	torrentutil "github.com/sagan/ptool/internal/torrent"
	"github.com/sagan/ptool/internal/util"
)

type Options struct {
	DryRun    bool
	AddPaused bool
	Ordered   bool
	Force     bool
	MaxSites  int64
	StatsFile string
}

func Run(clientInstance client.Client, sitenames []string, opts Options, openSite func(string) (site.Site, error), output io.Writer) error {
	if clientInstance.GetClientConfig().Type == "transmission" {
		log.Warnf("Warning: brush function of transmission client has NOT been tested")
	}
	if !opts.Ordered {
		rand.Shuffle(len(sitenames), func(i, j int) { sitenames[i], sitenames[j] = sitenames[j], sitenames[i] })
	}
	sitenames = util.UniqueSlice(sitenames)
	cntSuccessSite := int64(0)
	cntSkipSite := int64(0)
	cntAddTorrents := int64(0)
	cntDeleteTorrents := int64(0)
	recordStats := !opts.DryRun && opts.StatsFile != ""
	var snapshot *torrentSnapshot

	for i, sitename := range sitenames {
		siteInstance, err := openSite(sitename)
		if err != nil {
			log.Errorf("Failed to get instance of site %s: %v", sitename, err)
			continue
		}
		log.Printf("Brush client %s site %s", clientInstance.GetName(), sitename)
		status, err := clientInstance.GetStatus(context.Background())
		if err != nil {
			log.Printf("Failed to get client %s status: %v", clientInstance.GetName(), err)
			continue
		}
		noadd := !opts.Force && status.NoAdd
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
		if !opts.DryRun && len(result.DeleteTorrents) > 0 {
			// The cached snapshot may predate a category change in the client.
			status, snapshot, err = refreshTorrentSnapshot(clientInstance)
			if err != nil {
				log.Warnf("Failed to refresh client %s before deleting torrents: %v", clientInstance.GetName(), err)
				continue
			}
			noadd = !opts.Force && status.NoAdd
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
		if !opts.DryRun && len(deleteTorrentInfoHashes) > 0 {
			attemptedWrite = true
			err := client.DeleteTorrentsAuto(clientInstance, deleteTorrentInfoHashes)
			log.Printf("Delete torrents result: error=%v", err)
			if err == nil {
				cntDeleteTorrents += int64(len(deleteTorrentInfoHashes))
				if recordStats {
					if err := stats.AppendTorrentStats(opts.StatsFile, brushSiteOption.Now, 1, deleteTorrentStats); err != nil {
						log.Warnf("Failed to append torrent stats: %v", err)
					}
				}
			}
		}

		// stall
		for _, torrent := range result.StallTorrents {
			log.Printf("Stall client %s torrent: %v / %v / %v",
				clientInstance.GetName(), torrent.Name, torrent.InfoHash, torrent.Msg)
			if opts.DryRun {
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
			if !opts.DryRun {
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
			if opts.DryRun {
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
			if opts.DryRun {
				continue
			}
			torrentdata, _, _, err := siteInstance.DownloadTorrent(context.Background(), torrent.DownloadUrl)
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
				Pause:            opts.AddPaused,
				Category:         config.BRUSH_CAT,
				Tags:             tags,
				UploadSpeedLimit: siteInstance.GetSiteConfig().TorrentUploadSpeedLimitValue,
			}
			attemptedWrite = true
			err = clientInstance.AddTorrent(context.Background(), torrentdata, torrentOption, torrent.Meta)
			log.Printf("Add torrent result: error=%v", err)
			if err == nil {
				addedRootDirs[tinfo.RootDir] = true
				cntAddTorrents++
			}
		}

		plannedAdditions := len(result.AddTorrents) > 0
		if attemptedWrite || (!opts.DryRun && plannedAdditions) {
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
		if opts.MaxSites >= 0 && cntSuccessSite >= opts.MaxSites {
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

	fmt.Fprintf(output, "Finish brushing %d sites: successSites=%d, skipSites=%d; Added / Deleted torrents: %d / %d\n",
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
	status, err := instance.GetStatus(context.Background())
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
