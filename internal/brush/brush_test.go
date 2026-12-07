package brush

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/site"
)

type fakeBrushClient struct {
	client.Client
	config        config.ClientConfigStruct
	expired       *client.Torrent
	reads         int
	events        []string
	deleteFiles   []bool
	modifications int
}

func newBrushClient() *fakeBrushClient {
	return &fakeBrushClient{
		config: config.ClientConfigStruct{
			Type:                              "qbittorrent",
			BrushMaxTorrents:                  100,
			BrushMaxDownloadingTorrents:       10,
			BrushMinDiskSpaceValue:            1,
			BrushSlowUploadSpeedTierValue:     100,
			BrushDefaultUploadSpeedLimitValue: 1024 * 1024 * 100,
		},
		expired: &client.Torrent{
			InfoHash: "expired", Name: "expired", Category: config.BRUSH_CAT, State: "downloading",
			Atime: time.Now().Add(-2 * time.Hour).Unix(), ContentPath: "/data/shared", Size: 2048,
		},
	}
}

func (f *fakeBrushClient) GetName() string { return "local" }

func (f *fakeBrushClient) GetClientConfig() *config.ClientConfigStruct { return &f.config }

func (f *fakeBrushClient) GetStatus(context.Context) (*client.Status, error) {
	f.events = append(f.events, "status")
	return &client.Status{FreeSpaceOnDisk: 1 << 40}, nil
}

func (f *fakeBrushClient) GetTorrents(string, string, bool) ([]*client.Torrent, error) {
	f.events = append(f.events, "snapshot")
	f.reads++
	if f.reads <= 2 {
		return []*client.Torrent{f.expired}, nil
	}
	return nil, nil
}

func (f *fakeBrushClient) GetTorrent(string) (*client.Torrent, error) { return f.expired, nil }

func (f *fakeBrushClient) GetTorrentsByContentPath(string) ([]*client.Torrent, error) {
	return []*client.Torrent{f.expired, {InfoHash: "cross-seed", ContentPath: f.expired.ContentPath}}, nil
}

func (f *fakeBrushClient) DeleteTorrents(_ []string, deleteFiles bool) error {
	f.events = append(f.events, "delete")
	f.deleteFiles = append(f.deleteFiles, deleteFiles)
	return errors.New("temporary client write failure")
}

func (f *fakeBrushClient) ModifyTorrent(string, *client.TorrentOption, map[string]int64) error {
	f.modifications++
	return nil
}

func (f *fakeBrushClient) PurgeCache() { f.events = append(f.events, "purge") }

type fakeBrushSite struct {
	site.Site
	name      string
	items     []*site.Torrent
	downloads int
}

func (f *fakeBrushSite) GetName() string { return f.name }

func (f *fakeBrushSite) GetSiteConfig() *config.SiteConfigStruct {
	return &config.SiteConfigStruct{
		BrushTorrentMaxSizeLimitValue: 1 << 40,
		TorrentUploadSpeedLimitValue:  1 << 20,
	}
}

func (f *fakeBrushSite) GetLatestTorrents(bool) ([]*site.Torrent, error) { return f.items, nil }

func (f *fakeBrushSite) DownloadTorrent(context.Context, string) ([]byte, string, string, error) {
	f.downloads++
	return nil, "", "", errors.New("unexpected download")
}

func TestDryRunReusesSnapshotAndSkipsWrites(t *testing.T) {
	c := newBrushClient()
	var sites []*fakeBrushSite
	for _, name := range []string{"one", "two"} {
		sites = append(sites, &fakeBrushSite{name: name, items: []*site.Torrent{{
			Name: "free torrent", DownloadUrl: "test", Time: time.Now().Unix(), Size: 2048,
			Seeders: 1, Leechers: 10, UploadMultiplier: 1,
		}}})
	}
	statsPath := filepath.Join(t.TempDir(), "ptool_stats.txt")
	err := Run(c, []string{"one", "two"}, Options{DryRun: true, Ordered: true, MaxSites: -1, StatsFile: statsPath},
		func(name string) (site.Site, error) {
			for _, s := range sites {
				if s.name == name {
					return s, nil
				}
			}
			return nil, errors.New("unknown site")
		}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.events, []string{"status", "snapshot", "status"}) || c.modifications != 0 {
		t.Fatalf("unexpected client operations: %v", c.events)
	}
	for _, site := range sites {
		if site.downloads != 0 {
			t.Fatalf("dry-run downloaded from %s", site.name)
		}
	}
	if _, err := os.Stat(statsPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run wrote statistics: %v", err)
	}
}

func TestDeletionRefreshAndFailedWriteInvalidateSnapshot(t *testing.T) {
	c := newBrushClient()
	statsPath := filepath.Join(t.TempDir(), "ptool_stats.txt")
	err := Run(c, []string{"one", "two"}, Options{Ordered: true, MaxSites: -1, StatsFile: statsPath},
		func(name string) (site.Site, error) { return &fakeBrushSite{name: name}, nil }, io.Discard)
	if err == nil {
		t.Fatal("expected no successful site")
	}
	want := []string{"status", "snapshot", "purge", "status", "snapshot", "delete", "purge", "status", "snapshot"}
	if !slices.Equal(c.events, want) {
		t.Fatalf("operations: %v, want %v", c.events, want)
	}
	if !slices.Equal(c.deleteFiles, []bool{false}) {
		t.Fatalf("deletion did not protect shared files: %v", c.deleteFiles)
	}
	if _, err := os.Stat(statsPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("recorded unsuccessful deletion: %v", err)
	}
}
