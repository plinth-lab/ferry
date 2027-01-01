package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	DefaultMixedPort         = 17890
	DefaultForceProxyPort    = 17891
	DefaultUIAddr            = "127.0.0.1:19090"
	DefaultControllerAddr    = "127.0.0.1:19091"
	DefaultMitmPort          = 18888
	DefaultConnectPort       = 19095
	DefaultMitmMaxRecords    = 500
	DefaultMode              = "rule"
	DefaultLogLevel          = "warning"
	DefaultTunStack          = "mixed"
	DefaultRoutingPreset     = "profile" // "profile", "gfw_direct", "cn_bypass"
	DefaultGeoUpdateInterval = 24
)

// RouteRule defines a custom domain/IP routing rule injected at the top of Mihomo rules.
type RouteRule struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	Type    string `json:"type"`   // "DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD", "IP-CIDR"
	Value   string `json:"value"`  // e.g. "google.com", "10.0.0.0/8"
	Target  string `json:"target"` // "DIRECT", "PROXY", "REJECT", or any proxy group name
	Targets  []string `json:"targets,omitempty"`
	Strategy string   `json:"strategy,omitempty"`
	Note    string `json:"note,omitempty"`
}

// MitmRule defines a Map Local mock, Rewrite, or Breakpoint rule for HTTP/HTTPS debugging.
type MitmRule struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Enabled        bool              `json:"enabled"`
	Action         string            `json:"action"`          // "map_local", "rewrite", "breakpoint"
	Phase          string            `json:"phase,omitempty"` // for breakpoint: "request", "response", "both"
	Method         string            `json:"method,omitempty"`
	URLPattern     string            `json:"url_pattern"`
	MockStatus     int               `json:"mock_status,omitempty"`
	MockHeaders    map[string]string `json:"mock_headers,omitempty"`
	MockBody       string            `json:"mock_body,omitempty"`
	DelayMs        int               `json:"delay_ms,omitempty"`
	SetReqHeaders  map[string]string `json:"set_req_headers,omitempty"`
	SetRespHeaders map[string]string `json:"set_resp_headers,omitempty"`
	ReplaceFind    string            `json:"replace_find,omitempty"`
	ReplaceWith    string            `json:"replace_with,omitempty"`
}

// CustomGroup defines a user-created proxy group supporting dynamic regex filtering
// across enabled subscriptions and/or explicit cross-subscription node selection.
type CustomGroup struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Type          string   `json:"type"` // "select" or "url-test"
	Enabled       bool     `json:"enabled"`
	SourceProfile string   `json:"source_profile,omitempty"` // "" = all enabled profiles, or profile ID
	Filter        string   `json:"filter,omitempty"`         // case-insensitive regex / keywords (e.g. "香港|HK")
	Exclude       string   `json:"exclude,omitempty"`        // optional exclude regex
	Nodes         []string `json:"nodes,omitempty"`          // explicit node or group names
	IncludeDirect bool     `json:"include_direct,omitempty"`
}


// SyncConfig holds device-local cloud synchronization settings (never synced remotely).
type SyncConfig struct {
	Enabled             bool   `json:"enabled"`
	Mode                string `json:"mode"` // "unified" (auto 3-way merge) or "isolated" (backup + manual pull)
	Provider            string `json:"provider"` // "webdav" or "s3"
	DeviceID            string `json:"device_id"`
	DeviceName          string `json:"device_name"`
	Endpoint            string `json:"endpoint"`
	Bucket              string `json:"bucket,omitempty"`
	Region              string `json:"region,omitempty"`
	Prefix              string `json:"prefix,omitempty"`
	AccessKey           string `json:"access_key,omitempty"`
	SecretKey           string `json:"secret_key,omitempty"`
	Username            string `json:"username,omitempty"`
	Password            string `json:"password,omitempty"`
	Passphrase          string `json:"passphrase,omitempty"`
	SyncSelectedNodes   bool   `json:"sync_selected_nodes,omitempty"`
	AutoSyncIntervalMin int    `json:"auto_sync_interval_min,omitempty"`
	LastSyncRev         int64  `json:"last_sync_rev,omitempty"`
	LastSyncAt          int64  `json:"last_sync_at,omitempty"`
	LastSyncError       string `json:"last_sync_error,omitempty"`
}

