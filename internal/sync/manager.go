package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"ferry/internal/config"
)

// Reloader triggers hot-reloading of the proxy engine when sync modifies local config.
type Reloader interface {
	Reload() error
}

// Manager orchestrates Unified (auto 3-way merge) and Isolated (device backup + manual version pull) cloud sync.
type Manager struct {
	mu       sync.Mutex
	store    *config.Store
	reloader  Reloader
	onApplied func()
	platform  string
	sources  []RemoteSource
}

func NewManager(store *config.Store, reloader Reloader, platform string) *Manager {
	if strings.TrimSpace(platform) == "" {
		platform = runtime.GOOS
	}
	return &Manager{
		store:    store,
		reloader: reloader,
		platform: platform,
	}
}

// SetOnApplied registers a callback triggered after remote sync or restore mutates local data (e.g., to reload Connect Pinboards).
func (m *Manager) SetOnApplied(fn func()) {
	m.mu.Lock()
	m.onApplied = fn
	m.mu.Unlock()
}

func (m *Manager) notifyAppliedLocked() {
	if m.onApplied != nil {
		m.onApplied()
	}
}

func (m *Manager) baseSnapshotPath() string {
	return filepath.Join(m.store.SyncDir(), "base.json")
}

func (m *Manager) loadBaseSnapshot() *ConfigSnapshot {
	raw, err := os.ReadFile(m.baseSnapshotPath())
	if err != nil {
		return nil
	}
	var snap ConfigSnapshot
	if json.Unmarshal(raw, &snap) != nil {
		return nil
	}
	return &snap
}

func (m *Manager) saveBaseSnapshot(snap ConfigSnapshot) {
	_ = os.MkdirAll(m.store.SyncDir(), 0o755)
	if raw, err := json.Marshal(snap); err == nil {
		_ = os.WriteFile(m.baseSnapshotPath(), raw, 0o600)
	}
}

// Status returns current SyncConfig (with secret fields masked optionally via view), cached sources, and local backups.
type StatusSnapshot struct {
	Config  config.SyncConfig `json:"config"`
	Sources []RemoteSource    `json:"sources"`
	Backups []BackupInfo      `json:"backups"`
}

func (m *Manager) Status() StatusSnapshot {
	m.mu.Lock()
	srcs := append([]RemoteSource(nil), m.sources...)
	m.mu.Unlock()
	cfg := m.store.Get().Sync
	return StatusSnapshot{
		Config:  cfg,
		Sources: srcs,
		Backups: ListBackups(m.store),
	}
}

// UpdateConfig persists device-local sync settings.
func (m *Manager) UpdateConfig(next config.SyncConfig) (config.SyncConfig, error) {
	var saved config.SyncConfig
	_, err := m.store.Update(func(s *config.Settings) error {
		cur := s.Sync
		if next.DeviceID == "" {
			next.DeviceID = cur.DeviceID
		}
		if next.DeviceName == "" {
			next.DeviceName = cur.DeviceName
			if next.DeviceName == "" {
				host, _ := os.Hostname()
				next.DeviceName = host
			}
		}
		if next.LastSyncRev == 0 {
			next.LastSyncRev = cur.LastSyncRev
		}
		if next.LastSyncAt == 0 {
			next.LastSyncAt = cur.LastSyncAt
		}
		s.Sync = next
		saved = s.Sync
		return nil
	})
	return saved, err
}

func (m *Manager) providerAndCfg() (Provider, config.SyncConfig, error) {
	cfg := m.store.Get().Sync
	if strings.TrimSpace(cfg.Passphrase) == "" {
		return nil, cfg, errors.New("请先设置端到端加密口令（用于本地加密配置）")
	}
	p, err := NewProvider(cfg)
	if err != nil {
		return nil, cfg, err
	}
	return p, cfg, nil
}

// TestConnection verifies remote provider reachability and credentials.
func (m *Manager) TestConnection(ctx context.Context) error {
	cfg := m.store.Get().Sync
	p, err := NewProvider(cfg)
	if err != nil {
		return err
	}
	return p.Test(ctx)
}

