package nexusphp

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	http "github.com/Noooste/fhttp"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/site/transport"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func newTestSite(t *testing.T, settings *config.SiteConfigStruct) *Site {
	t.Helper()
	pool := transport.NewPool()
	t.Cleanup(pool.Close)
	settings.Url = "http://example.invalid/"
	instance, err := NewSite("test", settings, &config.ConfigStruct{SiteImpersonate: "none"}, pool, transport.Options{Proxy: "none"})
	if err != nil {
		t.Fatal(err)
	}
	site := instance.(*Site)
	site.HttpClient.Transport = &http.Transport{}
	return site
}

func TestLatestTorrentsRefreshesAndScopesExtraListings(t *testing.T) {
	site := newTestSite(t, &config.SiteConfigStruct{
		TorrentsUrl:       "torrents.php",
		TorrentsExtraUrls: []string{"special.php", "games.php"},
	})
	var requests []string
	pages := map[string]int{"/torrents.php": 1, "/special.php": 2, "/games.php": 3}
	site.HttpClient.Transport.RegisterProtocol("http", testTransport(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.Path)
		id, ok := pages[req.URL.Path]
		if !ok {
			return nil, fmt.Errorf("unexpected listing %s", req.URL.Path)
		}
		body := fmt.Sprintf(`<table class="torrents"><tbody><tr><td>Name</td></tr><tr><td>`+
			`<a href="details.php?id=%d">Torrent %d</a><a href="download.php?id=%d">Download</a>`+
			`</td></tr></tbody></table>`, id, id, id)
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)),
			Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	}))

	check := func(full bool, wantIDs, wantRequests []string) {
		t.Helper()
		requests = nil
		torrents, err := site.GetLatestTorrents(full)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, torrent := range torrents {
			ids = append(ids, torrent.ID())
		}
		if !slices.Equal(ids, wantIDs) || !slices.Equal(requests, wantRequests) {
			t.Fatalf("full=%t got IDs %v and requests %v, want %v and %v", full, ids, requests, wantIDs, wantRequests)
		}
	}
	all := []string{"1", "2", "3"}
	allPages := []string{"/torrents.php", "/special.php", "/games.php"}
	check(true, all, allPages)
	check(false, []string{"1"}, nil)
	check(true, all, nil)
	site.PurgeCache()
	check(true, all, allPages)
}

func TestPurgeCacheRefreshesDownloadKey(t *testing.T) {
	site := newTestSite(t, &config.SiteConfigStruct{
		UseDigitHash:             true,
		NexusphpNoLetDown:        true,
		TorrentDownloadUrl:       "dl/{id}",
		TorrentDownloadUrlPrefix: "dl/",
	})
	var key string
	lookups := 0
	site.HttpClient.Transport.RegisterProtocol("http", testTransport(func(req *http.Request) (*http.Response, error) {
		status, body := http.StatusForbidden, "key required"
		if req.URL.Path == "/t/42/" {
			lookups++
			if key == "" {
				status, body = http.StatusServiceUnavailable, "try again later"
			} else {
				status, body = http.StatusOK, fmt.Sprintf(`<a href="/dl/42/%s">Download</a>`, key)
			}
		} else if req.URL.Path == "/dl/42/"+key {
			status, body = http.StatusOK, "torrent data"
		}
		return &http.Response{StatusCode: status, ContentLength: int64(len(body)),
			Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	}))
	if _, _, err := site.DownloadTorrentById(t.Context(), "42"); err == nil || site.dlExtraParamsErr == nil {
		t.Fatal("expected a failed detail lookup to prevent the download")
	}
	for _, digit := range []string{"a", "b"} {
		key = strings.Repeat(digit, 32)
		site.PurgeCache()
		if content, _, err := site.DownloadTorrentById(t.Context(), "42"); err != nil || string(content) != "torrent data" {
			t.Fatalf("download after purge returned %q (%v)", content, err)
		}
	}
	if lookups != 3 {
		t.Fatalf("expected a detail lookup before each download, got %d", lookups)
	}
}

func TestDownloadUsesConfiguredPasskeyAfterPurge(t *testing.T) {
	site := newTestSite(t, &config.SiteConfigStruct{UsePasskey: true, Passkey: "configured-key"})
	site.passkey = "discovered-key"
	site.HttpClient.Transport.RegisterProtocol("http", testTransport(func(req *http.Request) (*http.Response, error) {
		if key := req.URL.Query().Get("passkey"); key != "configured-key" {
			return nil, fmt.Errorf("download sent passkey %q", key)
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: 1,
			Body: io.NopCloser(strings.NewReader("x")), Request: req}, nil
	}))
	site.PurgeCache()
	if site.passkey != "" {
		t.Fatal("purge did not clear the discovered passkey")
	}
	if _, _, err := site.DownloadTorrentById(t.Context(), "42"); err != nil {
		t.Fatal(err)
	}
}