// ProfileMeta stores metadata for an imported or remote subscription profile.
type ProfileMeta struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Type         string            `json:"type"` // "remote" or "local"
	URL          string            `json:"url,omitempty"`
	File         string            `json:"file"`
	OverrideFile string            `json:"override_file,omitempty"`
	Prefix       string            `json:"prefix,omitempty"`
	UpdatedAt    int64             `json:"updated_at"`
	Upload       int64             `json:"upload,omitempty"`
	Download     int64             `json:"download,omitempty"`
	Total        int64             `json:"total,omitempty"`
	Expire       int64             `json:"expire,omitempty"`
	Selected     map[string]string `json:"selected,omitempty"`
}

// HostsProfile represents a named, switchable Hosts environment (e.g. 本地联调 / 测试服 / 预发).
type HostsProfile struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Color     string            `json:"color,omitempty"`
	Enabled   bool              `json:"enabled"`
	Entries   map[string]string `json:"entries,omitempty"`
	RawText   string            `json:"raw_text,omitempty"`
	UpdatedAt int64             `json:"updated_at,omitempty"`
}

// TunnelRule defines one local service exposed through a ferry-relay server.
type TunnelRule struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	Protocol   string `json:"protocol"`              // "http" or "tcp"
	LocalAddr  string `json:"local_addr"`            // e.g. "127.0.0.1:3000"
	Subdomain  string `json:"subdomain,omitempty"`   // HTTP host prefix (e.g. "api")
	RemotePort int    `json:"remote_port,omitempty"` // TCP relay port (0 = auto assign)
	HostHeader       string `json:"host_header,omitempty"`        // optional HTTP Host header rewrite
	AllowNonLoopback bool   `json:"allow_non_loopback,omitempty"` // explicit opt-in to forward non-loopback LAN targets
	UpdatedAt        int64  `json:"updated_at,omitempty"`
}

// TunnelConfig holds reverse-tunnel client configuration (persisted & cloud-syncable).
type TunnelConfig struct {
	Enabled            bool         `json:"enabled"`
	ServerAddr         string       `json:"server_addr"`
	Token              string       `json:"token,omitempty"`
	UseTLS             bool         `json:"use_tls"`
	InsecureSkipVerify bool         `json:"insecure_skip_verify,omitempty"`
	ServerName         string       `json:"server_name,omitempty"`
	BaseDomain         string       `json:"base_domain,omitempty"`
	Rules              []TunnelRule `json:"rules,omitempty"`
}