// SyncNow runs one sync cycle according to Mode ("unified" or "isolated").
func (m *Manager) SyncNow(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	p, cfg, err := m.providerAndCfg()
	if err != nil {
		m.recordError(err)
		return "", err
	}

	if cfg.DeviceName == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "Ferry Device"
		}
		cfg.DeviceName = host
	}

	localSnap := CaptureSnapshot(m.store)
	localSnap.DeviceID = cfg.DeviceID
	localSnap.DeviceName = cfg.DeviceName

	if cfg.Mode == "unified" {
		summary, err := m.syncUnifiedLocked(ctx, p, cfg, localSnap)
		if err != nil {
			m.recordError(err)
			return "", err
		}
		_, _ = m.refreshSourcesLocked(ctx, p, cfg)
		return summary, nil
	}

	// ISOLATED MODE: upload self device snapshot + refresh all remote versions, NEVER overwrite local!
	nextRev := cfg.LastSyncRev + 1
	if err := m.uploadDeviceSnapshot(ctx, p, cfg, localSnap, nextRev, fmt.Sprintf("备份 %d 订阅 · %d 规则 · %d 自定义组", len(localSnap.Profiles), len(localSnap.CustomRoutes), len(localSnap.CustomGroups))); err != nil {
		m.recordError(err)
		return "", err
	}
	m.recordSuccess(nextRev)
	sources, err := m.refreshSourcesLocked(ctx, p, cfg)
	if err != nil {
		return fmt.Sprintf("已加密备份本机配置 (v%d)", nextRev), nil
	}
	return fmt.Sprintf("隔离模式已备份本机 (v%d)，发现 %d 个远端版本来源", nextRev, len(sources)), nil
}

func (m *Manager) syncUnifiedLocked(ctx context.Context, p Provider, cfg config.SyncConfig, localSnap ConfigSnapshot) (string, error) {
	var manifest SharedManifest
	var remoteSnap *ConfigSnapshot

	if mRaw, err := p.Get(ctx, "shared/manifest.json"); err == nil {
		_ = json.Unmarshal(mRaw, &manifest)
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}

	if sRaw, err := p.Get(ctx, "shared/snapshot.enc"); err == nil {
		plain, derr := DecryptPayload(sRaw, cfg.Passphrase)
		if derr != nil {
			return "", derr
		}
		var rs ConfigSnapshot
		if err := json.Unmarshal(plain, &rs); err != nil {
			return "", fmt.Errorf("解析远端配置快照失败: %w", err)
		}
		remoteSnap = &rs
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}

	merged := localSnap
	appliedRemote := false
	if remoteSnap != nil {
		base := m.loadBaseSnapshot()
		merged = ThreeWayMerge(base, localSnap, *remoteSnap)
		_, _ = SavePreSyncBackup(m.store)
		if err := ApplySnapshot(m.store, merged, "overwrite"); err != nil {
			return "", err
		}
		appliedRemote = true
	}

	nextRev := manifest.Rev + 1
	if nextRev <= cfg.LastSyncRev {
		nextRev = cfg.LastSyncRev + 1
	}

	mergedJSON, err := json.Marshal(merged)
	if err != nil {
		return "", err
	}
	enc, err := EncryptPayload(mergedJSON, cfg.Passphrase)
	if err != nil {
		return "", err
	}
	if err := p.Put(ctx, "shared/snapshot.enc", enc); err != nil {
		return "", err
	}

	summary := fmt.Sprintf("%d 订阅 · %d 规则 · %d 自定义组", len(merged.Profiles), len(merged.CustomRoutes), len(merged.CustomGroups))
	if len(merged.Pinboards) > 0 || len(merged.PinnedItems) > 0 {
		summary += fmt.Sprintf(" · %d 片段组(%d条)", len(merged.Pinboards), len(merged.PinnedItems))
	}
	ev := SyncEvent{
		Rev:        nextRev,
		Timestamp:  time.Now().Unix(),
		DeviceID:   cfg.DeviceID,
		DeviceName: cfg.DeviceName,
		Summary:    summary,
		Profiles:   len(merged.Profiles),
		Rules:      len(merged.CustomRoutes),
		Groups:     len(merged.CustomGroups),
		Pinboards:  len(merged.Pinboards),
		Pinned:     len(merged.PinnedItems),
	}
	events := append([]SyncEvent{ev}, manifest.Events...)
	if len(events) > 25 {
		events = events[:25]
	}
	manifest = SharedManifest{
		Rev:         nextRev,
		UpdatedAt:   ev.Timestamp,
		UpdatedByID: cfg.DeviceID,
		UpdatedBy:   cfg.DeviceName,
		Profiles:    len(merged.Profiles),
		Rules:       len(merged.CustomRoutes),
		Groups:      len(merged.CustomGroups),
		Pinboards:   len(merged.Pinboards),
		Pinned:      len(merged.PinnedItems),
		Events:      events,
	}
	manBytes, _ := json.MarshalIndent(manifest, "", "  ")
	if err := p.Put(ctx, "shared/manifest.json", manBytes); err != nil {
		return "", err
	}

	// Also refresh self device record so isolated devices can inspect this machine too
	_ = m.uploadDeviceSnapshot(ctx, p, cfg, merged, nextRev, "统一池已同步: "+summary)
	m.saveBaseSnapshot(merged)
	m.recordSuccess(nextRev)

	if appliedRemote {
		m.notifyAppliedLocked()
		if m.reloader != nil {
			_ = m.reloader.Reload()
		}
	}
	return fmt.Sprintf("统一模式已同步至 v%d（%s）", nextRev, summary), nil
}

