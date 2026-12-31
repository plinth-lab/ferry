package profile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"ferry/internal/config"
	"ferry/internal/core"
)

// Manager handles remote subscriptions, local profiles, and Verge migration.
type Manager struct {
	store  *config.Store
	engine *core.Engine
}

func NewManager(store *config.Store, engine *core.Engine) *Manager {
	return &Manager{store: store, engine: engine}
}

func newID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("p%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

type subUserInfo struct {
	Upload   int64
	Download int64
	Total    int64
	Expire   int64
}

func parseSubscriptionUserinfo(header string) subUserInfo {
	var info subUserInfo
	for _, part := range strings.Split(header, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		val, err := strconv.ParseInt(strings.TrimSpace(kv[1]), 10, 64)
		if err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(kv[0])) {
		case "upload":
			info.Upload = val
		case "download":
			info.Download = val
		case "total":
			info.Total = val
		case "expire":
			info.Expire = val
		}
	}
	return info
}

func fetchSubscription(ctx context.Context, subURL string) ([]byte, subUserInfo, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, subURL, nil)
	if err != nil {
		return nil, subUserInfo{}, "", fmt.Errorf("invalid subscription url: %w", err)
	}
	req.Header.Set("User-Agent", "clash.meta/v1.19.36")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, subUserInfo{}, "", fmt.Errorf("download subscription: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, subUserInfo{}, "", fmt.Errorf("subscription HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return nil, subUserInfo{}, "", fmt.Errorf("read subscription body: %w", err)
	}
	if len(body) == 0 {
		return nil, subUserInfo{}, "", errors.New("subscription response is empty")
	}

	info := parseSubscriptionUserinfo(resp.Header.Get("Subscription-Userinfo"))
	suggestedName := extractFilename(resp.Header.Get("Content-Disposition"), subURL)
	return body, info, suggestedName, nil
}

func extractFilename(cd, rawURL string) string {
	if cd != "" {
		for _, part := range strings.Split(cd, ";") {
			part = strings.TrimSpace(part)
			lower := strings.ToLower(part)
			if strings.HasPrefix(lower, "filename*=") {
				v := strings.TrimPrefix(part, part[:len("filename*=")])
				if idx := strings.Index(v, "''"); idx >= 0 {
					if decoded, err := url.QueryUnescape(v[idx+2:]); err == nil && decoded != "" {
						return decoded
					}
				}
			} else if strings.HasPrefix(lower, "filename=") {
				v := strings.Trim(part[len("filename="):], `"' `)
				if v != "" {
					return v
				}
			}
		}
	}
	if u, err := url.Parse(rawURL); err == nil {
		base := path.Base(u.Path)
		if base != "" && base != "/" && base != "." {
			return base
		}
		if u.Host != "" {
			return u.Host
		}
	}
	return "subscription.yaml"
}

// AddRemote downloads, validates, stores, and optionally activates a remote subscription.
func (m *Manager) AddRemote(ctx context.Context, name, subURL string, activate bool) (config.ProfileMeta, error) {
	subURL = strings.TrimSpace(subURL)
	if subURL == "" {
		return config.ProfileMeta{}, errors.New("subscription url is required")
	}
	body, info, suggested, err := fetchSubscription(ctx, subURL)
	if err != nil {
		return config.ProfileMeta{}, err
	}
	if err := m.engine.ValidateYAML(body); err != nil {
		return config.ProfileMeta{}, err
	}

	name = strings.TrimSpace(name)
	if name == "" {
		name = suggested
	}
	id := newID()
	fileName := id + ".yaml"
	if err := os.WriteFile(m.store.ProfilePath(fileName), body, 0o600); err != nil {
		return config.ProfileMeta{}, fmt.Errorf("write profile file: %w", err)
	}

	meta := config.ProfileMeta{
		ID:        id,
		Name:      name,
		Type:      "remote",
		URL:       subURL,
		File:      fileName,
		UpdatedAt: time.Now().Unix(),
		Upload:    info.Upload,
		Download:  info.Download,
		Total:     info.Total,
		Expire:    info.Expire,
	}

	_, err = m.store.Update(func(s *config.Settings) error {
		s.Profiles = append(s.Profiles, meta)
		if activate || s.ActiveProfileID == "" {
			s.ActiveProfileID = meta.ID
		}
		return nil
	})
	if err != nil {
		return config.ProfileMeta{}, err
	}

	if activate || m.store.Get().ActiveProfileID == meta.ID {
		if err := m.engine.Reload(); err != nil {
			return meta, err
		}
	}
	return meta, nil
}