// Settings holds persistent Ferry configuration.
type Settings struct {
	MixedPort         int           `json:"mixed_port"`
	ForceProxyPort    int           `json:"force_proxy_port"`
	SocksPort         int           `json:"socks_port,omitempty"`
	HTTPPort          int           `json:"http_port,omitempty"`
	UIAddr            string        `json:"ui_addr"`
	ControllerAddr   string        `json:"controller_addr"`
	ControllerSecret string        `json:"controller_secret"`
	AllowLAN         bool          `json:"allow_lan"`
	Mode             string        `json:"mode"`
	LogLevel         string        `json:"log_level"`
	IPv6             bool          `json:"ipv6"`
	SysProxyEnabled  bool          `json:"sysproxy_enabled"`
	SysProxyUseMitm  bool          `json:"sysproxy_use_mitm"`
	SysProxyBypass   []string      `json:"sysproxy_bypass"`
	TunEnabled       bool          `json:"tun_enabled"`
	TunStack         string        `json:"tun_stack"`
	TunStrictRoute   bool          `json:"tun_strict_route"`
	TunExcludeRoutes []string      `json:"tun_exclude_routes"`
	MitmEnabled      bool          `json:"mitm_enabled"`
	MitmInsecureUpstream bool `json:"mitm_insecure_upstream,omitempty"`
	MitmPort         int           `json:"mitm_port"`
	MitmAllowLAN     bool          `json:"mitm_allow_lan"`
	MitmDecryptMode  string        `json:"mitm_decrypt_mode,omitempty"` // "allowlist", "smart", "all"
	MitmDecryptAll   bool          `json:"mitm_decrypt_all"`
	MitmBlockQUIC    bool          `json:"mitm_block_quic"`
	MitmAllowlist    []string      `json:"mitm_allowlist"`
	MitmDenylist     []string      `json:"mitm_denylist,omitempty"`
	MitmMaxRecords    int           `json:"mitm_max_records"`
	MitmRules            []MitmRule    `json:"mitm_rules"`
	ConnectEnabled       bool          `json:"connect_enabled"`
	ConnectPort          int           `json:"connect_port"`
	ConnectDeviceName    string        `json:"connect_device_name,omitempty"`
	ConnectVisibility    string        `json:"connect_visibility,omitempty"` // "nearby" | "groups" | "hidden"
	ConnectReceiveMode   string        `json:"connect_receive_mode,omitempty"` // "confirm" | "auto_trusted" | "auto_all"
	ConnectAutoClipboard bool          `json:"connect_auto_clipboard"`
	ConnectSaveDir       string        `json:"connect_save_dir,omitempty"`
	RoutingPreset     string        `json:"routing_preset"`      // "profile", "gfw_direct", "cn_bypass"
	RoutingProxyGroup string        `json:"routing_proxy_group"` // default proxy group for presets / custom rules (auto-detected if empty)
	AdBlockEnabled    bool          `json:"adblock_enabled"`     // block ads/trackers via GEOSITE,category-ads-all,REJECT
	GeoAutoUpdate     bool          `json:"geo_auto_update"`
	GeoUpdateInterval int           `json:"geo_update_interval"` // hours
	CustomRoutes      []RouteRule       `json:"custom_routes"`
	HostsEnabled      bool              `json:"hosts_enabled"`
	Hosts             map[string]string `json:"hosts,omitempty"`
	HostsProfiles     []HostsProfile    `json:"hosts_profiles,omitempty"`
	SentinelPorts     []int             `json:"sentinel_ports,omitempty"`
	AutoRegionGroups  bool              `json:"auto_region_groups"`
	CustomGroups      []CustomGroup     `json:"custom_groups,omitempty"`
	ServiceRoutes     map[string]string `json:"service_routes,omitempty"`
	ActiveProfileID   string            `json:"active_profile_id"`
	EnabledProfileIDs []string          `json:"enabled_profile_ids,omitempty"`
	Profiles          []ProfileMeta `json:"profiles"`
	Sync              SyncConfig    `json:"sync"`
	Tunnel            TunnelConfig  `json:"tunnel"`
}

// Store manages atomic persistence of Settings and directory layout.
type Store struct {
	mu          sync.RWMutex
	dataDir     string
	settings    Settings
	lastModTime time.Time
	lastSize    int64
}

// DefaultDataDir returns ~/.config/ferry across platforms.
func DefaultDataDir() (string, error) {
	if custom := os.Getenv("FERRY_DATA_DIR"); custom != "" {
		return custom, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, ".config", "ferry"), nil
}

// DefaultBypassList returns standard local/LAN bypass rules.
func DefaultBypassList() []string {
	return []string{
		"127.0.0.1",
		"localhost",
		"*.local",
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"100.64.0.0/10",
		"<local>",
	}
}

// DefaultTunExcludeRoutes excludes Tailscale CGNAT and LAN subnets from TUN routing by default.
func DefaultTunExcludeRoutes() []string {
	return []string{
		"100.64.0.0/10",
		"192.168.0.0/16",
		"10.0.0.0/8",
		"172.16.0.0/12",
	}
}

func randomSecret() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "liteproxy-local-secret"
	}
	return hex.EncodeToString(b)
}

func defaultSettings() Settings {
	return Settings{
		MixedPort:         DefaultMixedPort,
		ForceProxyPort:    DefaultForceProxyPort,
		UIAddr:            DefaultUIAddr,
		ControllerAddr:   DefaultControllerAddr,
		ControllerSecret: randomSecret(),
		AllowLAN:         false,
		Mode:             DefaultMode,
		LogLevel:         DefaultLogLevel,
		IPv6:             false,
		SysProxyEnabled:  false,
		SysProxyUseMitm:  false,
		SysProxyBypass:   DefaultBypassList(),
		TunEnabled:       false,
		TunStack:         DefaultTunStack,
		TunStrictRoute:   false,
		TunExcludeRoutes: DefaultTunExcludeRoutes(),
		MitmEnabled:      false,
		MitmPort:         DefaultMitmPort,
		MitmAllowLAN:     false,
		MitmDecryptMode:  "allowlist",
		MitmDecryptAll:   false,
		MitmBlockQUIC:    true,
		MitmAllowlist:    []string{},
		MitmDenylist:     []string{},
		MitmMaxRecords:    DefaultMitmMaxRecords,
		MitmRules:            []MitmRule{},
		ConnectEnabled:       false,
		ConnectPort:          DefaultConnectPort,
		ConnectVisibility:    "nearby",
		ConnectReceiveMode:   "confirm",
		ConnectAutoClipboard: false,
		RoutingPreset:     DefaultRoutingPreset,
		RoutingProxyGroup: "",
		GeoAutoUpdate:     true,
		GeoUpdateInterval: DefaultGeoUpdateInterval,
		CustomRoutes:      []RouteRule{},
		Profiles:          []ProfileMeta{},
	}
}

