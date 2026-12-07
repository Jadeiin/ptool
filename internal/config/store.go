package config

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/gofrs/flock"
	"github.com/natefinch/atomic"
	"github.com/spf13/viper"

	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/util"
)

// Store owns the configuration path and the last loaded snapshot for a session.
type Store struct {
	mu       sync.RWMutex
	path     string
	snapshot *snapshot
}

type snapshot struct {
	data         *ConfigStruct
	clients      map[string]*ClientConfigStruct
	sites        map[string]*SiteConfigStruct
	groups       map[string]*GroupConfigStruct
	aliases      map[string]*AliasConfigStruct
	cookieclouds map[string]*CookiecloudConfigStruct
}

func DefaultPath() string {
	home, _ := os.UserHomeDir()
	toml := filepath.Join(home, ".config", "ptool", "ptool.toml")
	for _, path := range []string{toml, filepath.Join(home, ".config", "ptool", "ptool.yaml"), "ptool.toml", "ptool.yaml"} {
		if _, err := os.Stat(path); err == nil || !os.IsNotExist(err) {
			return path
		}
	}
	return toml
}

func NewStore(path string) *Store {
	if path == "" {
		path = DefaultPath()
	}
	return &Store{path: path}
}

// SetPath records the path selected by the root command before loading configuration.
func (s *Store) SetPath(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setPathLocked(path)
}

func (s *Store) setPathLocked(path string) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("failed to resolve config path %q: %w", path, err)
	}
	if s.snapshot != nil && s.path != absolute {
		return fmt.Errorf("config already loaded from %q", s.path)
	}
	s.path = absolute
	return nil
}

func (s *Store) Path() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.path
}

func (s *Store) Dir() string {
	return filepath.Dir(s.Path())
}

func (s *Store) Type() string {
	return strings.TrimPrefix(filepath.Ext(s.Path()), ".")
}

// Load validates the selected configuration on first use. A missing file
// supplies the same defaults as an empty configuration.
func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapshot != nil {
		return nil
	}
	if err := s.setPathLocked(s.path); err != nil {
		return err
	}
	_, data, err := readConfig(s.path)
	if err != nil {
		return err
	}
	s.snapshot, err = indexConfig(data)
	return err
}

func readConfig(path string) (*viper.Viper, *ConfigStruct, error) {
	reader := viper.New()
	reader.SetConfigFile(path)
	reader.SetConfigType(strings.TrimPrefix(filepath.Ext(path), "."))
	data := &ConfigStruct{}
	if err := reader.ReadInConfig(); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("failed to read config file %q: %w", path, err)
		}
	} else if err := reader.Unmarshal(data); err != nil {
		return nil, nil, fmt.Errorf("failed to parse config file %q: %w", path, err)
	}
	return reader, data, nil
}

func indexConfig(data *ConfigStruct) (*snapshot, error) {
	state := &snapshot{
		data:         data,
		clients:      make(map[string]*ClientConfigStruct),
		sites:        make(map[string]*SiteConfigStruct),
		groups:       make(map[string]*GroupConfigStruct),
		aliases:      make(map[string]*AliasConfigStruct),
		cookieclouds: make(map[string]*CookiecloudConfigStruct),
	}
	if data.ShellMaxSuggestions < 0 {
		data.ShellMaxSuggestions = 0
	} else if data.ShellMaxSuggestions == 0 {
		data.ShellMaxSuggestions = DEFAULT_SHELL_MAX_SUGGESTIONS
	}
	if data.ShellMaxHistory == 0 {
		data.ShellMaxHistory = DEFAULT_SHELL_MAX_HISTORY
	}
	for _, client := range data.Clients {
		if client == nil {
			return nil, fmt.Errorf("empty client entry in config")
		}
		if err := validateName("client", client.Name, state.clients); err != nil {
			return nil, err
		}
		if err := normalizeClient(client); err != nil {
			return nil, err
		}
		state.clients[client.Name] = client
	}
	for _, site := range data.Sites {
		if site == nil {
			return nil, fmt.Errorf("empty site entry in config")
		}
		if err := validateName("site", site.GetName(), state.sites); err != nil {
			return nil, err
		}
		if err := site.Normalize(); err != nil {
			return nil, err
		}
		state.sites[site.GetName()] = site
	}
	for _, group := range data.Groups {
		if group == nil {
			return nil, fmt.Errorf("empty group entry in config")
		}
		if err := validateName("group", group.Name, state.groups); err != nil {
			return nil, err
		}
		state.groups[group.Name] = group
	}
	for _, alias := range data.Aliases {
		if alias == nil {
			return nil, fmt.Errorf("empty alias entry in config")
		}
		if alias.Name == "alias" {
			return nil, fmt.Errorf("invalid config file: alias name can not be 'alias' itself")
		}
		if err := validateName("alias", alias.Name, state.aliases); err != nil {
			return nil, err
		}
		state.aliases[alias.Name] = alias
	}
	for _, profile := range data.Cookieclouds {
		if profile == nil {
			return nil, fmt.Errorf("empty cookiecloud entry in config")
		}
		if profile.Name == "" {
			continue
		}
		if state.cookieclouds[profile.Name] != nil {
			return nil, fmt.Errorf("invalid config file: duplicate cookiecloud name %s found", profile.Name)
		}
		state.cookieclouds[profile.Name] = profile
	}
	data.ClientsEnabled = util.Filter(data.Clients, func(c *ClientConfigStruct) bool {
		return !c.Disabled
	})
	data.UpdateSitesDerivative()
	return state, nil
}