// AddLocal saves a local Clash/Mihomo YAML configuration.
func (m *Manager) AddLocal(name string, raw []byte, activate bool) (config.ProfileMeta, error) {
	if len(raw) == 0 {
		return config.ProfileMeta{}, errors.New("profile YAML is empty")
	}
	if err := m.engine.ValidateYAML(raw); err != nil {
		return config.ProfileMeta{}, err
	}

	name = strings.TrimSpace(name)
	if name == "" {
		name = "local-" + time.Now().Format("20060102-150405")
	}
	id := newID()
	fileName := id + ".yaml"
	if err := os.WriteFile(m.store.ProfilePath(fileName), raw, 0o600); err != nil {
		return config.ProfileMeta{}, fmt.Errorf("write profile file: %w", err)
	}

	meta := config.ProfileMeta{
		ID:        id,
		Name:      name,
		Type:      "local",
		File:      fileName,
		UpdatedAt: time.Now().Unix(),
	}

	_, err := m.store.Update(func(s *config.Settings) error {
		s.Profiles = append(s.Profiles, meta)
		if activate || s.ActiveProfileID == "" {
			s.ActiveProfileID = meta.ID
		}
		return nil
	})
	if err != nil {
		return config.ProfileMeta{}, err
	}

	if activate || m.store.Get().ActiveProfileID == meta.ID {
		if err := m.engine.Reload(); err != nil {
			return meta, err
		}
	}
	return meta, nil
}

// UpdateRemote re-downloads and validates an existing remote profile.
func (m *Manager) UpdateRemote(ctx context.Context, id string) (config.ProfileMeta, error) {
	st := m.store.Get()
	var target *config.ProfileMeta
	for i := range st.Profiles {
		if st.Profiles[i].ID == id {
			p := st.Profiles[i]
			target = &p
			break
		}
	}
	if target == nil {
		return config.ProfileMeta{}, fmt.Errorf("profile %q not found", id)
	}
	if target.URL == "" {
		return config.ProfileMeta{}, fmt.Errorf("profile %q has no remote URL", target.Name)
	}

	body, info, _, err := fetchSubscription(ctx, target.URL)
	if err != nil {
		return config.ProfileMeta{}, err
	}
	if err := m.engine.ValidateYAML(body); err != nil {
		return config.ProfileMeta{}, err
	}

	tmpPath := m.store.ProfilePath(target.File) + ".tmp"
	if err := os.WriteFile(tmpPath, body, 0o600); err != nil {
		return config.ProfileMeta{}, fmt.Errorf("write updated profile: %w", err)
	}
	if err := os.Rename(tmpPath, m.store.ProfilePath(target.File)); err != nil {
		_ = os.Remove(tmpPath)
		return config.ProfileMeta{}, fmt.Errorf("commit updated profile: %w", err)
	}

	var updated config.ProfileMeta
	_, err = m.store.Update(func(s *config.Settings) error {
		for i := range s.Profiles {
			if s.Profiles[i].ID == id {
				s.Profiles[i].UpdatedAt = time.Now().Unix()
				if info.Total > 0 || info.Upload > 0 || info.Download > 0 || info.Expire > 0 {
					s.Profiles[i].Upload = info.Upload
					s.Profiles[i].Download = info.Download
					s.Profiles[i].Total = info.Total
					s.Profiles[i].Expire = info.Expire
				}
				updated = s.Profiles[i]
				return nil
			}
		}
		return fmt.Errorf("profile %q not found", id)
	})
	if err != nil {
		return config.ProfileMeta{}, err
	}

	if st.ActiveProfileID == id {
		if err := m.engine.Reload(); err != nil {
			return updated, err
		}
	}
	return updated, nil
}

// Activate switches the active profile and reloads the embedded kernel.
func (m *Manager) Activate(id string) error {
	_, err := m.store.Update(func(s *config.Settings) error {
		for _, p := range s.Profiles {
			if p.ID == id {
				s.ActiveProfileID = id
				return nil
			}
		}
		return fmt.Errorf("profile %q not found", id)
	})
	if err != nil {
		return err
	}
	return m.engine.Reload()
}

