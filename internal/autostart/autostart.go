package autostart

// State describes the current user-mode auto-launch configuration.
type State struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Path      string `json:"path,omitempty"`
	Detail    string `json:"detail,omitempty"`
}