// OpenStore initializes the data directory and loads or creates settings.json.
func OpenStore(dataDir string) (*Store, error) {
	if dataDir == "" {
		var err error
		dataDir, err = DefaultDataDir()
		if err != nil {
			return nil, err
		}
	}
	absDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("abs data dir: %w", err)
	}

	for _, sub := range []string{"", "profiles", "overrides", "core", "logs", "ca", "sync", "backups"} {
		if err := os.MkdirAll(filepath.Join(absDir, sub), 0o755); err != nil {
			return nil, fmt.Errorf("create dir %s: %w", sub, err)
		}
	}

	s := &Store{
		dataDir:  absDir,
		settings: defaultSettings(),
	}

	cfgPath := s.SettingsPath()
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read settings: %w", err)
		}
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
		s.recordDiskStatLocked()
		return s, nil
	}

	if err := json.Unmarshal(raw, &s.settings); err != nil {
		return nil, fmt.Errorf("parse settings.json: %w", err)
	}
	s.normalizeLocked()
	s.recordDiskStatLocked()
	return s, nil
}

func (s *Store) normalizeLocked() {
	if s.settings.MixedPort <= 0 || s.settings.MixedPort > 65535 {
		s.settings.MixedPort = DefaultMixedPort
	}
	if s.settings.ForceProxyPort <= 0 || s.settings.ForceProxyPort > 65535 || s.settings.ForceProxyPort == s.settings.MixedPort {
		fp := s.settings.MixedPort + 1
		if fp > 65535 {
			fp = DefaultForceProxyPort
		}
		s.settings.ForceProxyPort = fp
	}
	if s.settings.UIAddr == "" {
		s.settings.UIAddr = DefaultUIAddr
	}
	if s.settings.ControllerAddr == "" {
		s.settings.ControllerAddr = DefaultControllerAddr
	}
	if s.settings.ControllerSecret == "" {
		s.settings.ControllerSecret = randomSecret()
	}
	if s.settings.Mode == "" {
		s.settings.Mode = DefaultMode
	}
	if s.settings.LogLevel == "" {
		s.settings.LogLevel = DefaultLogLevel
	}
	if len(s.settings.SysProxyBypass) == 0 {
		s.settings.SysProxyBypass = DefaultBypassList()
	}
	if s.settings.TunStack == "" {
		s.settings.TunStack = DefaultTunStack
	}
	if s.settings.TunExcludeRoutes == nil {
		s.settings.TunExcludeRoutes = DefaultTunExcludeRoutes()
	}
	if s.settings.MitmPort <= 0 || s.settings.MitmPort > 65535 {
		s.settings.MitmPort = DefaultMitmPort
	}
	if s.settings.MitmMaxRecords <= 0 || s.settings.MitmMaxRecords > 5000 {
		s.settings.MitmMaxRecords = DefaultMitmMaxRecords
	}
	if s.settings.MitmAllowlist == nil {
		s.settings.MitmAllowlist = []string{}
	}
	if s.settings.MitmDenylist == nil {
		s.settings.MitmDenylist = []string{}
	}
	switch s.settings.MitmDecryptMode {
	case "allowlist", "smart", "all":
	default:
		if s.settings.MitmDecryptAll {
			s.settings.MitmDecryptMode = "all"
		} else {
			s.settings.MitmDecryptMode = "allowlist"
		}
	}
	s.settings.MitmDecryptAll = s.settings.MitmDecryptMode == "all"
	if s.settings.MitmRules == nil {
		s.settings.MitmRules = []MitmRule{}
	}
	if s.settings.ConnectPort <= 0 || s.settings.ConnectPort > 65535 {
		s.settings.ConnectPort = DefaultConnectPort
	}
	switch s.settings.ConnectVisibility {
	case "nearby", "groups", "hidden":
	case "public":
		s.settings.ConnectVisibility = "nearby"
	case "private":
		s.settings.ConnectVisibility = "groups"
	default:
		s.settings.ConnectVisibility = "nearby"
	}
	switch s.settings.ConnectReceiveMode {
	case "confirm", "auto_trusted", "auto_all":
	default:
		s.settings.ConnectReceiveMode = "confirm"
	}
	if s.settings.RoutingPreset != "profile" && s.settings.RoutingPreset != "gfw_direct" && s.settings.RoutingPreset != "cn_bypass" {
		s.settings.RoutingPreset = DefaultRoutingPreset
	}
	if s.settings.GeoUpdateInterval <= 0 || s.settings.GeoUpdateInterval > 720 {
		s.settings.GeoUpdateInterval = DefaultGeoUpdateInterval
	}
	if s.settings.CustomRoutes == nil {
		s.settings.CustomRoutes = []RouteRule{}
	}
	if len(s.settings.HostsProfiles) == 0 && len(s.settings.Hosts) > 0 {
		s.settings.HostsProfiles = []HostsProfile{{
			ID:      "default",
			Name:    "默认环境",
			Color:   "blue",
			Enabled: true,
			Entries: cloneStringMap(s.settings.Hosts),
		}}
	}
	if s.settings.HostsProfiles == nil {
		s.settings.HostsProfiles = []HostsProfile{}
	} else {
		seenIDs := make(map[string]bool, len(s.settings.HostsProfiles))
		cleaned := make([]HostsProfile, 0, len(s.settings.HostsProfiles))
		for _, hp := range s.settings.HostsProfiles {
			hp.ID = strings.TrimSpace(hp.ID)
			hp.Name = strings.TrimSpace(hp.Name)
			if hp.ID == "" || seenIDs[hp.ID] {
				continue
			}
			if hp.Name == "" {
				hp.Name = hp.ID
			}
			if hp.Color == "" {
				hp.Color = "blue"
			}
			if hp.Entries == nil {
				hp.Entries = map[string]string{}
			}
			seenIDs[hp.ID] = true
			cleaned = append(cleaned, hp)
		}
		s.settings.HostsProfiles = cleaned
	}
	if len(s.settings.SentinelPorts) > 0 {
		seenPort := make(map[int]bool, len(s.settings.SentinelPorts))
		ports := make([]int, 0, len(s.settings.SentinelPorts))
		for _, pt := range s.settings.SentinelPorts {
			if pt >= 1 && pt <= 65535 && !seenPort[pt] && len(ports) < 64 {
				seenPort[pt] = true
				ports = append(ports, pt)
			}
		}
		s.settings.SentinelPorts = ports
	} else if s.settings.SentinelPorts == nil {
		s.settings.SentinelPorts = []int{}
	}
	if s.settings.Profiles == nil {
		s.settings.Profiles = []ProfileMeta{}
	}
	s.settings.Tunnel.ServerAddr = strings.TrimSpace(s.settings.Tunnel.ServerAddr)
	s.settings.Tunnel.ServerName = strings.TrimSpace(s.settings.Tunnel.ServerName)
	s.settings.Tunnel.BaseDomain = strings.Trim(strings.ToLower(strings.TrimSpace(s.settings.Tunnel.BaseDomain)), ".")
	if s.settings.Tunnel.Rules == nil {
		s.settings.Tunnel.Rules = []TunnelRule{}
	} else {
		seenTID := make(map[string]bool, len(s.settings.Tunnel.Rules))
		cleaned := make([]TunnelRule, 0, len(s.settings.Tunnel.Rules))
		for _, r := range s.settings.Tunnel.Rules {
			r.ID = strings.TrimSpace(r.ID)
			r.Name = strings.TrimSpace(r.Name)
			r.Protocol = strings.ToLower(strings.TrimSpace(r.Protocol))
			r.LocalAddr = strings.TrimSpace(r.LocalAddr)
			r.Subdomain = strings.ToLower(strings.TrimSpace(r.Subdomain))
			r.HostHeader = strings.TrimSpace(r.HostHeader)
			if r.ID == "" || seenTID[r.ID] {
				continue
			}
			if r.Protocol != "http" && r.Protocol != "tcp" {
				r.Protocol = "http"
			}
			if r.Name == "" {
				r.Name = r.ID
			}
			if r.RemotePort < 0 || r.RemotePort > 65535 {
				r.RemotePort = 0
			}
			seenTID[r.ID] = true
			cleaned = append(cleaned, r)
		}
		s.settings.Tunnel.Rules = cleaned
	}
	if s.settings.Sync.Mode != "unified" && s.settings.Sync.Mode != "isolated" {
		s.settings.Sync.Mode = "isolated"
	}
	if s.settings.Sync.Provider != "webdav" && s.settings.Sync.Provider != "s3" {
		s.settings.Sync.Provider = "webdav"
	}
	if s.settings.Sync.DeviceID == "" {
		s.settings.Sync.DeviceID = "dev-" + randomSecret()[:12]
	}
	if s.settings.Sync.Prefix == "" {
		s.settings.Sync.Prefix = "ferry-sync"
	}
	if s.settings.Sync.AutoSyncIntervalMin <= 0 {
		s.settings.Sync.AutoSyncIntervalMin = 15
	}
}

