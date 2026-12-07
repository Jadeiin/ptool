package site

import (
	"fmt"
	"maps"
	"sync"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/httpx"
	"github.com/sagan/ptool/internal/site/catalog"
	"github.com/sagan/ptool/internal/site/transport"
	"github.com/sagan/ptool/internal/util"
)

type Factory func(string, *config.SiteConfigStruct, *config.ConfigStruct, *transport.Pool, transport.Options) (Site, error)

type SiteType struct {
	Name    string
	Aliases []string
}

type cacheKey struct {
	name    string
	options transport.Options
}

type Manager struct {
	config    *config.Store
	pool      *transport.Pool
	factories map[string]Factory
	mu        sync.Mutex
	options   transport.Options
	instances map[cacheKey]Site
	closed    bool
}

func NewManager(store *config.Store, pool *transport.Pool, factories map[string]Factory) *Manager {
	return &Manager{
		config:    store,
		pool:      pool,
		factories: maps.Clone(factories),
		instances: make(map[cacheKey]Site),
	}
}

func (m *Manager) SetOptions(opts transport.Options) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.options = opts
}

func (m *Manager) SiteExists(name string) bool {
	return m.config.GetSiteConfig(name) != nil
}

func (m *Manager) GetConfigSiteType(name string) *SiteType {
	for _, settings := range m.config.Get().SitesEnabled {
		if settings.GetName() != name {
			continue
		}
		if canonical := catalog.TemplateName(settings.Type); canonical != "" {
			return &SiteType{Name: canonical, Aliases: catalog.SITES[canonical].Aliases}
		}
		if m.factories[settings.Type] != nil {
			return &SiteType{Name: settings.Type}
		}
	}
	return nil
}

func (m *Manager) CreateSite(name string) (Site, error) {
	if err := m.config.Load(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, fmt.Errorf("site manager is closed")
	}
	key := cacheKey{name: name, options: m.options}
	if existing := m.instances[key]; existing != nil {
		return existing, nil
	}
	settings := m.config.GetSiteConfig(name)
	if settings == nil {
		return nil, fmt.Errorf("site %s not found", name)
	}
	instance, err := m.create(name, settings, m.pool, m.options)
	if err != nil {
		return nil, err
	}
	m.instances[key] = instance
	return instance, nil
}

// CreateTemporarySite gives candidate probes their own HTTP session.
func (m *Manager) CreateTemporarySite(name string, settings *config.SiteConfigStruct) (Site, func(), error) {
	if err := m.config.Load(); err != nil {
		return nil, nil, err
	}
	m.mu.Lock()
	options := m.options
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return nil, nil, fmt.Errorf("site manager is closed")
	}
	pool := transport.NewPool()
	instance, err := m.create(name, settings, pool, options)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	return instance, pool.Close, nil
}

func (m *Manager) create(name string, settings *config.SiteConfigStruct, pool *transport.Pool, opts transport.Options) (Site, error) {
	effective := *settings
	if template := catalog.SITES[settings.Type]; template != nil {
		effective = *template
		util.Assign(&effective, settings, []int{0}) // The template selects the platform.
	}
	factory := m.factories[effective.Type]
	if factory == nil {
		return nil, fmt.Errorf("unsupported site type %s", name)
	}
	return factory(name, &effective, m.config.Get(), pool, opts)
}

func (m *Manager) HTTP(name string, settings *config.SiteConfigStruct) (*httpx.AzureSession, [][]string, error) {
	m.mu.Lock()
	options := m.options
	m.mu.Unlock()
	return m.pool.Session(name, settings, m.config.Get(), options)
}

func (m *Manager) Purge(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, instance := range m.instances {
		if name == "" || name == key.name {
			instance.PurgeCache()
		}
	}
}

func (m *Manager) Invalidate(names ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, name := range names {
		for key := range m.instances {
			if key.name == name {
				delete(m.instances, key)
			}
		}
		m.pool.Invalidate(name)
	}
}

func (m *Manager) Close() {
	m.mu.Lock()
	m.instances = nil
	m.closed = true
	m.mu.Unlock()
	m.pool.Close()
}
