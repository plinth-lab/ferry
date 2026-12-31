package connect

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"ferry/internal/config"
)

const PersonalGroupID = "personal"

// DeviceGroup represents either the system "我的设备" group or a custom collaboration group.
type DeviceGroup struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	IsPersonal       bool   `json:"is_personal"`
	InviteCode       string `json:"invite_code"`  // 6-digit group verification/join code
	InviteToken      string `json:"invite_token"` // QR join token
	ClipboardEnabled bool   `json:"clipboard_enabled"`
	AutoClipboard    bool   `json:"auto_clipboard"` // strictly allowed only on personal group
	AutoAcceptFiles  bool   `json:"auto_accept_files"`
	CreatedAt        int64  `json:"created_at"`
}

// GroupPublic is exposed to Desktop UI with computed member counts.
type GroupPublic struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	IsPersonal       bool   `json:"is_personal"`
	InviteCode       string `json:"invite_code"`
	InviteToken      string `json:"invite_token"`
	ClipboardEnabled bool   `json:"clipboard_enabled"`
	AutoClipboard    bool   `json:"auto_clipboard"`
	AutoAcceptFiles  bool   `json:"auto_accept_files"`
	DeviceCount      int    `json:"device_count"`
	OnlineCount      int    `json:"online_count"`
	CreatedAt        int64  `json:"created_at"`
}

func (m *Manager) ensureDefaultGroupLocked() bool {
	changed := false
	if m.groups == nil {
		m.groups = make(map[string]*DeviceGroup)
	}
	pg, ok := m.groups[PersonalGroupID]
	if !ok {
		pg = &DeviceGroup{
			ID:               PersonalGroupID,
			Name:             "我的设备",
			IsPersonal:       true,
			InviteCode:       m.pairPIN,
			InviteToken:      m.pairToken,
			ClipboardEnabled: false,
			AutoClipboard:    false,
			AutoAcceptFiles:  false,
			CreatedAt:        time.Now().Unix(),
		}
		m.groups[PersonalGroupID] = pg
		changed = true
	}
	pg.IsPersonal = true
	if strings.TrimSpace(pg.Name) == "" {
		pg.Name = "我的设备"
		changed = true
	}
	if len(pg.InviteCode) != 6 {
		pg.InviteCode = m.pairPIN
		if len(pg.InviteCode) != 6 {
			pg.InviteCode = randomPIN6()
		}
		changed = true
	}
	if len(pg.InviteToken) < 16 {
		pg.InviteToken = m.pairToken
		if len(pg.InviteToken) < 16 {
			pg.InviteToken = randomHex(12)
		}
		changed = true
	}
	// Keep legacy manager pairPIN/pairToken synchronized with personal group
	m.pairPIN = pg.InviteCode
	m.pairToken = pg.InviteToken

	// Normalize custom groups & migrate any legacy devices missing GroupID
	for _, g := range m.groups {
		if !g.IsPersonal {
			g.AutoClipboard = false // collaboration groups NEVER auto-watch host Cmd+C
		}
		if len(g.InviteCode) != 6 {
			g.InviteCode = randomPIN6()
			changed = true
		}
		if len(g.InviteToken) < 16 {
			g.InviteToken = randomHex(12)
			changed = true
		}
	}
	for _, d := range m.devices {
		if d.GroupID == "" || m.groups[d.GroupID] == nil {
			d.GroupID = PersonalGroupID
			changed = true
		}
	}
	return changed
}

func (m *Manager) findGroupByCredentialLocked(pin, token string) *DeviceGroup {
	pin = strings.TrimSpace(pin)
	token = strings.TrimSpace(token)
	for _, g := range m.groups {
		if token != "" && g.InviteToken == token {
			return g
		}
		if pin != "" && g.InviteCode == pin {
			return g
		}
	}
	return nil
}

// CreateGroup creates a new collaboration group with clipboard sharing OFF by default.
func (m *Manager) CreateGroup(name string) (DeviceGroup, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return DeviceGroup{}, errors.New("分组名称不能为空")
	}
	m.mu.Lock()
	for _, existing := range m.groups {
		if strings.EqualFold(existing.Name, name) {
			m.mu.Unlock()
			return DeviceGroup{}, errors.New("已存在同名分组")
		}
	}
	g := &DeviceGroup{
		ID:               "grp-" + randomHex(4),
		Name:             name,
		IsPersonal:       false,
		InviteCode:       randomPIN6(),
		InviteToken:      randomHex(12),
		ClipboardEnabled: false,
		AutoClipboard:    false,
		AutoAcceptFiles:  false,
		CreatedAt:        time.Now().Unix(),
	}
	m.groups[g.ID] = g
	m.saveStateLocked()
	cp := *g
	m.mu.Unlock()
	m.BroadcastStatus()
	return cp, nil
}

