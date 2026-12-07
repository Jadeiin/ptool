package app

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/site"
	"github.com/sagan/ptool/internal/site/transport"
)

type testSite struct {
	site.Site
	cfg    *config.SiteConfigStruct
	purged int
}

func (s *testSite) GetSiteConfig() *config.SiteConfigStruct { return s.cfg }
func (s *testSite) PurgeCache()                             { s.purged++ }

func TestSiteChangesKeepCacheUntilWriteSucceeds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chosen.toml")
	cfg := `[[sites]]
name = "test"
type = "fake"
cookie = "old"
[[sites]]
name = "other"
type = "fake"
`
	if err := os.WriteFile(path, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewSession(path)
	t.Cleanup(func() { s.Close() })
	attempts := 0
	s.Sites = site.NewManager(s.Config, transport.NewPool(), map[string]site.Factory{
		"fake": func(_ string, cfg *config.SiteConfigStruct, _ *config.ConfigStruct, _ *transport.Pool, _ transport.Options) (site.Site, error) {
			attempts++
			if attempts == 1 {
				return nil, errors.New("temporary failure")
			}
			return &testSite{cfg: cfg}, nil
		},
	})
	if _, err := s.Sites.CreateSite("test"); err == nil {
		t.Fatal("expected factory to fail once")
	}
	cached, err := s.Sites.CreateSite("test")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.Sites.CreateSite("test"); err != nil || again != cached {
		t.Fatalf("site not reused: %v", err)
	}
	other, err := s.Sites.CreateSite("other")
	if err != nil {
		t.Fatal(err)
	}
	s.Sites.Purge("test")
	if cached.(*testSite).purged != 1 || other.(*testSite).purged != 0 {
		t.Fatal("unexpected cache purged")
	}

	update := *s.Config.GetSiteConfig("test")
	update.Cookie = "new"
	lock, err := s.Config.LockConfigDirFile(config.GLOBAL_INTERNAL_LOCK_FILE)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := s.SiteChanges([]*config.SiteConfigStruct{&update}); err == nil {
		t.Fatal("expected a locked config write to fail")
	}
	if current, err := s.Sites.CreateSite("test"); err != nil || current != cached || current.GetSiteConfig().Cookie != "old" {
		t.Fatalf("failed write changed running site: %v", err)
	}
	if err := lock.Unlock(); err != nil {
		t.Fatal(err)
	}
	if err := s.SiteChanges([]*config.SiteConfigStruct{&update}); err != nil {
		t.Fatal(err)
	}
	current, err := s.Sites.CreateSite("test")
	if err != nil || current == cached || current.GetSiteConfig().Cookie != "new" {
		t.Fatalf("site did not refresh after config write: %v", err)
	}
	if unchanged, err := s.Sites.CreateSite("other"); err != nil || unchanged != other {
		t.Fatalf("unrelated site cache changed: %v", err)
	}
	if cached.GetSiteConfig().Cookie != "old" {
		t.Fatal("the old snapshot was modified in place")
	}
	reopened := config.NewStore(path)
	if err := reopened.Load(); err != nil {
		t.Fatal(err)
	}
	if reopened.GetSiteConfig("test").Cookie != "new" {
		t.Fatal("updated CookieCloud configuration was not persisted")
	}
}

func TestSiteChangesKeepLoadedClientSettings(t *testing.T) {
	const oldURL = "http://127.0.0.1:18001"
	const newURL = "http://127.0.0.1:18002"
	path := filepath.Join(t.TempDir(), "chosen.toml")
	settings := `[[clients]]
name = "local"
type = "qbittorrent"
url = "` + oldURL + `"
[[sites]]
name = "test"
type = "nexusphp"
cookie = "old"
`
	if err := os.WriteFile(path, []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewSession(path)
	t.Cleanup(func() { s.Close() })
	cached, err := s.Clients.CreateClient("local")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(settings, oldURL, newURL, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	update := *s.Config.GetSiteConfig("test")
	update.Cookie = "new"
	if err := s.SiteChanges([]*config.SiteConfigStruct{&update}); err != nil {
		t.Fatal(err)
	}
	current, err := s.Clients.CreateClient("local")
	if err != nil {
		t.Fatal(err)
	}
	if current != cached || current.GetClientConfig().Url != oldURL || s.Config.GetClientConfig("local").Url != oldURL {
		t.Fatal("site update changed live client settings or replaced the cached client")
	}
	if got := s.Config.Get().Clients[0].Url; got != oldURL {
		t.Fatalf("session client list URL = %q, want %q", got, oldURL)
	}
	if got := s.Config.GetSiteConfig("test").Cookie; got != "new" {
		t.Fatalf("session cookie = %q, want new", got)
	}
	reopened := config.NewStore(path)
	if err := reopened.Load(); err != nil {
		t.Fatal(err)
	}
	if reopened.GetClientConfig("local").Url != newURL || reopened.GetSiteConfig("test").Cookie != "new" {
		t.Fatal("config write lost the external client edit or new cookie")
	}
}

func TestBuiltInSiteAlias(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sites.toml")
	if err := os.WriteFile(path, []byte("[[sites]]\nname='alias-test'\ntype='pt0ffcc'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewSession(path)
	defer s.Close()
	if name, err := s.Sites.GuessSiteByDomain("pt.0ff.cc", ""); err != nil || name != "alias-test" {
		t.Fatalf("site guess = %q, err=%v", name, err)
	}
	instance, err := s.Sites.CreateSite("alias-test")
	if err != nil || instance.GetSiteConfig().Type != "nexusphp" {
		t.Fatalf("site alias did not select its platform: %v", err)
	}
	info := s.Sites.GetConfigSiteType("alias-test")
	if info == nil || info.Name != "0ff" {
		t.Fatalf("canonical site type = %v", info)
	}
}

func TestSessionHTTPClientProxy(t *testing.T) {
	s := NewSession(filepath.Join(t.TempDir(), "ptool.toml"))
	t.Cleanup(func() { s.Close() })

	defaultClient, err := s.HTTPClient()
	if err != nil || defaultClient.HTTP != http.DefaultClient {
		t.Fatalf("default HTTPClient = %+v, err=%v", defaultClient, err)
	}

	s.SetNetwork(transport.Options{Proxy: "http://127.0.0.1:7890"})
	proxied, err := s.HTTPClient()
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, "https://api.iyuu.cn/", nil)
	gotProxy, err := proxied.HTTP.Transport.(*http.Transport).Proxy(req)
	if err != nil || gotProxy == nil || gotProxy.String() != "http://127.0.0.1:7890" {
		t.Fatalf("proxied HTTPClient proxy = %v, err=%v", gotProxy, err)
	}
	reused, err := s.HTTPClient()
	if err != nil || reused.HTTP != proxied.HTTP {
		t.Fatalf("expected same proxy client to be reused")
	}

	s.SetNetwork(transport.Options{Proxy: constants.NONE})
	disabled, err := s.HTTPClient()
	if err != nil {
		t.Fatal(err)
	}
	if disabled.HTTP.Transport.(*http.Transport).Proxy != nil {
		t.Fatalf("proxy=none must disable Proxy func")
	}
}