// Delete removes a profile and its YAML file.
func (m *Manager) Delete(id string) error {
	var fileToRemove string
	var wasActive bool
	_, err := m.store.Update(func(s *config.Settings) error {
		idx := -1
		for i, p := range s.Profiles {
			if p.ID == id {
				idx = i
				fileToRemove = p.File
				break
			}
		}
		if idx < 0 {
			return fmt.Errorf("profile %q not found", id)
		}
		s.Profiles = append(s.Profiles[:idx], s.Profiles[idx+1:]...)
		if s.ActiveProfileID == id {
			wasActive = true
			if len(s.Profiles) > 0 {
				s.ActiveProfileID = s.Profiles[0].ID
			} else {
				s.ActiveProfileID = ""
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if fileToRemove != "" {
		_ = os.Remove(m.store.ProfilePath(fileToRemove))
	}
	if wasActive {
		return m.engine.Reload()
	}
	return nil
}

func isProfileEnabled(st config.Settings, id string) bool {
	for _, eid := range core.EffectiveEnabledProfileIDs(st) {
		if eid == id {
			return true
		}
	}
	return false
}

func ensureEnabledID(list []string, id string) []string {
	for _, x := range list {
		if x == id {
			return list
		}
	}
	return append(list, id)
}

// ToggleEnabled enables or disables a subscription in the multi-subscription pool.
func (m *Manager) ToggleEnabled(id string, enabled bool) ([]string, string, error) {
	prev := m.store.Get()
	updated, err := m.store.Update(func(s *config.Settings) error {
		found := false
		for _, p := range s.Profiles {
			if p.ID == id {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("profile %q not found", id)
		}
		cur := core.EffectiveEnabledProfileIDs(*s)
		if enabled {
			cur = ensureEnabledID(cur, id)
			if s.ActiveProfileID == "" {
				s.ActiveProfileID = id
			}
			s.EnabledProfileIDs = cur
			return nil
		}
		next := make([]string, 0, len(cur))
		for _, x := range cur {
			if x != id {
				next = append(next, x)
			}
		}
		if len(next) == 0 {
			return fmt.Errorf("至少保留一个已启用的订阅")
		}
		s.EnabledProfileIDs = next
		if s.ActiveProfileID == id {
			s.ActiveProfileID = next[0]
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if err := m.engine.Reload(); err != nil {
		_, _ = m.store.Update(func(s *config.Settings) error {
			s.ActiveProfileID = prev.ActiveProfileID
			s.EnabledProfileIDs = prev.EnabledProfileIDs
			return nil
		})
		return nil, "", err
	}
	return core.EffectiveEnabledProfileIDs(updated), updated.ActiveProfileID, nil
}

// SetPrefix updates the optional node name prefix used when a profile is merged as a secondary subscription.
func (m *Manager) SetPrefix(id, prefix string) error {
	prefix = strings.TrimSpace(prefix)
	_, err := m.store.Update(func(s *config.Settings) error {
		for i := range s.Profiles {
			if s.Profiles[i].ID == id {
				s.Profiles[i].Prefix = prefix
				return nil
			}
		}
		return fmt.Errorf("profile %q not found", id)
	})
	if err != nil {
		return err
	}
	if isProfileEnabled(m.store.Get(), id) {
		return m.engine.Reload()
	}
	return nil
}

// UpdateMeta updates a subscription's display name, optional node prefix, and (for remote profiles) URL.
func (m *Manager) UpdateMeta(id, name, prefix, subURL string) (config.ProfileMeta, error) {
	name = strings.TrimSpace(name)
	prefix = strings.TrimSpace(prefix)
	subURL = strings.TrimSpace(subURL)
	if name == "" {
		return config.ProfileMeta{}, fmt.Errorf("订阅名称不能为空")
	}

	var result config.ProfileMeta
	needReload := false
	_, err := m.store.Update(func(s *config.Settings) error {
		for i := range s.Profiles {
			if s.Profiles[i].ID == id {
				if s.Profiles[i].Prefix != prefix || s.Profiles[i].Name != name {
					needReload = true
				}
				s.Profiles[i].Name = name
				s.Profiles[i].Prefix = prefix
				if s.Profiles[i].Type == "remote" && subURL != "" {
					s.Profiles[i].URL = subURL
				}
				result = s.Profiles[i]
				return nil
			}
		}
		return fmt.Errorf("profile %q not found", id)
	})
	if err != nil {
		return config.ProfileMeta{}, err
	}
	if needReload && isProfileEnabled(m.store.Get(), id) {
		if err := m.engine.Reload(); err != nil {
			return result, err
		}
	}
	return result, nil
}