// UpdateGroup updates a group's name, clipboard sharing, auto-clipboard (personal only), or auto-accept files.
func (m *Manager) UpdateGroup(id string, name *string, clipEnabled *bool, autoClip *bool, autoAccept *bool, rotateCode bool) (DeviceGroup, error) {
	m.mu.Lock()
	g, ok := m.groups[id]
	if !ok {
		m.mu.Unlock()
		return DeviceGroup{}, errors.New("分组不存在")
	}
	if name != nil {
		trimmed := strings.TrimSpace(*name)
		if trimmed == "" {
			m.mu.Unlock()
			return DeviceGroup{}, errors.New("分组名称不能为空")
		}
		g.Name = trimmed
	}
	if clipEnabled != nil {
		g.ClipboardEnabled = *clipEnabled
		if !g.ClipboardEnabled {
			g.AutoClipboard = false
		}
	}
	if autoClip != nil {
		if !g.IsPersonal && *autoClip {
			m.mu.Unlock()
			return DeviceGroup{}, errors.New("仅「我的设备」分组支持自动监听系统剪切板，协作组仅允许手动发送")
		}
		g.AutoClipboard = *autoClip
		if g.AutoClipboard {
			g.ClipboardEnabled = true
		}
	}
	if autoAccept != nil {
		g.AutoAcceptFiles = *autoAccept
	}
	if rotateCode {
		g.InviteCode = randomPIN6()
		g.InviteToken = randomHex(12)
		if g.IsPersonal {
			m.pairPIN = g.InviteCode
			m.pairToken = g.InviteToken
		}
	}
	personalAutoClip := false
	if pg := m.groups[PersonalGroupID]; pg != nil {
		personalAutoClip = pg.ClipboardEnabled && pg.AutoClipboard
	}
	m.saveStateLocked()
	cp := *g
	m.mu.Unlock()

	// Sync settings.ConnectAutoClipboard & background clipboard watcher
	_, _ = m.store.Update(func(cfg *config.Settings) error {
		cfg.ConnectAutoClipboard = personalAutoClip
		return nil
	})
	_ = m.Sync()
	m.BroadcastStatus()
	return cp, nil
}

// DeleteGroup deletes a custom collaboration group and moves any members back or unpairs them.
func (m *Manager) DeleteGroup(id string) error {
	if id == PersonalGroupID {
		return errors.New("默认「我的设备」分组不可删除")
	}
	m.mu.Lock()
	if _, ok := m.groups[id]; !ok {
		m.mu.Unlock()
		return errors.New("分组不存在")
	}
	delete(m.groups, id)
	for devID, d := range m.devices {
		if d.GroupID == id {
			delete(m.tokenIndex, d.Token)
			delete(m.devices, devID)
		}
	}
	m.saveStateLocked()
	m.mu.Unlock()
	m.BroadcastStatus()
	return nil
}

// MoveDeviceToGroup reassigns an existing paired device into another group.
func (m *Manager) MoveDeviceToGroup(deviceID, groupID string) error {
	m.mu.Lock()
	dev, ok := m.devices[deviceID]
	if !ok {
		m.mu.Unlock()
		return errors.New("设备不存在")
	}
	if _, ok := m.groups[groupID]; !ok {
		m.mu.Unlock()
		return errors.New("目标分组不存在")
	}
	dev.GroupID = groupID
	m.saveStateLocked()
	m.mu.Unlock()
	m.BroadcastStatus()
	return nil
}

