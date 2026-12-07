package iyuu

import (
	"fmt"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/sagan/ptool/internal/util"
)

// gorm "torrents" table
type Torrent struct {
	InfoHash       string `gorm:"primaryKey"`
	Sid            int64  // iyuu site id
	Tid            int64  // torrent id of site
	TargetInfoHash string `gorm:"index"` // original (target) torrent info hash
	// Site           Site   `gorm:"foreignKey:Sid;references:sid"` // do not use gorm associations feature
}

// gorm "sites" table
type Site struct {
	Sid          int64  `gorm:"primaryKey"`
	Name         string `gorm:"index"`
	Nickname     string
	Url          string // site homepage url. e.g. https://hdvideo.one/
	DownloadPage string // (relative) torrent download url. e.g. "download.php?id={}&passkey={passkey}"
}

// gorm "meta" (not metas!) table
type Meta struct {
	Key   string `gorm:"primaryKey"` // keys: lastUpdateTime
	Value string
}

func OpenDB(path string) (*gorm.DB, error) {
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("error create iyuu sqldb: %w", err)
	}
	if err := db.AutoMigrate(&Site{}, &Torrent{}, &Meta{}); err != nil {
		if conn, connErr := db.DB(); connErr == nil {
			conn.Close()
		}
		return nil, fmt.Errorf("iyuu sql schema init error: %w", err)
	}
	return db, nil
}

func (iyuuSite *Site) MatchFilter(filter string) bool {
	return filter == "" ||
		util.ContainsI(iyuuSite.Name, filter) ||
		util.ContainsI(iyuuSite.Nickname, filter) ||
		util.ContainsI(iyuuSite.Url, filter) ||
		fmt.Sprint(iyuuSite.Sid) == filter
}
