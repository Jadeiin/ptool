package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/site"
	"github.com/sagan/ptool/internal/site/transport"
)

type batchTestSite struct {
	site.Site
	settings   *config.SiteConfigStruct
	onFetch    func(context.Context)
	onDownload func(context.Context)
	downloads  []string
}

func (s *batchTestSite) GetName() string                         { return s.settings.GetName() }
func (s *batchTestSite) GetSiteConfig() *config.SiteConfigStruct { return s.settings }

func (s *batchTestSite) GetAllTorrents(ctx context.Context, _ string, _ bool, _ string, _ string) ([]*site.Torrent, string, error) {
	if s.onFetch != nil {
		s.onFetch(ctx)
	}
	return []*site.Torrent{{Id: "1", Name: "first", Size: 1}, {Id: "2", Name: "second", Size: 1}}, "", nil
}

func (s *batchTestSite) DownloadTorrent(ctx context.Context, id string) ([]byte, string, string, error) {
	s.downloads = append(s.downloads, id)
	if s.onDownload != nil {
		s.onDownload(ctx)
	}
	const contents = "d4:infod6:lengthi1e4:name1:a12:piece lengthi16384e6:pieces20:01234567890123456789ee"
	return []byte(contents), id + ".torrent", id, nil
}

type batchTestClient struct {
	client.Client
	onStatus func(context.Context) error
	onAdd    func(context.Context) error
	adds     int
}

func (c *batchTestClient) GetName() string { return "test-client" }
func (c *batchTestClient) Close()          {}

func (c *batchTestClient) GetStatus(ctx context.Context) (*client.Status, error) {
	if c.onStatus != nil {
		return nil, c.onStatus(ctx)
	}
	return &client.Status{}, nil
}

func (c *batchTestClient) AddTorrent(ctx context.Context, _ []byte, _ *client.TorrentOption, _ map[string]int64) error {
	c.adds++
	return c.onAdd(ctx)
}

func TestBatchDownloadCancellation(t *testing.T) {
	for _, stage := range []string{"page fetch", "torrent download", "slow wait", "client status", "client add"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			settings := "[[sites]]\nname='test'\ntype='fake'\n[[clients]]\nname='test-client'\ntype='fake'\n"
			if err := os.WriteFile(path, []byte(settings), 0600); err != nil {
				t.Fatal(err)
			}
			store := config.NewStore(path)
			fake := &batchTestSite{}
			manager := site.NewManager(store, transport.NewPool(), map[string]site.Factory{
				"fake": func(_ string, settings *config.SiteConfigStruct, _ *config.ConfigStruct, _ *transport.Pool, _ transport.Options) (site.Site, error) {
					fake.settings = settings
					return fake, nil
				},
			})
			t.Cleanup(manager.Close)
			fakeClient := &batchTestClient{}
			clients := client.NewManager(store, map[string]client.Factory{
				"fake": func(string, *config.ClientConfigStruct, *config.ConfigStruct) (client.Client, error) {
					return fakeClient, nil
				},
			})
			t.Cleanup(clients.Close)

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				waitForCancellation := func(requestContext context.Context) error {
					if requestContext != ctx {
						t.Fatal("request did not receive the batch context")
					}
					<-requestContext.Done()
					return requestContext.Err()
				}
				jsonPath := filepath.Join(dir, "summary.json")
				opts := BatchOptions{DoDownload: true, DownloadDir: dir, MaxTorrents: -1, SaveJsonFilename: jsonPath}
				var wantDownloads []string
				wantAdds := 0
				switch stage {
				case "page fetch":
					fake.onFetch = func(ctx context.Context) { waitForCancellation(ctx) }
				case "torrent download":
					fake.onDownload = func(ctx context.Context) { waitForCancellation(ctx) }
					wantDownloads = []string{"1"}
				case "slow wait":
					opts.SlowMode = true
					wantDownloads = []string{"1"}
				case "client status":
					opts.DoDownload, opts.DownloadDir, opts.AddClient = false, ".", "test-client"
					fakeClient.onStatus = waitForCancellation
				case "client add":
					opts.DoDownload, opts.DownloadDir, opts.AddClient = false, ".", "test-client"
					fakeClient.onAdd = waitForCancellation
					wantAdds = 1
					wantDownloads = []string{"1"}
				}
				var report bytes.Buffer
				started := time.Now()
				err := BatchDownload(ctx, "test", opts, BatchEnvironment{
					Sites: manager, Clients: clients, Output: io.Discard, Errors: &report,
				})
				if err != nil {
					t.Fatal(err)
				}
				if elapsed := time.Since(started); elapsed != time.Second {
					t.Errorf("batch took %v, want cancellation at 1s", elapsed)
				}
				if !slices.Equal(fake.downloads, wantDownloads) {
					t.Errorf("downloads = %v, want %v", fake.downloads, wantDownloads)
				}
				if fakeClient.adds != wantAdds {
					t.Errorf("client adds = %d, want %d", fakeClient.adds, wantAdds)
				}
				files, err := filepath.Glob(filepath.Join(dir, "*.torrent"))
				if err != nil {
					t.Fatal(err)
				}
				var wantFiles []string
				if stage == "slow wait" {
					wantFiles = []string{filepath.Join(dir, "1.torrent")}
				}
				if !slices.Equal(files, wantFiles) {
					t.Errorf("saved files = %v, want %v. Report: %s", files, wantFiles, &report)
				}
				if stage == "client status" {
					return
				}
				summary, err := os.ReadFile(jsonPath)
				if err != nil || !json.Valid(summary) || !bytes.Contains(report.Bytes(), []byte("Done.")) {
					t.Errorf("canceled batch did not finish reporting: JSON %q, error %v, report %q", summary, err, &report)
				}
			})
		})
	}
}