func (s *Store) DataDir() string      { return s.dataDir }
func (s *Store) ProfilesDir() string  { return filepath.Join(s.dataDir, "profiles") }
func (s *Store) OverridesDir() string { return filepath.Join(s.dataDir, "overrides") }
func (s *Store) CoreDir() string      { return filepath.Join(s.dataDir, "core") }
func (s *Store) LogsDir() string      { return filepath.Join(s.dataDir, "logs") }
func (s *Store) CADir() string        { return filepath.Join(s.dataDir, "ca") }
func (s *Store) SyncDir() string      { return filepath.Join(s.dataDir, "sync") }
func (s *Store) BackupsDir() string   { return filepath.Join(s.dataDir, "backups") }
func (s *Store) SettingsPath() string { return filepath.Join(s.dataDir, "settings.json") }
func (s *Store) PIDPath() string      { return filepath.Join(s.dataDir, "ferry.pid") }

// ProfilePath returns the absolute path to a profile YAML file.
func (s *Store) ProfilePath(file string) string {
	return filepath.Join(s.ProfilesDir(), filepath.Base(file))
}

// OverridePath returns the absolute path to a profile override YAML file.
func (s *Store) OverridePath(file string) string {
	return filepath.Join(s.OverridesDir(), filepath.Base(file))
}

