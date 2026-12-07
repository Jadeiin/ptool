package iyuu

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestOpensLegacyDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "iyuu.db")
	old, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, ddl := range []string{
		"CREATE TABLE meta (key text PRIMARY KEY, value text)",
		"CREATE TABLE sites (sid integer PRIMARY KEY, name text, nickname text, url text, download_page text)",
		"CREATE TABLE torrents (info_hash text PRIMARY KEY, sid integer, tid integer, target_info_hash text)",
		"INSERT INTO meta (key, value) VALUES ('lastUpdateTime', '1720000000')",
		"INSERT INTO sites (sid, name) VALUES (7, 'fixture-site')",
		"INSERT INTO torrents (info_hash, sid, tid, target_info_hash) VALUES ('target-copy', 7, 12, 'original')",
	} {
		if err := old.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	conn, err := old.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := OpenDB(path)
	if err != nil {
		t.Fatal(err)
	}
	conn, err = db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var metadata Meta
	if err := db.First(&metadata, "key = ?", "lastUpdateTime").Error; err != nil || metadata.Value != "1720000000" {
		t.Fatalf("legacy meta: %+v, err=%v", metadata, err)
	}
	var torrent Torrent
	if err := db.First(&torrent, "target_info_hash = ?", "original").Error; err != nil || torrent.InfoHash != "target-copy" {
		t.Fatalf("legacy torrent: %+v, err=%v", torrent, err)
	}
	var site Site
	if err := db.First(&site, torrent.Sid).Error; err != nil || site.Name != "fixture-site" {
		t.Fatalf("legacy site: %+v, err=%v", site, err)
	}
}
