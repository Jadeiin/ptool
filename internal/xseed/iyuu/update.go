package iyuu

import (
	"fmt"

	log "github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/sagan/ptool/internal/httpx"
	"github.com/sagan/ptool/internal/util"
)

func UpdateDB(db *gorm.DB, client httpx.Client, domain, token string, allInfoHashes []string) {
	log.Debugf("Querying iyuu server for xseed info of %d torrents.", len(allInfoHashes))

	// update sites
	iyuuSites, err := IyuuApiSites(client, domain, token)
	if err != nil {
		log.Errorf("failed to get iyuu sites: %v", err)
	} else {
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("1 = 1").Delete(&Site{}).Error; err != nil {
				return err
			}
			iyuuSiteRecords := util.Map(iyuuSites, func(iyuuSite *IyuuApiSite) Site {
				return Site{
					Sid:          iyuuSite.Id,
					Name:         iyuuSite.Site,
					Nickname:     iyuuSite.Nickname,
					Url:          iyuuSite.GetUrl(),
					DownloadPage: iyuuSite.Download_page,
				}
			})
			if len(iyuuSiteRecords) == 0 {
				return nil
			}
			return tx.Create(&iyuuSiteRecords).Error
		}); err != nil {
			log.Errorf("failed to save iyuu sites: %v", err)
		}
	}

	// report existing sites
	sid_sha1, err := IyuuApiReportExisting(client, domain, token, iyuuSites)
	if err != nil {
		log.Errorf("failed to report existing sites: %v", err)
	}

	for len(allInfoHashes) > 0 {
		number := min(len(allInfoHashes), MAX_INTOHASH_NUMBER)
		infoHashes := allInfoHashes[:number]
		allInfoHashes = allInfoHashes[number:]

		// update xseed torrents data
		data, err := IyuuApiHash(client, domain, token, infoHashes, sid_sha1)
		if err != nil {
			log.Errorf("iyuu apiHash error: %v", err)
		} else {
			log.Debugf("iyuu data len(data)=%d\n", len(data))
			if err := db.Transaction(func(tx *gorm.DB) error {
				for targetInfoHash, iyuuRecords := range data {
					if err := tx.Where("target_info_hash = ?", targetInfoHash).Delete(&Torrent{}).Error; err != nil {
						return err
					}
					if len(iyuuRecords) == 0 {
						continue
					}
					infoHashes := util.Map(iyuuRecords, func(record IyuuTorrentInfoHash) string {
						return record.Info_hash
					})
					if err := tx.Where("info_hash in ?", infoHashes).Delete(&Torrent{}).Error; err != nil {
						return err
					}
					iyuuTorrents := util.Map(iyuuRecords, func(iyuuRecord IyuuTorrentInfoHash) Torrent {
						torrentId := util.ParseInt(fmt.Sprint(iyuuRecord.Torrent_id))
						return Torrent{
							InfoHash:       iyuuRecord.Info_hash,
							Sid:            iyuuRecord.Sid,
							Tid:            torrentId,
							TargetInfoHash: targetInfoHash,
						}
					})
					if err := tx.Create(&iyuuTorrents).Error; err != nil {
						return err
					}
				}

				return tx.Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "key"}},
					DoUpdates: clause.AssignmentColumns([]string{"value"}),
				}).Create(&Meta{
					Key:   "lastUpdateTime",
					Value: fmt.Sprint(util.Now()),
				}).Error
			}); err != nil {
				log.Errorf("failed to save iyuu torrents: %v", err)
			}
		}
	}

}