// Get returns a deep copy of current settings.
func (s *Store) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneSettings(s.settings)
}

// ReloadFromDisk reloads settings.json if another process sharing dataDir (e.g. iOS App + Extension) updated it.
func (s *Store) ReloadFromDisk() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, _ := acquireFileLock(filepath.Join(s.dataDir, "settings.lock"))
	defer unlock()
	return s.reloadIfChangedLocked()
}

func (s *Store) recordDiskStatLocked() {
	if fi, err := os.Stat(s.SettingsPath()); err == nil {
		s.lastModTime = fi.ModTime()
		s.lastSize = fi.Size()
	}
}

func (s *Store) reloadIfChangedLocked() error {
	fi, err := os.Stat(s.SettingsPath())
	if err != nil {
		return nil
	}
	if !s.lastModTime.IsZero() && fi.ModTime().Equal(s.lastModTime) && fi.Size() == s.lastSize {
		return nil
	}
	raw, err := os.ReadFile(s.SettingsPath())
	if err != nil {
		return err
	}
	var disk Settings
	if err := json.Unmarshal(raw, &disk); err != nil {
		return err
	}
	s.settings = disk
	s.normalizeLocked()
	s.lastModTime = fi.ModTime()
	s.lastSize = fi.Size()
	return nil
}

// Update atomically mutates and persists settings with cross-process lock and unique temp file commit.
func (s *Store) Update(fn func(*Settings) error) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	unlock, _ := acquireFileLock(filepath.Join(s.dataDir, "settings.lock"))
	defer unlock()

	_ = s.reloadIfChangedLocked()

	next := cloneSettings(s.settings)
	if err := fn(&next); err != nil {
		return cloneSettings(s.settings), err
	}
	prev := s.settings
	s.settings = next
	s.normalizeLocked()
	if err := s.saveLocked(); err != nil {
		s.settings = prev
		return cloneSettings(s.settings), err
	}
	s.recordDiskStatLocked()
	return cloneSettings(s.settings), nil
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.settings, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}
	data = append(data, '\n')

	f, err := os.CreateTemp(s.dataDir, "settings-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp settings: %w", err)
	}
	tmp := f.Name()
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	if err := f.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("chmod temp settings: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temp settings: %w", err)
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temp settings: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("close temp settings: %w", err)
	}
	if err := os.Rename(tmp, s.SettingsPath()); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("commit settings: %w", err)
	}
	return nil
}

