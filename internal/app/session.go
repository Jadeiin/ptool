package app

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/gofrs/flock"

	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/client/qbittorrent"
	"github.com/sagan/ptool/internal/client/transmission"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/httpx"
	"github.com/sagan/ptool/internal/site"
	"github.com/sagan/ptool/internal/site/discuz"
	"github.com/sagan/ptool/internal/site/gazelle"
	"github.com/sagan/ptool/internal/site/gazellepw"
	"github.com/sagan/ptool/internal/site/mtorrent"
	"github.com/sagan/ptool/internal/site/nexusphp"
	"github.com/sagan/ptool/internal/site/source"
	"github.com/sagan/ptool/internal/site/tnode"
	"github.com/sagan/ptool/internal/site/torrenttrader"
	"github.com/sagan/ptool/internal/site/transport"
	"github.com/sagan/ptool/internal/site/unit3d"
)

// Session holds resources shared by commands in one invocation or shell.
type Session struct {
	Config   *config.Store
	Clients  *client.Manager
	Sites    *site.Manager
	Torrents *source.Reader
	InShell  bool
	Network  transport.Options

	lock       *flock.Flock
	httpMu     sync.Mutex
	httpClient *http.Client
	httpProxy  string
}

func NewSession(configPath string) *Session {
	store := config.NewStore(configPath)
	session := &Session{
		Config: store,
		Clients: client.NewManager(store, map[string]client.Factory{
			"qbittorrent":  qbittorrent.NewClient,
			"transmission": transmission.NewClient,
		}),
		Sites: site.NewManager(store, transport.NewPool(), map[string]site.Factory{
			"discuz":        discuz.NewSite,
			"gazelle":       gazelle.NewSite,
			"gazellepw":     gazellepw.NewSite,
			"mtorrent":      mtorrent.NewSite,
			"nexusphp":      nexusphp.NewSite,
			"tnode":         tnode.NewSite,
			"torrenttrader": torrenttrader.NewSite,
			"unit3d":        unit3d.NewSite,
		}),
	}
	session.Torrents = source.NewReader(store, session.Sites)
	return session
}

func (s *Session) SetNetwork(opts transport.Options) {
	s.Network = opts
	s.Sites.SetOptions(opts)
}

func (s *Session) HTTPClient() (httpx.Client, error) {
	s.httpMu.Lock()
	defer s.httpMu.Unlock()
	proxy := s.Network.Proxy
	if proxy == "" || proxy == constants.ENV_PROXY {
		return httpx.Client{Diagnostics: s.Network.Diagnostics, HTTP: http.DefaultClient}, nil
	}
	if s.httpClient != nil && s.httpProxy == proxy {
		return httpx.Client{Diagnostics: s.Network.Diagnostics, HTTP: s.httpClient}, nil
	}
	client, err := httpx.NewHTTPClient(proxy, 0)
	if err != nil {
		return httpx.Client{}, err
	}
	if s.httpClient != nil {
		s.httpClient.CloseIdleConnections()
	}
	s.httpClient = client
	s.httpProxy = proxy
	return httpx.Client{Diagnostics: s.Network.Diagnostics, HTTP: client}, nil
}

func (s *Session) Lock(path string, global, try bool) error {
	if global {
		if path != "" {
			return fmt.Errorf("--lock and --global-lock flags are NOT compatible")
		}
		if err := os.MkdirAll(s.Config.Dir(), constants.PERM_DIR); err != nil {
			return err
		}
		path = filepath.Join(s.Config.Dir(), config.GLOBAL_LOCK_FILE)
	}
	if path == "" {
		return nil
	}
	lock := flock.New(path)
	if try {
		ok, err := lock.TryLock()
		if err != nil {
			return fmt.Errorf("unable to lock file %s: %w", path, err)
		}
		if !ok {
			return fmt.Errorf("unable to lock file %s: acquired by other process", path)
		}
	} else if err := lock.Lock(); err != nil {
		return fmt.Errorf("unable to lock file %s: %w", path, err)
	}
	s.lock = lock
	return nil
}

func (s *Session) SiteChanges(updates []*config.SiteConfigStruct) error {
	names, err := s.Config.UpdateSites(updates)
	if err != nil {
		return err
	}
	s.Sites.Invalidate(names...)
	return nil
}

func (s *Session) Close() error {
	s.Clients.Close()
	s.Sites.Close()
	s.httpMu.Lock()
	if s.httpClient != nil {
		s.httpClient.CloseIdleConnections()
		s.httpClient = nil
		s.httpProxy = ""
	}
	s.httpMu.Unlock()
	if s.lock != nil {
		lock := s.lock
		s.lock = nil
		return lock.Close()
	}
	return nil
}