func (m *Manager) uploadDeviceSnapshot(ctx context.Context, p Provider, cfg config.SyncConfig, snap ConfigSnapshot, rev int64, summary string) error {
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	enc, err := EncryptPayload(raw, cfg.Passphrase)
	if err != nil {
		return err
	}
	prefix := "devices/" + cfg.DeviceID
	if err := p.Put(ctx, prefix+"/snapshot.enc", enc); err != nil {
		return err
	}
	meta := DeviceMeta{
		DeviceID:   cfg.DeviceID,
		DeviceName: cfg.DeviceName,
		Platform:   m.platform,
		Mode:       cfg.Mode,
		Rev:        rev,
		UpdatedAt:  time.Now().Unix(),
		Profiles:   len(snap.Profiles),
		Rules:      len(snap.CustomRoutes),
		Groups:     len(snap.CustomGroups),
		Pinboards:  len(snap.Pinboards),
		Pinned:     len(snap.PinnedItems),
		Summary:    summary,
	}
	metaBytes, _ := json.MarshalIndent(meta, "", "  ")
	return p.Put(ctx, prefix+"/meta.json", metaBytes)
}

// ListSources fetches the Unified pool manifest + every remote device's version metadata.
func (m *Manager) ListSources(ctx context.Context) ([]RemoteSource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, cfg, err := m.providerAndCfg()
	if err != nil {
		return nil, err
	}
	return m.refreshSourcesLocked(ctx, p, cfg)
}

func (m *Manager) refreshSourcesLocked(ctx context.Context, p Provider, cfg config.SyncConfig) ([]RemoteSource, error) {
	var sources []RemoteSource

	if mRaw, err := p.Get(ctx, "shared/manifest.json"); err == nil {
		var man SharedManifest
		if json.Unmarshal(mRaw, &man) == nil && man.Rev > 0 {
			sources = append(sources, RemoteSource{
				SourceID:  "shared",
				Kind:      "unified",
				Name:      "统一配置池（最新）",
				Mode:      "unified",
				Rev:       man.Rev,
				UpdatedAt: man.UpdatedAt,
				Profiles:  man.Profiles,
				Rules:     man.Rules,
				Groups:    man.Groups,
				Summary:   fmt.Sprintf("最近由 %s 更新 · %d 订阅 / %d 规则", man.UpdatedBy, man.Profiles, man.Rules),
				Events:    man.Events,
			})
		}
	}

	keys, err := p.List(ctx, "devices")
	if err == nil {
		devIDs := map[string]bool{}
		for _, k := range keys {
			rel := strings.TrimPrefix(strings.Trim(k, "/"), "devices/")
			parts := strings.Split(rel, "/")
			if len(parts) > 0 && parts[0] != "" {
				devIDs[parts[0]] = true
			}
		}
		var devList []RemoteSource
		for id := range devIDs {
			raw, err := p.Get(ctx, "devices/"+id+"/meta.json")
			if err != nil {
				continue
			}
			var dm DeviceMeta
			if json.Unmarshal(raw, &dm) != nil {
				continue
			}
			devList = append(devList, RemoteSource{
				SourceID:  dm.DeviceID,
				Kind:      "device",
				Name:      dm.DeviceName,
				Platform:  dm.Platform,
				Mode:      dm.Mode,
				IsSelf:    dm.DeviceID == cfg.DeviceID,
				Rev:       dm.Rev,
				UpdatedAt: dm.UpdatedAt,
				Profiles:  dm.Profiles,
				Rules:     dm.Rules,
				Groups:    dm.Groups,
				Summary:   dm.Summary,
			})
		}
		sort.Slice(devList, func(i, j int) bool { return devList[i].UpdatedAt > devList[j].UpdatedAt })
		sources = append(sources, devList...)
	}

	m.sources = sources
	return sources, nil
}

