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

// SyncPinboard is a portable Paste-style colored fixed snippet group for cloud sync.
type SyncPinboard struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Color         string `json:"color"`
	Order         int    `json:"order"`
	SharedGroupID string `json:"shared_group_id,omitempty"`
	CreatedAt     int64  `json:"created_at"`
}

// SyncPinnedItem is a portable fixed card inside a Pinboard (live transient history is never uploaded).
type SyncPinnedItem struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // "text" | "link" | "image" | "file"
	Title       string `json:"title,omitempty"`
	Text        string `json:"text,omitempty"`
	Keyword     string `json:"keyword,omitempty"`
	CharCount   int    `json:"char_count,omitempty"`
	ImageID     string `json:"image_id,omitempty"`
	ImageBase64 string `json:"image_base64,omitempty"` // embedded for small pinned images (<= 1.5 MiB)
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	FileName    string `json:"file_name,omitempty"`
	FileSize    int64  `json:"file_size,omitempty"`
	PinboardID  string `json:"pinboard_id"`
	ContentHash string `json:"content_hash,omitempty"`
	CreatedAt   int64  `json:"created_at"`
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
	HostsEnabled      bool                  `json:"hosts_enabled"`
	Hosts             map[string]string     `json:"hosts,omitempty"`
	HostsProfiles     []config.HostsProfile `json:"hosts_profiles,omitempty"`
	Tunnel            *config.TunnelConfig  `json:"tunnel,omitempty"`
	ActiveProfileID   string               `json:"active_profile_id"`
	EnabledProfileIDs []string             `json:"enabled_profile_ids,omitempty"`
	Profiles          []SyncProfilePayload `json:"profiles"`
	CustomRoutes      []config.RouteRule   `json:"custom_routes"`
	CustomGroups      []config.CustomGroup `json:"custom_groups"`
	ServiceRoutes     map[string]string    `json:"service_routes,omitempty"`
	Pinboards         []SyncPinboard       `json:"pinboards,omitempty"`
	PinnedItems       []SyncPinnedItem     `json:"pinned_items,omitempty"`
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
	Pinboards  int    `json:"pinboards,omitempty"`
	Pinned     int    `json:"pinned,omitempty"`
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
	Pinboards    int         `json:"pinboards,omitempty"`
	Pinned       int         `json:"pinned,omitempty"`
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
	Pinboards  int    `json:"pinboards,omitempty"`
	Pinned     int    `json:"pinned,omitempty"`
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
	Pinboards  int         `json:"pinboards,omitempty"`
	Pinned     int         `json:"pinned,omitempty"`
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
	LocalOnlyGroups    int    `json:"local_only_groups"`
	RemotePinboards    int    `json:"remote_pinboards"`
	RemotePinned       int    `json:"remote_pinned"`
	LocalPinboards     int    `json:"local_pinboards"`
	LocalPinned        int    `json:"local_pinned"`
	LocalOnlyPinboards int    `json:"local_only_pinboards"`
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