// AuthorizeNearbyPeer verifies a nearby peer's 6-digit code over LAN and adds it into targetGroupID.
// Once verified, we store the remote peer token for outbound group transfers & clipboard sharing.
func (m *Manager) AuthorizeNearbyPeer(peerIP string, peerPort int, peerID, peerName, peerPlatform, peerPIN, targetGroupID string) (*Device, error) {
	peerIP = strings.TrimSpace(peerIP)
	peerPIN = strings.TrimSpace(peerPIN)
	if peerIP == "" || peerPort <= 0 || peerPort > 65535 {
		return nil, errors.New("附近设备地址无效")
	}
	if peerPIN == "" {
		return nil, errors.New("请输入对方设备显示的 6 位验证码")
	}
	if targetGroupID == "" {
		targetGroupID = PersonalGroupID
	}

	m.mu.RLock()
	if _, ok := m.groups[targetGroupID]; !ok {
		m.mu.RUnlock()
		return nil, errors.New("目标分组不存在")
	}
	selfID := m.selfID
	m.mu.RUnlock()

	st := m.store.Get()
	selfName := m.effectiveDeviceName(st)

	// Handshake with remote peer's /m/api/pair using their 6-digit verification code
	reqPayload, _ := json.Marshal(map[string]any{
		"pin":         peerPIN,
		"name":        selfName,
		"fingerprint": selfID,
		"platform":    currentPlatformLabel(),
		"port":        st.ConnectPort,
	})
	url := fmt.Sprintf("http://%s:%d/m/api/pair", peerIP, peerPort)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(reqPayload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "FerryDesktop/0.2.0 ("+currentPlatformLabel()+")")

	cli := &http.Client{Timeout: 8 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 %s 失败: %w", peerIP, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errObj struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &errObj)
		if errObj.Error != "" {
			return nil, errors.New(errObj.Error)
		}
		return nil, fmt.Errorf("对方验证码校验失败 (HTTP %d)", resp.StatusCode)
	}
	var pairResp struct {
		DeviceToken string `json:"device_token"`
		HostName    string `json:"host_name"`
		HostID      string `json:"host_id"`
	}
	_ = json.Unmarshal(raw, &pairResp)

	finalName := strings.TrimSpace(pairResp.HostName)
	if finalName == "" {
		finalName = strings.TrimSpace(peerName)
	}
	if finalName == "" {
		finalName = peerIP
	}
	fp := strings.TrimSpace(pairResp.HostID)
	if fp == "" {
		fp = strings.TrimSpace(peerID)
	}
	plat := strings.TrimSpace(peerPlatform)
	if plat == "" {
		plat = "Desktop"
	}

	now := time.Now().Unix()
	m.mu.Lock()
	var dev *Device
	for _, existing := range m.devices {
		sameFP := fp != "" && existing.Fingerprint != "" && existing.Fingerprint == fp
		sameAddr := existing.IP == peerIP && existing.Platform == plat
		if sameFP || sameAddr {
			dev = existing
			break
		}
	}
	if dev == nil {
		dev = &Device{
			ID:          "dev-" + randomHex(5),
			Fingerprint: fp,
			Name:        finalName,
			Platform:    plat,
			IP:          peerIP,
			Port:        peerPort,
			GroupID:     targetGroupID,
			Token:       randomHex(16),
			RemoteToken: pairResp.DeviceToken,
			PairedAt:    now,
			LastSeen:    now,
			Online:      true,
		}
		m.devices[dev.ID] = dev
		m.tokenIndex[dev.Token] = dev.ID
	} else {
		dev.Name = finalName
		if fp != "" {
			dev.Fingerprint = fp
		}
		dev.IP = peerIP
		dev.Port = peerPort
		dev.GroupID = targetGroupID
		if pairResp.DeviceToken != "" {
			dev.RemoteToken = pairResp.DeviceToken
		}
		dev.LastSeen = now
		dev.Online = true
	}
	m.saveStateLocked()
	cp := *dev
	m.mu.Unlock()
	m.BroadcastStatus()
	return &cp, nil
}

func (m *Manager) listGroupsLocked(now int64) []GroupPublic {
	out := make([]GroupPublic, 0, len(m.groups))
	for _, g := range m.groups {
		dc, oc := 0, 0
		for _, d := range m.devices {
			if d.GroupID == g.ID {
				dc++
				if m.activeStreams[d.ID] > 0 || (now-d.LastSeen <= onlineWindowSec) {
					oc++
				}
			}
		}
		out = append(out, GroupPublic{
			ID:               g.ID,
			Name:             g.Name,
			IsPersonal:       g.IsPersonal,
			InviteCode:       g.InviteCode,
			InviteToken:      g.InviteToken,
			ClipboardEnabled: g.ClipboardEnabled,
			AutoClipboard:    g.AutoClipboard,
			AutoAcceptFiles:  g.AutoAcceptFiles,
			DeviceCount:      dc,
			OnlineCount:      oc,
			CreatedAt:        g.CreatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsPersonal != out[j].IsPersonal {
			return out[i].IsPersonal
		}
		return out[i].CreatedAt < out[j].CreatedAt
	})
	return out
}
