package sync

import "ferry/internal/config"

// SyncProfilePayload bundles profile metadata + YAML content for portable cross-device sync.
type SyncProfilePayload struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Type      string            `json:"type"`
	URL       string            `json:"url,omitempty"`
	Prefix    string            `json:"prefix,omitempty"`
	UpdatedAt int64             `json:"updated_at"`
	Enabled   bool              `json:"enabled"`
	YAML      string            `json:"yaml"`
	Selected  map[string]string `json:"selected,omitempty"`
}

// ConfigSnapshot represents ONLY the syncable Config Spec layer (device-local ports/TUN/capture lists excluded).
type ConfigSnapshot struct {
	SchemaVersion     int                  `json:"schema_version"`
	DeviceID          string               `json:"device_id"`
	DeviceName        string               `json:"device_name"`
	UpdatedAt         int64                `json:"updated_at"`
	Mode              string               `json:"mode"`
	RoutingPreset     string               `json:"routing_preset"`
	AdBlockEnabled    bool                 `json:"adblock_enabled"`
	AutoRegionGroups  bool                 `json:"auto_region_groups"`
	HostsEnabled      bool                 `json:"hosts_enabled"`
	Hosts             map[string]string    `json:"hosts,omitempty"`
	ActiveProfileID   string               `json:"active_profile_id"`
	EnabledProfileIDs []string             `json:"enabled_profile_ids,omitempty"`
	Profiles          []SyncProfilePayload `json:"profiles"`
	CustomRoutes      []config.RouteRule   `json:"custom_routes"`
	CustomGroups      []config.CustomGroup `json:"custom_groups"`
	ServiceRoutes     map[string]string    `json:"service_routes,omitempty"`
	Tombstones        map[string]int64     `json:"tombstones,omitempty"` // key: "profile:<id>" | "rule:<id>" | "group:<id>" -> deleted_at unix
}

// SyncEvent records a human-readable configuration version change event.
type SyncEvent struct {
	Rev        int64  `json:"rev"`
	Timestamp  int64  `json:"timestamp"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Summary    string `json:"summary"`
	Profiles   int    `json:"profiles"`
	Rules      int    `json:"rules"`
	Groups     int    `json:"groups"`
}

// SharedManifest is stored as shared/manifest.json for the Unified pool.
type SharedManifest struct {
	Rev          int64       `json:"rev"`
	UpdatedAt    int64       `json:"updated_at"`
	UpdatedByID  string      `json:"updated_by_id"`
	UpdatedBy    string      `json:"updated_by"`
	Profiles     int         `json:"profiles"`
	Rules        int         `json:"rules"`
	Groups       int         `json:"groups"`
	Events       []SyncEvent `json:"events"`
}

// DeviceMeta is stored as devices/<device_id>/meta.json so Isolated mode can browse all machines' versions.
type DeviceMeta struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
	Mode       string `json:"mode"`
	Rev        int64  `json:"rev"`
	UpdatedAt  int64  `json:"updated_at"`
	Profiles   int    `json:"profiles"`
	Rules      int    `json:"rules"`
	Groups     int    `json:"groups"`
	Summary    string `json:"summary"`
}

// RemoteSource describes either the Unified pool ("shared") or a specific machine's snapshot for UI listing.
type RemoteSource struct {
	SourceID   string      `json:"source_id"` // "shared" or device_id
	Kind       string      `json:"kind"`      // "unified" or "device"
	Name       string      `json:"name"`
	Platform   string      `json:"platform,omitempty"`
	Mode       string      `json:"mode,omitempty"`
	IsSelf     bool        `json:"is_self"`
	Rev        int64       `json:"rev"`
	UpdatedAt  int64       `json:"updated_at"`
	Profiles   int         `json:"profiles"`
	Rules      int         `json:"rules"`
	Groups     int         `json:"groups"`
	Summary    string      `json:"summary"`
	Events     []SyncEvent `json:"events,omitempty"`
}

// PullPreview summarizes differences between a remote source and local state before applying.
type PullPreview struct {
	SourceID        string `json:"source_id"`
	SourceName      string `json:"source_name"`
	RemoteProfiles  int    `json:"remote_profiles"`
	RemoteRules     int    `json:"remote_rules"`
	RemoteGroups    int    `json:"remote_groups"`
	RemoteServices  int    `json:"remote_services"`
	LocalProfiles   int    `json:"local_profiles"`
	LocalRules      int    `json:"local_rules"`
	LocalGroups     int    `json:"local_groups"`
	LocalOnlyProfs  int    `json:"local_only_profs"`
	LocalOnlyRules  int    `json:"local_only_rules"`
	LocalOnlyGroups int    `json:"local_only_groups"`
}

// BackupInfo describes an automatic pre-sync local safety backup.
type BackupInfo struct {
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
	Size      int64  `json:"size"`
	Profiles  int    `json:"profiles"`
	Rules     int    `json:"rules"`
	Groups    int    `json:"groups"`
}