func normalizeClient(client *ClientConfigStruct) error {
	v, err := util.RAMInBytes(client.BrushMinDiskSpace)
	if err != nil || v < 0 {
		v = DEFAULT_CLIENT_BRUSH_MIN_DISK_SPACE
	}
	client.BrushMinDiskSpaceValue = v

	v, err = util.RAMInBytes(client.BrushSlowUploadSpeedTier)
	if err != nil || v <= 0 {
		v = DEFAULT_CLIENT_BRUSH_SLOW_UPLOAD_SPEED_TIER
	}
	client.BrushSlowUploadSpeedTierValue = v

	v, err = util.RAMInBytes(client.BrushDefaultUploadSpeedLimit)
	if err != nil || v <= 0 {
		v = DEFAULT_CLIENT_BRUSH_DEFAULT_UPLOAD_SPEED_LIMIT
	}
	client.BrushDefaultUploadSpeedLimitValue = v

	if client.Url != "" {
		u, err := url.Parse(client.Url)
		if err != nil {
			return fmt.Errorf("failed to parse client %s url config: %w", client.Name, err)
		}
		client.Url = u.String()
	}
	if client.BrushMaxDownloadingTorrents == 0 {
		client.BrushMaxDownloadingTorrents = DEFAULT_CLIENT_BRUSH_MAX_DOWNLOADING_TORRENTS
	}
	if client.BrushMaxTorrents == 0 {
		client.BrushMaxTorrents = DEFAULT_CLIENT_BRUSH_MAX_TORRENTS
	}
	if client.BrushMinRatio == 0 {
		client.BrushMinRatio = DEFAULT_CLIENT_BRUSH_MIN_RATION
	}
	return nil
}

func validateName[V any](kind, name string, items map[string]V) error {
	if name == "" || strings.ContainsAny(name, ",.:;'\"/\\<>[]{}|") {
		return fmt.Errorf("invalid config: invalid %s name %q", kind, name)
	}
	if _, exists := items[name]; exists {
		return fmt.Errorf("invalid config file: duplicate %s name %s found", kind, name)
	}
	return nil
}

// current returns the read-only snapshot. Its contents remain valid after a
// later update because writers build a separate snapshot.
func (s *Store) current() *snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.snapshot == nil {
		return &snapshot{data: &ConfigStruct{}}
	}
	return s.snapshot
}

func (s *Store) Get() *ConfigStruct {
	return s.current().data
}

func (s *Store) GetClientConfig(name string) *ClientConfigStruct {
	return s.current().clients[name]
}

func (s *Store) GetSiteConfig(name string) *SiteConfigStruct {
	return s.current().sites[name]
}

func (s *Store) GetAliasConfig(name string) *AliasConfigStruct {
	if alias := s.current().aliases[name]; alias != nil {
		return alias
	}
	for _, alias := range InternalAliases {
		if alias.Name == name {
			return alias
		}
	}
	return nil
}

func (s *Store) GetCookiecloudConfig(name string) *CookiecloudConfigStruct {
	return s.current().cookieclouds[name]
}

func (s *Store) GetGroupConfig(name string) *GroupConfigStruct {
	return s.current().groups[name]
}

func (s *Store) GetGroupSites(name string) []string {
	if name == "_all" {
		sitenames := []string{}
		for _, site := range s.Get().SitesEnabled {
			if !site.Dead && !site.Hidden {
				sitenames = append(sitenames, site.GetName())
			}
		}
		return sitenames
	}
	if group := s.GetGroupConfig(name); group != nil {
		return group.Sites
	}
	return nil
}

func (s *Store) ParseGroupAndOtherNamesWithoutDeduplicate(names ...string) []string {
	var expanded []string
	for _, name := range names {
		if groupSites := s.GetGroupSites(name); groupSites != nil {
			expanded = append(expanded, groupSites...)
		} else {
			expanded = append(expanded, name)
		}
	}
	return expanded
}

func (s *Store) ParseGroupAndOtherNames(names ...string) []string {
	return util.UniqueSlice(s.ParseGroupAndOtherNamesWithoutDeduplicate(names...))
}

var autoCommentPattern = regexp.MustCompile(`(?s)<!--\{ptool\}.*?-->`)

