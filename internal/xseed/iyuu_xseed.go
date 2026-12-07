package xseed

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/site"
	torrentutil "github.com/sagan/ptool/internal/torrent"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/xseed/iyuu"
)

type IYUUOptions struct {
	AddCategory        string
	AddPaused          bool
	AddTags            string
	Category           string
	Check              bool
	DryRun             bool
	ExcludeSites       string
	Filter             string
	IncludeSites       string
	IyuuRequestServer  string
	MaxConsecutiveFail int64
	MaxTorrentSizeStr  string
	MaxXseedTorrents   int64
	MinTorrentSizeStr  string
	SlowMode           bool
	Tag                string
}

func RunIYUU(args []string, opts IYUUOptions, env Environment) error {
	log.Tracef("iyuu token: %s", env.Config.Get().IyuuToken)
	if env.Config.Get().IyuuToken == "" {
		return fmt.Errorf("you must config iyuuToken in ptool.toml to use iyuu functions")
	}

	includeSitesMode := false
	includeSitesFlag := map[string]bool{}
	excludeSitesFlag := map[string]bool{}
	if opts.IncludeSites != "" && opts.ExcludeSites != "" {
		return fmt.Errorf("--include-sites and --exclude-sites flags can NOT be both set")
	}
	if opts.IncludeSites != "" {
		includeSitesMode = true
		sites := env.Config.ParseGroupAndOtherNames(util.SplitCsv(opts.IncludeSites)...)
		for _, site := range sites {
			includeSitesFlag[site] = true
		}
	} else if opts.ExcludeSites != "" {
		sites := env.Config.ParseGroupAndOtherNames(util.SplitCsv(opts.ExcludeSites)...)
		for _, site := range sites {
			excludeSitesFlag[site] = true
		}
	}
	minTorrentSize, _ := util.RAMInBytes(opts.MinTorrentSizeStr)
	maxTorrentSize, _ := util.RAMInBytes(opts.MaxTorrentSizeStr)
	opts.Filter = strings.ToLower(opts.Filter)
	var fixedTags []string
	if opts.AddTags != "" {
		fixedTags = util.SplitCsv(opts.AddTags)
	}

	clientNames := args
	clientInstanceMap := map[string]client.Client{} // clientName => clientInstance
	clientInfoHashesMap := map[string][]string{}
	reqInfoHashes := []string{}

	cntCandidateTargetTorrents := int64(0)
	cntTargetTorrents := int64(0)
	cntXseedTorrents := int64(0)
	cntSucccessXseedTorrents := int64(0)

	for _, clientName := range clientNames {
		clientInstance, err := env.Clients.CreateClient(clientName)
		if err != nil {
			return fmt.Errorf("failed to create client: %w", err)
		}
		clientInstanceMap[clientName] = clientInstance

		torrents, err := clientInstance.GetTorrents("", "", true)
		if err != nil {
			log.Errorf("client %s failed to get torrents: %v", clientName, err)
			continue
		} else {
			log.Tracef("client %s has %d torrents", clientName, len(torrents))
		}
		sort.Slice(torrents, func(i, j int) bool {
			if torrents[i].Size != torrents[j].Size {
				return torrents[i].Size > torrents[j].Size
			}
			a, b := 0, 0
			if torrents[i].HasTag(config.XSEED_TAG) {
				a = 1
			}
			if torrents[j].HasTag(config.XSEED_TAG) {
				b = 1
			}
			if a != b {
				return a < b
			}
			if torrents[i].Atime != torrents[j].Atime {
				return torrents[i].Atime < torrents[j].Atime
			}
			return torrents[i].TrackerDomain < torrents[j].TrackerDomain
		})
		infoHashes := []string{}
		tsize := int64(0)
		var sameSizeTorrentContentPathes []string
		for _, torrent := range torrents {
			// same size torrents may be identical
			if torrent.Size != tsize {
				sameSizeTorrentContentPathes = []string{torrent.ContentPath}
				reqInfoHashes = append(reqInfoHashes, torrent.InfoHash)
				tsize = torrent.Size
			} else if !slices.Contains(sameSizeTorrentContentPathes, torrent.ContentPath) {
				sameSizeTorrentContentPathes = append(sameSizeTorrentContentPathes, torrent.ContentPath)
				reqInfoHashes = append(reqInfoHashes, torrent.InfoHash)
			}
			if opts.Category != "" {
				if opts.Category == constants.NONE {
					if torrent.Category != "" {
						continue
					}
				} else if torrent.Category != opts.Category {
					continue
				}
			} else if strings.HasPrefix(torrent.Category, "_") {
				continue
			}
			if torrent.HasTag(config.NOXSEED_TAG) {
				continue
			}
			if opts.Tag != "" {
				if opts.Tag == constants.NONE {
					if len(torrent.Tags) > 0 {
						continue
					}
				} else if !torrent.HasAnyTag(opts.Tag) {
					continue
				}
			}
			if torrent.State != "seeding" || !torrent.IsFullComplete() ||
				(minTorrentSize >= 0 && torrent.Size < minTorrentSize) ||
				(maxTorrentSize >= 0 && torrent.Size > maxTorrentSize) {
				continue
			}
			if opts.Filter != "" && !strings.Contains(torrent.Name, opts.Filter) {
				continue
			}
			infoHashes = append(infoHashes, torrent.InfoHash)
			cntCandidateTargetTorrents++
		}
		clientInfoHashesMap[clientName] = infoHashes
	}

	if cntCandidateTargetTorrents == 0 {
		fmt.Fprintf(env.Output, "No cadidate torrents to to xseed.")
		return nil
	}

	db, err := iyuu.OpenDB(filepath.Join(env.Config.Dir(), "iyuu.db"))
	if err != nil {
		return err
	}
	connection, err := db.DB()
	if err != nil {
		return err
	}
	defer connection.Close()
	reqInfoHashes = util.UniqueSlice(reqInfoHashes)
	doRequestServer := false
	if opts.IyuuRequestServer == "auto" {
		var lastUpdateTime iyuu.Meta
		db.Where("key = ?", "lastUpdateTime").First(&lastUpdateTime)
		if lastUpdateTime.Value == "" || util.Now()-util.ParseInt(lastUpdateTime.Value) >= 7200 {
			doRequestServer = true
		} else {
			log.Tracef("Fetched iyuu xseed data recently. Do not fetch this time")
		}
	} else if opts.IyuuRequestServer == "yes" {
		doRequestServer = true
	}
	if doRequestServer {
		iyuu.UpdateDB(db, env.HTTP, env.Config.Get().GetIyuuDomain(), env.Config.Get().IyuuToken, reqInfoHashes)
	}

	var sites []iyuu.Site
	var clientTorrents []*iyuu.Torrent
	var clientTorrentsMap = map[string][]*iyuu.Torrent{} // targetInfoHash => iyuuTorrent
	db.Find(&sites)
	db.Where("target_info_hash in ?", reqInfoHashes).Find(&clientTorrents)
	site2LocalMap := iyuu.GenerateIyuu2LocalSiteMap(sites, env.Config.Get().SitesEnabled, env.Sites)
	log.Tracef("iyuu->ptool site map: %v; clientTorrents: len=%d", site2LocalMap, len(clientTorrents))
	for _, torrent := range clientTorrents {
		list := clientTorrentsMap[torrent.TargetInfoHash]
		list = append(list, torrent)
		clientTorrentsMap[torrent.TargetInfoHash] = list
	}

	siteInstancesMap := map[string]site.Site{}
	siteConsecutiveFails := map[string]int64{}
mainloop:
	for i, clientName := range clientNames {
		log.Printf("Start xseeding client (%d/%d) %s", i+1, len(clientName), clientName)
		clientInstance := clientInstanceMap[clientName]
		cnt := len(clientInfoHashesMap[clientName])
		for i, infoHash := range clientInfoHashesMap[clientName] {
			if i > 0 && opts.SlowMode {
				util.Sleep(3)
			}
			xseedTorrents := clientTorrentsMap[infoHash]
			if len(xseedTorrents) == 0 {
				log.Debugf("torrent %s skipped or has no xseed candidates", infoHash)
				continue
			} else {
				log.Debugf("torrent %s has %d xseed candidates", infoHash, len(xseedTorrents))
			}
			targetTorrent, err := clientInstance.GetTorrent(infoHash)
			if err != nil {
				log.Errorf("Failed to get target torrent %s info from client: %v", infoHash, err)
				continue
			}
			cntTargetTorrents++
			log.Tracef("client torrent (%d/%d) %s: name=%s, savePath=%s",
				i+1, cnt,
				targetTorrent.InfoHash, targetTorrent.Name, targetTorrent.SavePath,
			)
			targetTorrentContentFiles, err := clientInstance.GetTorrentContents(infoHash)
			if err != nil {
				log.Tracef("Failed to get target torrent %s contents from client: %v", infoHash, err)
				continue
			}
			for _, xseedTorrent := range xseedTorrents {
				clientExistingTorrent, err := clientInstance.GetTorrent(xseedTorrent.InfoHash)
				if err != nil {
					log.Errorf("Failed to get client existing torrent info for %s", xseedTorrent.InfoHash)
					continue
				}
				sitename := site2LocalMap[xseedTorrent.Sid]
				if sitename == "" {
					log.Tracef("torrent %s xseed candidate torrent %s site sid %d not found in local",
						infoHash, xseedTorrent.InfoHash, xseedTorrent.Sid,
					)
					continue
				}
				if opts.MaxConsecutiveFail >= 0 && siteConsecutiveFails[sitename] > opts.MaxConsecutiveFail {
					log.Debugf("Skip site %s torrent %s as this site has failed too much times", sitename, xseedTorrent.InfoHash)
					continue
				}
				if clientExistingTorrent != nil {
					log.Tracef("xseed candidate %s already existed in client", xseedTorrent.InfoHash)
					if !opts.DryRun {
						tags := []string{}
						removeTags := []string{}
						if !clientExistingTorrent.HasTag(config.XSEED_TAG) {
							tags = append(tags, config.XSEED_TAG)
						}
						siteTag := client.GenerateTorrentTagFromSite(sitename)
						if !clientExistingTorrent.HasTag(siteTag) {
							tags = append(tags, siteTag)
						}
						oldSite := clientExistingTorrent.GetSiteFromTag()
						if oldSite != "" && oldSite != sitename {
							removeTags = append(removeTags, client.GenerateTorrentTagFromSite(oldSite))
						}
						if len(tags) > 0 || len(removeTags) > 0 {
							clientInstance.ModifyTorrent(clientExistingTorrent.InfoHash, &client.TorrentOption{
								Tags:       tags,
								RemoveTags: removeTags,
							}, nil)
						}
					}
					continue
				}
				if (includeSitesMode && !includeSitesFlag[sitename]) || (!includeSitesMode && excludeSitesFlag[sitename]) {
					log.Tracef("skip site %s torrent", sitename)
					continue
				}
				if siteInstancesMap[sitename] == nil {
					siteInstance, err := env.Sites.CreateSite(sitename)
					if err != nil {
						return fmt.Errorf("failed to create iyuu sid %d (local %s) site instance: %w",
							xseedTorrent.Sid, sitename, err)
					}
					siteInstancesMap[sitename] = siteInstance
				}
				siteInstance := siteInstancesMap[sitename]
				log.Printf("Xseed torrent %s (target %s) from site %s (iyuu sid %d) / tid %d",
					xseedTorrent.InfoHash,
					targetTorrent.Name,
					sitename,
					xseedTorrent.Sid,
					xseedTorrent.Tid,
				)
				if opts.DryRun {
					continue
				}
				xseedTorrentContent, _, err := siteInstance.DownloadTorrentById(context.Background(), fmt.Sprint(xseedTorrent.Tid))
				if err != nil {
					log.Errorf("Failed to download torrent from site: %v", err)
					if !strings.Contains(err.Error(), "status=404") {
						siteConsecutiveFails[sitename]++
						if opts.MaxConsecutiveFail >= 0 && siteConsecutiveFails[sitename] == opts.MaxConsecutiveFail {
							log.Errorf("Site %s has consecutively failed (to download torrent) too many times, skip it from now",
								sitename)
						}
					} else {
						siteConsecutiveFails[sitename] = 0
					}
					continue
				}
				siteConsecutiveFails[sitename] = 0
				xseedTorrentInfo, err := torrentutil.ParseTorrent(xseedTorrentContent)
				if err != nil {
					log.Errorf("Failed to parse xseed torrent contents: %v", err)
					continue
				}
				compareResult := CheckFiles(xseedTorrentInfo, targetTorrentContentFiles)
				if compareResult < 0 {
					if compareResult == -2 {
						log.Tracef("xseed candidate is NOT identital with client torrent. (Only ROOT folders diff)")
					} else {
						log.Tracef("xseed candidate is NOT identital with client torrent.")
					}
					continue
				}
				cntXseedTorrents++
				xseedTorrentCategory := targetTorrent.Category
				if opts.AddCategory != "" {
					xseedTorrentCategory = opts.AddCategory
				}
				tags := []string{config.XSEED_TAG, client.GenerateTorrentTagFromSite(sitename)}
				tags = append(tags, fixedTags...)
				ratioLimit := float64(0)
				if xseedTorrentInfo.IsPrivate() {
					tags = append(tags, config.PRIVATE_TAG)
				} else {
					tags = append(tags, config.PUBLIC_TAG)
					ratioLimit = env.Config.Get().PublicTorrentRatioLimit
				}
				err = clientInstance.AddTorrent(context.Background(), xseedTorrentContent, &client.TorrentOption{
					SavePath:     targetTorrent.SavePath,
					Category:     xseedTorrentCategory,
					Tags:         tags,
					Pause:        opts.AddPaused,
					SkipChecking: !opts.Check,
					RatioLimit:   ratioLimit,
				}, nil)
				log.Infof("Add xseed torrent %s result: error=%v", xseedTorrent.InfoHash, err)
				if err == nil {
					cntSucccessXseedTorrents++
				}
				if opts.MaxXseedTorrents >= 0 && cntXseedTorrents >= opts.MaxXseedTorrents {
					break mainloop
				}
			}
		}
	}
	fmt.Fprintf(env.Output, "Done xseed %d clients. Target / Xseed / SuccessXseed torrents: %d / %d / %d\n",
		len(clientNames), cntTargetTorrents, cntXseedTorrents, cntSucccessXseedTorrents)
	return nil
}