func cloneSettings(in Settings) Settings {
	out := in
	if in.SysProxyBypass != nil {
		out.SysProxyBypass = append([]string(nil), in.SysProxyBypass...)
	}
	if in.TunExcludeRoutes != nil {
		out.TunExcludeRoutes = append([]string(nil), in.TunExcludeRoutes...)
	}
	if in.MitmAllowlist != nil {
		out.MitmAllowlist = append([]string(nil), in.MitmAllowlist...)
	}
	if in.MitmDenylist != nil {
		out.MitmDenylist = append([]string(nil), in.MitmDenylist...)
	}
	if in.MitmRules != nil {
		out.MitmRules = make([]MitmRule, len(in.MitmRules))
		for i, r := range in.MitmRules {
			cr := r
			cr.MockHeaders = cloneStringMap(r.MockHeaders)
			cr.SetReqHeaders = cloneStringMap(r.SetReqHeaders)
			cr.SetRespHeaders = cloneStringMap(r.SetRespHeaders)
			out.MitmRules[i] = cr
		}
	}
	if in.CustomRoutes != nil {
		out.CustomRoutes = append([]RouteRule(nil), in.CustomRoutes...)
	}
	if in.CustomGroups != nil {
		out.CustomGroups = make([]CustomGroup, len(in.CustomGroups))
		for i, g := range in.CustomGroups {
			cg := g
			if g.Nodes != nil {
				cg.Nodes = append([]string(nil), g.Nodes...)
			}
			out.CustomGroups[i] = cg
		}
	}
	out.ServiceRoutes = cloneStringMap(in.ServiceRoutes)
	out.Hosts = cloneStringMap(in.Hosts)
	if in.HostsProfiles != nil {
		out.HostsProfiles = make([]HostsProfile, len(in.HostsProfiles))
		for i, hp := range in.HostsProfiles {
			cp := hp
			cp.Entries = cloneStringMap(hp.Entries)
			out.HostsProfiles[i] = cp
		}
	}
	if in.SentinelPorts != nil {
		out.SentinelPorts = append([]int(nil), in.SentinelPorts...)
	}
	if in.Tunnel.Rules != nil {
		out.Tunnel.Rules = append([]TunnelRule(nil), in.Tunnel.Rules...)
	}
	if in.EnabledProfileIDs != nil {
		out.EnabledProfileIDs = append([]string(nil), in.EnabledProfileIDs...)
	}
	if in.Profiles != nil {
		out.Profiles = make([]ProfileMeta, len(in.Profiles))
		for i, p := range in.Profiles {
			cp := p
			if p.Selected != nil {
				cp.Selected = make(map[string]string, len(p.Selected))
				for k, v := range p.Selected {
					cp.Selected[k] = v
				}
			}
			out.Profiles[i] = cp
		}
	}
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}


// EffectiveHosts returns the active merged domain->IP map injected into Mihomo DNS.
// When HostsEnabled is false, returns an empty map. When HostsProfiles is populated,
// enabled profiles are merged in order (later enabled profiles override earlier ones).
func EffectiveHosts(st Settings) map[string]string {
	if !st.HostsEnabled {
		return map[string]string{}
	}
	out := map[string]string{}
	if len(st.HostsProfiles) > 0 {
		for _, hp := range st.HostsProfiles {
			if !hp.Enabled {
				continue
			}
			for k, v := range hp.Entries {
				k = strings.TrimSpace(k)
				v = strings.TrimSpace(v)
				if k != "" && v != "" {
					out[k] = v
				}
			}
		}
		return out
	}
	for k, v := range st.Hosts {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}

// SyncHostsFromProfiles materializes merged enabled profile entries into legacy cfg.Hosts
// so existing desktop/mobile/sync consumers stay 100% consistent.
func SyncHostsFromProfiles(cfg *Settings) {
	if cfg == nil || len(cfg.HostsProfiles) == 0 {
		return
	}
	merged := map[string]string{}
	for _, hp := range cfg.HostsProfiles {
		if !hp.Enabled {
			continue
		}
		for k, v := range hp.Entries {
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			if k != "" && v != "" {
				merged[k] = v
			}
		}
	}
	cfg.Hosts = merged
}