func (m *Manager) fetchRemoteSnapshot(ctx context.Context, p Provider, passphrase, sourceID string) (ConfigSnapshot, string, error) {
	key := "devices/" + strings.TrimSpace(sourceID) + "/snapshot.enc"
	name := sourceID
	if sourceID == "shared" || sourceID == "" {
		key = "shared/snapshot.enc"
		name = "统一配置池"
	}
	raw, err := p.Get(ctx, key)
	if err != nil {
		return ConfigSnapshot{}, name, err
	}
	plain, err := DecryptPayload(raw, passphrase)
	if err != nil {
		return ConfigSnapshot{}, name, err
	}
	var snap ConfigSnapshot
	if err := json.Unmarshal(plain, &snap); err != nil {
		return ConfigSnapshot{}, name, fmt.Errorf("解析远端快照失败: %w", err)
	}
	if snap.DeviceName != "" && sourceID != "shared" {
		name = snap.DeviceName
	}
	return snap, name, nil
}

// PreviewPull downloads and decrypts a chosen source ("shared" or device_id) and returns diff counts vs local.
func (m *Manager) PreviewPull(ctx context.Context, sourceID string) (PullPreview, error) {
	p, cfg, err := m.providerAndCfg()
	if err != nil {
		return PullPreview{}, err
	}
	remote, name, err := m.fetchRemoteSnapshot(ctx, p, cfg.Passphrase, sourceID)
	if err != nil {
		return PullPreview{}, err
	}
	local := CaptureSnapshot(m.store)
	return ComputeDiffPreview(sourceID, name, local, remote), nil
}

// PullApply creates an automatic pre-sync local backup and applies the selected remote source with chosen strategy.
func (m *Manager) PullApply(ctx context.Context, sourceID, strategy string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	p, cfg, err := m.providerAndCfg()
	if err != nil {
		return "", err
	}
	remote, name, err := m.fetchRemoteSnapshot(ctx, p, cfg.Passphrase, sourceID)
	if err != nil {
		return "", err
	}
	backupName, _ := SavePreSyncBackup(m.store)
	if err := ApplySnapshot(m.store, remote, strategy); err != nil {
		return "", err
	}
	if sourceID == "shared" {
		m.saveBaseSnapshot(CaptureSnapshot(m.store))
	}
	m.notifyAppliedLocked()
	if m.reloader != nil {
		_ = m.reloader.Reload()
	}
	label := map[string]string{
		"merge":         "智能合并",
		"overwrite":     "完全覆盖",
		"profiles_only": "仅拉取订阅",
		"rules_only":     "仅拉取规则与组",
		"pinboards_only": "仅拉取固定片段组",
	}[strategy]
	if label == "" {
		label = "智能合并"
	}
	return fmt.Sprintf("已从「%s」%s（已自动留存本地备份 %s）", name, label, backupName), nil
}

// RestoreBackup rolls back local config from a pre-sync safety backup file.
func (m *Manager) RestoreBackup(fileName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	clean := filepath.Base(strings.TrimSpace(fileName))
	raw, err := os.ReadFile(filepath.Join(m.store.BackupsDir(), clean))
	if err != nil {
		return err
	}
	var snap ConfigSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return fmt.Errorf("解析备份文件失败: %w", err)
	}
	if err := ApplySnapshot(m.store, snap, "overwrite"); err != nil {
		return err
	}
	m.notifyAppliedLocked()
	if m.reloader != nil {
		_ = m.reloader.Reload()
	}
	return nil
}

func (m *Manager) recordSuccess(rev int64) {
	_, _ = m.store.Update(func(s *config.Settings) error {
		s.Sync.LastSyncRev = rev
		s.Sync.LastSyncAt = time.Now().Unix()
		s.Sync.LastSyncError = ""
		return nil
	})
}

func (m *Manager) recordError(err error) {
	_, _ = m.store.Update(func(s *config.Settings) error {
		s.Sync.LastSyncError = err.Error()
		return nil
	})
}
