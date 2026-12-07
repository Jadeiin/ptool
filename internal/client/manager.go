package client

import (
	"fmt"
	"maps"
	"sync"

	"github.com/sagan/ptool/internal/config"
)

type Factory func(string, *config.ClientConfigStruct, *config.ConfigStruct) (Client, error)

// MetadataRefresher is implemented by clients that can explicitly refresh
// the metadata used by tracker checks and dynamic seeding.
type MetadataRefresher interface {
	RefreshMetadata() error
}

type Manager struct {
	config    *config.Store
	factories map[string]Factory
	mu        sync.Mutex
	clients   map[string]Client
	closed    bool
}

func NewManager(store *config.Store, factories map[string]Factory) *Manager {
	return &Manager{
		config:    store,
		factories: maps.Clone(factories),
		clients:   make(map[string]Client),
	}
}

func (m *Manager) ClientExists(name string) bool {
	return m.config.GetClientConfig(name) != nil
}

func (m *Manager) CreateClient(name string) (Client, error) {
	if err := m.config.Load(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, fmt.Errorf("client manager is closed")
	}
	if existing := m.clients[name]; existing != nil {
		return existing, nil
	}
	settings := m.config.GetClientConfig(name)
	if settings == nil {
		return nil, fmt.Errorf("client %s not existed", name)
	}
	factory := m.factories[settings.Type]
	if factory == nil {
		return nil, fmt.Errorf("unsupported client type %s", settings.Type)
	}
	instance, err := factory(name, settings, m.config.Get())
	if err != nil {
		return nil, err
	}
	m.clients[name] = instance
	return instance, nil
}

func (m *Manager) Purge(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for clientName, instance := range m.clients {
		if name == "" || name == clientName {
			instance.PurgeCache()
		}
	}
}

func (m *Manager) Close() {
	m.mu.Lock()
	clients := m.clients
	m.clients = nil
	m.closed = true
	m.mu.Unlock()

	var closes sync.WaitGroup
	for _, instance := range clients {
		closes.Go(instance.Close)
	}
	closes.Wait()
}