// UpdateSites merges changes into the selected file under the config file lock.
// After a successful write, a loaded session adopts the latest sites and keeps
// its existing settings for everything else.
func (s *Store) UpdateSites(updates []*SiteConfigStruct) ([]string, error) {
	if len(updates) == 0 {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.setPathLocked(s.path); err != nil {
		return nil, err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, constants.PERM_DIR); err != nil {
		return nil, err
	}
	lock, err := lockConfigFile(filepath.Join(dir, GLOBAL_INTERNAL_LOCK_FILE))
	if err != nil {
		return nil, err
	}
	defer lock.Close()

	writer, data, err := readConfig(s.path)
	if err != nil {
		return nil, err
	}
	onDisk, err := indexConfig(data)
	if err != nil {
		return nil, err
	}
	for _, update := range updates {
		if update == nil {
			return nil, fmt.Errorf("empty site update")
		}
		name := update.GetName()
		if s.snapshot != nil && !reflect.DeepEqual(s.snapshot.sites[name], onDisk.sites[name]) {
			return nil, fmt.Errorf("site %q changed on disk since config was loaded", name)
		}
		next := *update
		if next.AutoComment != "" {
			comment := fmt.Sprintf("<!--{ptool} %s-->", next.AutoComment)
			if autoCommentPattern.MatchString(next.Comment) {
				next.Comment = autoCommentPattern.ReplaceAllStringFunc(next.Comment, func(string) string { return comment })
			} else {
				next.Comment += comment
			}
		}
		index := slices.IndexFunc(data.Sites, func(site *SiteConfigStruct) bool {
			return site.GetName() == name
		})
		if index < 0 {
			data.Sites = append(data.Sites, &next)
		} else {
			data.Sites[index] = &next
		}
	}
	// Re-read the serialized form before publishing so derived fields and
	// write-only annotations are exactly what the next process would see.
	sites := make([]map[string]any, 0, len(data.Sites))
	for _, site := range data.Sites {
		sites = append(sites, util.StructToMap(*site, true, true))
	}
	writer.Set("sites", sites)
	var output bytes.Buffer
	if err := writer.WriteConfigTo(&output); err != nil {
		return nil, err
	}
	raw := output.Bytes()
	reader := viper.New()
	reader.SetConfigType(strings.TrimPrefix(filepath.Ext(s.path), "."))
	if err := reader.ReadConfig(bytes.NewReader(raw)); err != nil {
		return nil, err
	}
	nextData := &ConfigStruct{}
	if err := reader.Unmarshal(nextData); err != nil {
		return nil, err
	}
	next, err := indexConfig(nextData)
	if err != nil {
		return nil, err
	}
	writePath, err := filepath.EvalSymlinks(s.path)
	if errors.Is(err, os.ErrNotExist) {
		if info, lerr := os.Lstat(s.path); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("config symlink %q points to a missing target: %w", s.path, err)
		}
		writePath = s.path
	} else if err != nil {
		return nil, err
	}
	target, err := os.OpenFile(writePath, os.O_WRONLY, 0)
	if err == nil {
		err = target.Close()
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("failed to open config file %q for writing: %w", s.path, err)
	}
	if err := atomic.WriteFile(writePath, bytes.NewReader(raw)); err != nil {
		return nil, err
	}
	var changed []string
	if s.snapshot != nil {
		for name, site := range s.snapshot.sites {
			if !reflect.DeepEqual(site, next.sites[name]) {
				changed = append(changed, name)
			}
		}
		for name := range next.sites {
			if s.snapshot.sites[name] == nil {
				changed = append(changed, name)
			}
		}
		slices.Sort(changed)

		sessionData := *s.snapshot.data
		sessionData.Sites = next.data.Sites
		sessionData.SitesEnabled = next.data.SitesEnabled
		sessionSnapshot := *s.snapshot
		sessionSnapshot.data = &sessionData
		sessionSnapshot.sites = next.sites
		next = &sessionSnapshot
	}
	s.snapshot = next
	return changed, nil
}

// CreateDefaultConfigAt writes an example configuration to the given path.
func (s *Store) CreateDefaultConfigAt(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, constants.PERM_DIR); err != nil {
		return fmt.Errorf("config dir does NOT exists and can not be created: %w", err)
	}
	lock, err := lockConfigFile(filepath.Join(dir, GLOBAL_INTERNAL_LOCK_FILE))
	if err != nil {
		return err
	}
	defer lock.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		if err == nil {
			return fmt.Errorf("config file already exists")
		}
		return fmt.Errorf("failed to access config file: %w", err)
	}
	format := strings.TrimPrefix(filepath.Ext(path), ".")
	if format == "" {
		format = s.Type()
	}
	contents, err := DefaultConfigFs.ReadFile(EXAMPLE_CONFIG_FILE + "." + format)
	if err != nil {
		return fmt.Errorf("unsupported config file type %q: %w", format, err)
	}
	return atomic.WriteFile(path, bytes.NewReader(contents))
}

func (s *Store) LockConfigDirFile(name string) (*flock.Flock, error) {
	return lockConfigFile(filepath.Join(s.Dir(), name))
}

func lockConfigFile(path string) (*flock.Flock, error) {
	lock := flock.New(path)
	ok, err := lock.TryLock()
	if err != nil {
		return nil, fmt.Errorf("unable to acquire lock %q: %w", path, err)
	}
	if !ok {
		return nil, fmt.Errorf("unable to acquire lock %q", path)
	}
	return lock, nil
}
