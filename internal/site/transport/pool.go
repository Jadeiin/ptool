package transport

import (
	"fmt"
	"sync"
	"time"

	"github.com/Noooste/azuretls-client"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/httpx"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/util/impersonateutil"
)

type Options struct {
	Diagnostics httpx.Diagnostics
	Proxy       string
	Timeout     int64
	Insecure    bool
}

func (o Options) EffectiveProxy(fallbacks ...string) string {
	if o.Proxy != "" {
		return o.Proxy
	}
	for _, proxy := range fallbacks {
		if proxy != "" {
			return proxy
		}
	}
	return ""
}

type Pool struct {
	mu       sync.Mutex
	sessions map[siteSessionKey]*azuretls.Session
	closed   bool
}

func NewPool() *Pool {
	return &Pool{sessions: make(map[siteSessionKey]*azuretls.Session)}
}

func (p *Pool) Close() {
	p.mu.Lock()
	sessions := p.sessions
	p.sessions = nil
	p.closed = true
	p.mu.Unlock()
	for _, session := range sessions {
		session.Close()
	}
}

func (p *Pool) Invalidate(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, session := range p.sessions {
		if key.name == name {
			delete(p.sessions, key)
			session.Close()
		}
	}
}

func (p *Pool) Session(name string, siteConfig *config.SiteConfigStruct, globalConfig *config.ConfigStruct, opts Options) (
	*httpx.AzureSession, [][]string, error) {
	var impersonate string
	var impersonateProfile *impersonateutil.Profile
	var httpHeaders [][]string
	if siteConfig.Impersonate != "" {
		impersonate = siteConfig.Impersonate
	} else if globalConfig.SiteImpersonate != "" {
		impersonate = globalConfig.SiteImpersonate
	}
	if impersonate != constants.NONE {
		if ip := impersonateutil.GetProfile(impersonate); ip == nil {
			return nil, nil, fmt.Errorf("impersonate '%s' not supported", impersonate)
		} else {
			impersonateProfile = ip
		}
	}
	ja3 := ""
	if siteConfig.Ja3 != "" {
		ja3 = siteConfig.Ja3
	} else if globalConfig.SiteJa3 != "" {
		ja3 = globalConfig.SiteJa3
	} else if impersonateProfile != nil {
		ja3 = impersonateProfile.Ja3
	}
	h2fingerprint := ""
	if siteConfig.H2Fingerprint != "" {
		h2fingerprint = siteConfig.H2Fingerprint
	} else if globalConfig.SiteH2Fingerprint != "" {
		h2fingerprint = globalConfig.SiteH2Fingerprint
	} else if impersonateProfile != nil {
		h2fingerprint = impersonateProfile.H2fingerprint
	}
	if impersonateProfile != nil && impersonateProfile.Headers != nil {
		httpHeaders = append(httpHeaders, impersonateProfile.Headers...)
	}
	if globalConfig.SiteHttpHeaders != nil {
		httpHeaders = append(httpHeaders, globalConfig.SiteHttpHeaders...)
	}
	if siteConfig.HttpHeaders != nil {
		httpHeaders = append(httpHeaders, siteConfig.HttpHeaders...)
	}
	proxy := opts.EffectiveProxy(siteConfig.Proxy, globalConfig.SiteProxy)
	if proxy == "" || proxy == constants.ENV_PROXY {
		proxy = util.ParseProxyFromEnv(siteConfig.Url)
	}
	insecure := opts.Insecure || !siteConfig.Secure && (siteConfig.Insecure || globalConfig.SiteInsecure)
	timeout := util.FirstNonZeroIntegerArg(opts.Timeout, siteConfig.Timeout, globalConfig.SiteTimeout)
	if timeout == 0 {
		timeout = config.DEFAULT_SITE_TIMEOUT
	} else if timeout < 0 {
		timeout = constants.INFINITE_TIMEOUT
	}
	if ja3 == constants.NONE {
		ja3 = ""
	}
	if h2fingerprint == constants.NONE {
		h2fingerprint = ""
	}
	if proxy == constants.NONE {
		proxy = ""
	}
	navigator := azuretls.Chrome
	if impersonateProfile != nil {
		navigator = impersonateProfile.Navigator
	}
	maxRedirects := config.DEFAULT_SITE_MAX_REDIRECTS
	if siteConfig.MaxRedirects != 0 {
		maxRedirects = siteConfig.MaxRedirects
	}
	key := siteSessionKey{
		name: name, url: siteConfig.Url,
		navigator: navigator, ja3: ja3, http2: h2fingerprint,
		proxy: proxy, insecure: insecure, timeout: timeout, maxRedirects: maxRedirects,
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, nil, fmt.Errorf("site transport is closed")
	}
	if session := p.sessions[key]; session != nil {
		return &httpx.AzureSession{Session: session, Diagnostics: opts.Diagnostics}, httpHeaders, nil
	}
	session := azuretls.NewSession()
	session.PinManager = azuretls.NewPinManager()
	session.PreHooksWithContext = []func(*azuretls.Context) error{prepareSiteRequest}
	session.CheckRedirect = followSiteRedirect
	session.InsecureSkipVerify = insecure
	session.MaxRedirects = uint(maxRedirects)
	session.SetTimeout(time.Duration(timeout) * time.Second)
	if ja3 != "" {
		if err := impersonateutil.ApplyJA3(session, ja3, navigator); err != nil {
			session.Close()
			return nil, nil, fmt.Errorf("failed to set ja3: %w", err)
		}
	}
	if h2fingerprint != "" {
		if err := session.ApplyHTTP2(h2fingerprint); err != nil {
			session.Close()
			return nil, nil, fmt.Errorf("failed to set h2 finterprint: %w", err)
		}
	}
	if proxy != "" {
		if err := setSiteProxy(session, proxy); err != nil {
			session.Close()
			return nil, nil, fmt.Errorf("failed to set proxy: %w", err)
		}
	}
	p.sessions[key] = session
	return &httpx.AzureSession{Session: session, Diagnostics: opts.Diagnostics}, httpHeaders, nil
}
