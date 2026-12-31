package sysproxy

// State represents the current OS system proxy configuration.
type State struct {
	Supported bool     `json:"supported"`
	Enabled   bool     `json:"enabled"`
	Host      string   `json:"host,omitempty"`
	Port      int      `json:"port,omitempty"`
	Services  []string `json:"services,omitempty"`
	Detail    string   `json:"detail,omitempty"`
}
