package connect

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxQuickHistoryItems = 200
	maxQuickImageBytes   = 12 * 1024 * 1024 // 12 MiB per clipboard image
)

var validPinboardColors = map[string]bool{
	"red": true, "orange": true, "yellow": true, "green": true,
	"blue": true, "purple": true, "pink": true, "gray": true,
}

// Pinboard represents a Paste-style colored fixed snippet group (e.g., 命令行, 本地配置, AI规则).
type Pinboard struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Color         string `json:"color"`
	Order         int    `json:"order"`
	SharedGroupID string `json:"shared_group_id,omitempty"`
	CreatedAt     int64  `json:"created_at"`
}

// QuickClipItem represents a card in either the live clipboard history or a colored Pinboard.
type QuickClipItem struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"` // "text" | "link" | "image" | "file"
	Title          string `json:"title,omitempty"`
	Text           string `json:"text,omitempty"`
	OCRText        string `json:"ocr_text,omitempty"`
	CharCount      int    `json:"char_count,omitempty"`
	ImageID        string `json:"image_id,omitempty"`
	Width          int    `json:"width,omitempty"`
	Height         int    `json:"height,omitempty"`
	FileName       string `json:"file_name,omitempty"`
	FilePath       string `json:"file_path,omitempty"`
	FileSize       int64  `json:"file_size,omitempty"`
	SourceApp      string `json:"source_app,omitempty"`
	SourceBundleID string `json:"source_bundle_id,omitempty"`
	SourceIconID   string `json:"source_icon_id,omitempty"`
	SourceDevice   string `json:"source_device,omitempty"`
	GroupID        string `json:"group_id,omitempty"`
	PinboardID     string `json:"pinboard_id,omitempty"`
	ContentHash    string `json:"content_hash,omitempty"`
	CreatedAt      int64  `json:"created_at"` // UnixMilli
}

// IngestQuickClipReq is posted by the native macOS/Windows clipboard observer or UI.
type IngestQuickClipReq struct {
	Kind           string `json:"kind,omitempty"`
	Title          string `json:"title,omitempty"`
	Text           string `json:"text,omitempty"`
	OCRText        string `json:"ocr_text,omitempty"`
	ImageBase64    string `json:"image_base64,omitempty"`
	Width          int    `json:"width,omitempty"`
	Height         int    `json:"height,omitempty"`
	FileName       string `json:"file_name,omitempty"`
	FilePath       string `json:"file_path,omitempty"`
	FileSize       int64  `json:"file_size,omitempty"`
	SourceApp      string `json:"source_app,omitempty"`
	SourceBundleID string `json:"source_bundle_id,omitempty"`
	SourceIconB64  string `json:"source_icon_b64,omitempty"`
	SourceDevice   string `json:"source_device,omitempty"`
	GroupID        string `json:"group_id,omitempty"`
	PinboardID     string `json:"pinboard_id,omitempty"`
}

// QuickPanelSourceApp summarizes an app/device filter pill in the search bar.
type QuickPanelSourceApp struct {
	Name   string `json:"name"`
	IconID string `json:"icon_id,omitempty"`
	Count  int    `json:"count"`
}

// QuickPanelSnapshot is returned by GET /api/connect/quick/state.
type QuickPanelSnapshot struct {
	Boards     []Pinboard            `json:"boards"`
	History    []QuickClipItem       `json:"history"`
	Pinned     []QuickClipItem       `json:"pinned"`
	SourceApps []QuickPanelSourceApp `json:"source_apps"`
}

type persistedQuickState struct {
	Boards  []Pinboard      `json:"boards"`
	History []QuickClipItem `json:"history"`
	Pinned  []QuickClipItem `json:"pinned"`
}

func (m *Manager) quickStatePath() string {
	return filepath.Join(m.stateDir, "quickpanel.json")
}

func (m *Manager) quickImagesDir() string {
	return filepath.Join(m.stateDir, "clip_images")
}

func (m *Manager) appIconsDir() string {
	return filepath.Join(m.stateDir, "app_icons")
}

func (m *Manager) loadQuickStateLocked() {
	_ = os.MkdirAll(m.quickImagesDir(), 0o700)
	_ = os.MkdirAll(m.appIconsDir(), 0o700)
	chownToOwner(m.quickImagesDir(), m.owner)
	chownToOwner(m.appIconsDir(), m.owner)

	raw, err := os.ReadFile(m.quickStatePath())
	if err != nil {
		return
	}
	var qs persistedQuickState
	if json.Unmarshal(raw, &qs) != nil {
		return
	}
	m.pinboards = qs.Boards
	m.quickHistory = qs.History
	m.quickPinned = qs.Pinned
	if len(m.quickHistory) > maxQuickHistoryItems {
		m.quickHistory = m.quickHistory[:maxQuickHistoryItems]
	}
	m.backfillQuickImagesToPersonalLocked()
}

func (m *Manager) backfillQuickImagesToPersonalLocked() {
	existingImg := make(map[string]bool)
	for _, msg := range m.messages {
		if msg.Kind == "image" && msg.ImageID != "" {
			existingImg[msg.ImageID] = true
		}
	}
	if len(existingImg) > 0 {
		return
	}
	hostName := m.effectiveDeviceName(m.store.Get())
	added := false
	for i := len(m.quickHistory) - 1; i >= 0; i-- {
		it := m.quickHistory[i]
		if it.Kind != "image" || it.ImageID == "" || existingImg[it.ImageID] {
			continue
		}
		if _, err := os.Stat(filepath.Join(m.quickImagesDir(), filepath.Base(it.ImageID)+".png")); err != nil {
			continue
		}
		sender := hostName
		if it.SourceDevice != "" {
			sender = it.SourceDevice
		}
		m.messages = append(m.messages, ChatMessage{
			ID:         "msg-" + it.ID,
			GroupID:    PersonalGroupID,
			Kind:       "image",
			SenderID:   "host",
			SenderName: sender,
			CreatedAt:  it.CreatedAt,
			ImageID:    it.ImageID,
			Width:      it.Width,
			Height:     it.Height,
			OCRText:    it.OCRText,
		})
		existingImg[it.ImageID] = true
		added = true
	}
	if added {
		sort.Slice(m.messages, func(i, j int) bool {
			return m.messages[i].CreatedAt > m.messages[j].CreatedAt
		})
		if len(m.messages) > maxChatMessages {
			m.messages = m.messages[:maxChatMessages]
		}
		m.saveStateLocked()
	}
}

func (m *Manager) saveQuickStateLocked() {
	qs := persistedQuickState{
		Boards:  m.pinboards,
		History: m.quickHistory,
		Pinned:  m.quickPinned,
	}
	if qs.Boards == nil {
		qs.Boards = []Pinboard{}
	}
	if qs.History == nil {
		qs.History = []QuickClipItem{}
	}
	if qs.Pinned == nil {
		qs.Pinned = []QuickClipItem{}
	}
	raw, err := json.MarshalIndent(qs, "", "  ")
	if err != nil {
		return
	}
	tmp := m.quickStatePath() + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		chownToOwner(tmp, m.owner)
		_ = os.Rename(tmp, m.quickStatePath())
		chownToOwner(m.quickStatePath(), m.owner)
	}
}

func detectClipKind(explicitKind, text string) string {
	k := strings.ToLower(strings.TrimSpace(explicitKind))
	if k == "image" || k == "file" || k == "link" || k == "text" {
		return k
	}
	trimmed := strings.TrimSpace(text)
	if !strings.ContainsAny(trimmed, " \t\r\n") && (strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://")) {
		if u, err := url.Parse(trimmed); err == nil && u.Host != "" {
			return "link"
		}
	}
	return "text"
}

func (m *Manager) cacheAppIconLocked(bundleID, appName, iconB64 string) string {
	key := strings.TrimSpace(bundleID)
	if key == "" {
		key = strings.TrimSpace(appName)
	}
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	iconID := hex.EncodeToString(sum[:8])
	iconPath := filepath.Join(m.appIconsDir(), iconID+".png")
	if _, err := os.Stat(iconPath); err == nil {
		return iconID
	}
	if strings.TrimSpace(iconB64) == "" {
		return ""
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(iconB64))
	if err != nil || len(data) == 0 || len(data) > 512*1024 {
		return ""
	}
	_ = os.MkdirAll(m.appIconsDir(), 0o700)
	if os.WriteFile(iconPath, data, 0o600) == nil {
		chownToOwner(iconPath, m.owner)
		return iconID
	}
	return ""
}

// QuickPanelState returns pinboards, live history, pinned items, and source app counts.
func (m *Manager) QuickPanelState() QuickPanelSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	boards := make([]Pinboard, len(m.pinboards))
	copy(boards, m.pinboards)
	sort.Slice(boards, func(i, j int) bool {
		if boards[i].Order != boards[j].Order {
			return boards[i].Order < boards[j].Order
		}
		return boards[i].CreatedAt < boards[j].CreatedAt
	})

	hist := make([]QuickClipItem, len(m.quickHistory))
	copy(hist, m.quickHistory)

	pinned := make([]QuickClipItem, len(m.quickPinned))
	copy(pinned, m.quickPinned)

	appMap := make(map[string]*QuickPanelSourceApp)
	for _, it := range hist {
		name := strings.TrimSpace(it.SourceApp)
		if name == "" {
			name = strings.TrimSpace(it.SourceDevice)
		}
		if name == "" {
			continue
		}
		entry, ok := appMap[name]
		if !ok {
			entry = &QuickPanelSourceApp{Name: name, IconID: it.SourceIconID}
			appMap[name] = entry
		}
		if entry.IconID == "" && it.SourceIconID != "" {
			entry.IconID = it.SourceIconID
		}
		entry.Count++
	}
	apps := make([]QuickPanelSourceApp, 0, len(appMap))
	for _, v := range appMap {
		apps = append(apps, *v)
	}
	sort.Slice(apps, func(i, j int) bool {
		if apps[i].Count != apps[j].Count {
			return apps[i].Count > apps[j].Count
		}
		return apps[i].Name < apps[j].Name
	})

	return QuickPanelSnapshot{
		Boards:     boards,
		History:    hist,
		Pinned:     pinned,
		SourceApps: apps,
	}
}

// IngestQuickClip adds a clipboard capture (text/link/image/file) into live history or a Pinboard.
func (m *Manager) IngestQuickClip(req IngestQuickClipReq) (QuickClipItem, error) {
	kind := detectClipKind(req.Kind, req.Text)
	var imgBytes []byte
	var contentHash string

	switch kind {
	case "image":
		b64 := strings.TrimSpace(req.ImageBase64)
		if idx := strings.Index(b64, ","); idx > 0 && strings.HasPrefix(b64, "data:") {
			b64 = b64[idx+1:]
		}
		if b64 == "" {
			return QuickClipItem{}, errors.New("图片数据为空")
		}
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(raw) == 0 {
			return QuickClipItem{}, errors.New("图片解码失败")
		}
		if len(raw) > maxQuickImageBytes {
			return QuickClipItem{}, errors.New("图片超过 12MB 限制")
		}
		imgBytes = raw
		sum := sha256.Sum256(raw)
		contentHash = "img:" + hex.EncodeToString(sum[:12])
	case "file":
		if strings.TrimSpace(req.FileName) == "" && strings.TrimSpace(req.FilePath) == "" {
			return QuickClipItem{}, errors.New("文件信息为空")
		}
		if req.FileName == "" {
			req.FileName = filepath.Base(req.FilePath)
		}
		contentHash = "file:" + hashText(req.FilePath + "|" + req.FileName)
	default:
		if len(req.Text) == 0 {
			return QuickClipItem{}, errors.New("文本内容为空")
		}
		if len(req.Text) > maxClipboardBytes {
			return QuickClipItem{}, errors.New("文本超过 512KB 限制")
		}
		contentHash = "txt:" + hashText(req.Text)
	}

	now := time.Now().UnixMilli()
	m.mu.Lock()
	iconID := m.cacheAppIconLocked(req.SourceBundleID, req.SourceApp, req.SourceIconB64)

	// If targeting a Pinboard directly
	if pid := strings.TrimSpace(req.PinboardID); pid != "" {
		foundBoard := false
		for _, b := range m.pinboards {
			if b.ID == pid {
				foundBoard = true
				break
			}
		}
		if !foundBoard {
			m.mu.Unlock()
			return QuickClipItem{}, errors.New("目标固定分组不存在")
		}
		item := QuickClipItem{
			ID:             "qpin-" + randomHex(5),
			Kind:           kind,
			Title:          strings.TrimSpace(req.Title),
			Text:           req.Text,
			OCRText:        truncateOCR(req.OCRText),
			CharCount:      utf8.RuneCountInString(req.Text),
			Width:          req.Width,
			Height:         req.Height,
			FileName:       req.FileName,
			FilePath:       req.FilePath,
			FileSize:       req.FileSize,
			SourceApp:      strings.TrimSpace(req.SourceApp),
			SourceBundleID: strings.TrimSpace(req.SourceBundleID),
			SourceIconID:   iconID,
			SourceDevice:   strings.TrimSpace(req.SourceDevice),
			PinboardID:     pid,
			ContentHash:    contentHash,
			CreatedAt:      now,
		}
		if len(imgBytes) > 0 {
			imgID := "qimg-" + randomHex(6)
			_ = os.MkdirAll(m.quickImagesDir(), 0o700)
			dst := filepath.Join(m.quickImagesDir(), imgID+".png")
			if os.WriteFile(dst, imgBytes, 0o600) == nil {
				chownToOwner(dst, m.owner)
				item.ImageID = imgID
			}
		}
		m.quickPinned = append([]QuickClipItem{item}, m.quickPinned...)
		m.saveQuickStateLocked()
		m.mu.Unlock()
		m.publish(Event{Type: "quick_updated", Payload: item})
		return item, nil
	}

	// Deduplicate against recent live history (bump existing item to front!)
	for i, existing := range m.quickHistory {
		if existing.ContentHash != "" && existing.ContentHash == contentHash {
			updated := existing
			updated.CreatedAt = now
			if req.SourceApp != "" {
				updated.SourceApp = strings.TrimSpace(req.SourceApp)
			}
			if iconID != "" {
				updated.SourceIconID = iconID
			}
			if updated.OCRText == "" && strings.TrimSpace(req.OCRText) != "" {
				updated.OCRText = truncateOCR(req.OCRText)
			}
			if req.SourceApp != "" || req.SourceBundleID != "" {
				m.desktopObserverUntil = time.Now().Add(45 * time.Second)
			}
			m.quickHistory = append(m.quickHistory[:i], m.quickHistory[i+1:]...)
			m.quickHistory = append([]QuickClipItem{updated}, m.quickHistory...)
			var dupClip *ClipboardItem
			var dupMsg *ChatMessage
			if (updated.Kind == "text" || updated.Kind == "link") && updated.Text != "" && updated.GroupID == "" {
				if pg := m.groups[PersonalGroupID]; pg != nil && pg.ClipboardEnabled && pg.AutoClipboard {
					h := hashText(updated.Text)
					if h != m.lastClipHash {
						m.lastClipHash = h
						senderName := m.effectiveDeviceName(m.store.Get())
						ci := ClipboardItem{
							ID:             "clip-" + randomHex(5),
							GroupID:        PersonalGroupID,
							Content:        updated.Text,
							FromDeviceID:   "host",
							FromDeviceName: senderName,
							CreatedAt:      now,
						}
						m.clipboard = append([]ClipboardItem{ci}, m.clipboard...)
						if len(m.clipboard) > maxClipboardItems {
							m.clipboard = m.clipboard[:maxClipboardItems]
						}
						cm := m.appendMessageLocked(ChatMessage{
							ID:         "msg-" + ci.ID,
							GroupID:    PersonalGroupID,
							Kind:       "clipboard",
							SenderID:   "host",
							SenderName: senderName,
							CreatedAt:  now,
							Text:       updated.Text,
						})
						dupClip = &ci
						dupMsg = &cm
					}
				}
			}
			m.saveQuickStateLocked()
			m.mu.Unlock()
			if dupClip != nil {
				m.publish(Event{Type: "clipboard_added", Payload: *dupClip})
			}
			if dupMsg != nil {
				m.publish(Event{Type: "message_added", Payload: *dupMsg})
			}
			m.publish(Event{Type: "quick_updated", Payload: updated})
			return updated, nil
		}
	}

	item := QuickClipItem{
		ID:             "qclip-" + randomHex(5),
		Kind:           kind,
		Title:          strings.TrimSpace(req.Title),
		Text:           req.Text,
		OCRText:        truncateOCR(req.OCRText),
		CharCount:      utf8.RuneCountInString(req.Text),
		Width:          req.Width,
		Height:         req.Height,
		FileName:       req.FileName,
		FilePath:       req.FilePath,
		FileSize:       req.FileSize,
		SourceApp:      strings.TrimSpace(req.SourceApp),
		SourceBundleID: strings.TrimSpace(req.SourceBundleID),
		SourceIconID:   iconID,
		SourceDevice:   strings.TrimSpace(req.SourceDevice),
		GroupID:        strings.TrimSpace(req.GroupID),
		ContentHash:    contentHash,
		CreatedAt:      now,
	}
	if len(imgBytes) > 0 {
		imgID := "qimg-" + randomHex(6)
		_ = os.MkdirAll(m.quickImagesDir(), 0o700)
		dst := filepath.Join(m.quickImagesDir(), imgID+".png")
		if err := os.WriteFile(dst, imgBytes, 0o600); err != nil {
			m.mu.Unlock()
			return QuickClipItem{}, err
		}
		chownToOwner(dst, m.owner)
		item.ImageID = imgID
	}

	m.quickHistory = append([]QuickClipItem{item}, m.quickHistory...)
	if len(m.quickHistory) > maxQuickHistoryItems {
		evicted := m.quickHistory[maxQuickHistoryItems:]
		m.quickHistory = m.quickHistory[:maxQuickHistoryItems]
		for _, ev := range evicted {
			m.gcImageIfUnreferencedLocked(ev.ImageID)
		}
	}
	var mirroredMsg *ChatMessage
	var mirroredClip *ClipboardItem
	if req.SourceApp != "" || req.SourceBundleID != "" {
		m.desktopObserverUntil = time.Now().Add(45 * time.Second)
	}
	if item.Kind == "image" && item.ImageID != "" {
		if pg := m.groups[PersonalGroupID]; pg == nil || pg.ClipboardEnabled || pg.AutoClipboard {
			senderName := m.effectiveDeviceName(m.store.Get())
			if item.SourceDevice != "" {
				senderName = item.SourceDevice
			}
			cm := m.appendMessageLocked(ChatMessage{
				ID:         "msg-" + item.ID,
				GroupID:    PersonalGroupID,
				Kind:       "image",
				SenderID:   "host",
				SenderName: senderName,
				CreatedAt:  item.CreatedAt,
				ImageID:    item.ImageID,
				Width:      item.Width,
				Height:     item.Height,
				OCRText:    item.OCRText,
			})
			mirroredMsg = &cm
		}
		// Pre-warm compact thumbnail asynchronously so first panel open is instant
		imgIDCopy := item.ImageID
		go func() { _, _ = m.QuickThumbPath(imgIDCopy) }()
	} else if (item.Kind == "text" || item.Kind == "link") && item.Text != "" && item.GroupID == "" {
		if pg := m.groups[PersonalGroupID]; pg != nil && pg.ClipboardEnabled && pg.AutoClipboard {
			h := hashText(item.Text)
			if h != m.lastClipHash {
				m.lastClipHash = h
				senderName := m.effectiveDeviceName(m.store.Get())
				ci := ClipboardItem{
					ID:             "clip-" + randomHex(5),
					GroupID:        PersonalGroupID,
					Content:        item.Text,
					FromDeviceID:   "host",
					FromDeviceName: senderName,
					CreatedAt:      item.CreatedAt,
				}
				m.clipboard = append([]ClipboardItem{ci}, m.clipboard...)
				if len(m.clipboard) > maxClipboardItems {
					m.clipboard = m.clipboard[:maxClipboardItems]
				}
				cm := m.appendMessageLocked(ChatMessage{
					ID:         "msg-" + ci.ID,
					GroupID:    PersonalGroupID,
					Kind:       "clipboard",
					SenderID:   "host",
					SenderName: senderName,
					CreatedAt:  item.CreatedAt,
					Text:       item.Text,
				})
				mirroredClip = &ci
				mirroredMsg = &cm
			}
		}
	}
	m.saveQuickStateLocked()
	m.mu.Unlock()
	if mirroredClip != nil {
		m.publish(Event{Type: "clipboard_added", Payload: *mirroredClip})
	}

	if mirroredMsg != nil {
		m.publish(Event{Type: "message_added", Payload: *mirroredMsg})
	}
	m.publish(Event{Type: "quick_updated", Payload: item})
	return item, nil
}

// recordRemoteClipboardIntoQuickLocked mirrors synced group text into QuickPanel live history.
func (m *Manager) recordRemoteClipboardIntoQuickLocked(item ClipboardItem) {
	if strings.TrimSpace(item.Content) == "" {
		return
	}
	ch := "txt:" + hashText(item.Content)
	now := item.CreatedAt
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	for i, existing := range m.quickHistory {
		if existing.ContentHash == ch {
			updated := existing
			updated.CreatedAt = now
			m.quickHistory = append(m.quickHistory[:i], m.quickHistory[i+1:]...)
			m.quickHistory = append([]QuickClipItem{updated}, m.quickHistory...)
			m.saveQuickStateLocked()
			return
		}
	}
	qi := QuickClipItem{
		ID:           "qclip-" + randomHex(5),
		Kind:         detectClipKind("", item.Content),
		Text:         item.Content,
		CharCount:    utf8.RuneCountInString(item.Content),
		SourceApp:    item.FromDeviceName,
		SourceDevice: item.FromDeviceName,
		GroupID:      item.GroupID,
		ContentHash:  ch,
		CreatedAt:    now,
	}
	m.quickHistory = append([]QuickClipItem{qi}, m.quickHistory...)
	if len(m.quickHistory) > maxQuickHistoryItems {
		evicted := m.quickHistory[maxQuickHistoryItems:]
		m.quickHistory = m.quickHistory[:maxQuickHistoryItems]
		for _, ev := range evicted {
			m.gcImageIfUnreferencedLocked(ev.ImageID)
		}
	}
	m.saveQuickStateLocked()
}

func (m *Manager) gcImageIfUnreferencedLocked(imageID string) {
	if imageID == "" {
		return
	}
	for _, it := range m.quickHistory {
		if it.ImageID == imageID {
			return
		}
	}
	for _, it := range m.quickPinned {
		if it.ImageID == imageID {
			return
		}
	}
	_ = os.Remove(filepath.Join(m.quickImagesDir(), imageID+".png"))
	_ = os.Remove(filepath.Join(m.quickImagesDir(), imageID+"_thumb.jpg"))
}

// CreatePinboard creates a colored fixed snippet board (defaults to "未命名").
func (m *Manager) CreatePinboard(name, color string) (Pinboard, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "未命名"
	}
	color = strings.ToLower(strings.TrimSpace(color))
	if !validPinboardColors[color] {
		palette := []string{"red", "orange", "yellow", "green", "blue", "purple", "pink", "gray"}
		m.mu.RLock()
		color = palette[len(m.pinboards)%len(palette)]
		m.mu.RUnlock()
	}

	m.mu.Lock()
	b := Pinboard{
		ID:        "pb-" + randomHex(4),
		Name:      name,
		Color:     color,
		Order:     len(m.pinboards),
		CreatedAt: time.Now().UnixMilli(),
	}
	m.pinboards = append(m.pinboards, b)
	m.saveQuickStateLocked()
	m.mu.Unlock()
	m.publish(Event{Type: "quick_updated", Payload: b})
	return b, nil
}

// UpdatePinboard renames, recolors, or links a Pinboard to a sharing group.
func (m *Manager) UpdatePinboard(id string, name, color, sharedGroupID *string) (Pinboard, error) {
	m.mu.Lock()
	for i := range m.pinboards {
		if m.pinboards[i].ID == id {
			if name != nil {
				n := strings.TrimSpace(*name)
				if n == "" {
					m.mu.Unlock()
					return Pinboard{}, errors.New("分组名称不能为空")
				}
				m.pinboards[i].Name = n
			}
			if color != nil {
				c := strings.ToLower(strings.TrimSpace(*color))
				if validPinboardColors[c] {
					m.pinboards[i].Color = c
				}
			}
			if sharedGroupID != nil {
				m.pinboards[i].SharedGroupID = strings.TrimSpace(*sharedGroupID)
			}
			cp := m.pinboards[i]
			m.saveQuickStateLocked()
			m.mu.Unlock()
			m.publish(Event{Type: "quick_updated", Payload: cp})
			return cp, nil
		}
	}
	m.mu.Unlock()
	return Pinboard{}, errors.New("固定分组不存在")
}

// DeletePinboard removes a Pinboard and its pinned cards.
func (m *Manager) DeletePinboard(id string) error {
	m.mu.Lock()
	idx := -1
	for i, b := range m.pinboards {
		if b.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return errors.New("固定分组不存在")
	}
	m.pinboards = append(m.pinboards[:idx], m.pinboards[idx+1:]...)
	var kept []QuickClipItem
	var removedImgs []string
	for _, it := range m.quickPinned {
		if it.PinboardID == id {
			if it.ImageID != "" {
				removedImgs = append(removedImgs, it.ImageID)
			}
			continue
		}
		kept = append(kept, it)
	}
	m.quickPinned = kept
	for _, imgID := range removedImgs {
		m.gcImageIfUnreferencedLocked(imgID)
	}
	m.saveQuickStateLocked()
	m.mu.Unlock()
	m.publish(Event{Type: "quick_updated", Payload: map[string]string{"deleted_board": id}})
	return nil
}

// PinQuickClip pins a history item (or moves/copies a pinned item) into targetBoardID.
func (m *Manager) PinQuickClip(itemID, targetBoardID string) (QuickClipItem, error) {
	m.mu.Lock()
	boardExists := false
	for _, b := range m.pinboards {
		if b.ID == targetBoardID {
			boardExists = true
			break
		}
	}
	if !boardExists {
		m.mu.Unlock()
		return QuickClipItem{}, errors.New("目标固定分组不存在")
	}

	var src *QuickClipItem
	for i := range m.quickHistory {
		if m.quickHistory[i].ID == itemID {
			cp := m.quickHistory[i]
			src = &cp
			break
		}
	}
	if src == nil {
		for i := range m.quickPinned {
			if m.quickPinned[i].ID == itemID {
				cp := m.quickPinned[i]
				src = &cp
				break
			}
		}
	}
	if src == nil {
		m.mu.Unlock()
		return QuickClipItem{}, errors.New("卡片不存在")
	}

	// Prevent duplicate identical item inside the same pinboard
	for _, existing := range m.quickPinned {
		if existing.PinboardID == targetBoardID && existing.ContentHash != "" && existing.ContentHash == src.ContentHash {
			m.mu.Unlock()
			return existing, nil
		}
	}

	pinned := *src
	pinned.ID = "qpin-" + randomHex(5)
	pinned.PinboardID = targetBoardID
	pinned.CreatedAt = time.Now().UnixMilli()
	m.quickPinned = append([]QuickClipItem{pinned}, m.quickPinned...)
	m.saveQuickStateLocked()
	m.mu.Unlock()
	m.publish(Event{Type: "quick_updated", Payload: pinned})
	return pinned, nil
}

// UpdateQuickClip edits a card's custom title or text content.
func (m *Manager) UpdateQuickClip(id string, title, text, ocrText *string) (QuickClipItem, error) {
	m.mu.Lock()
	updateList := func(list []QuickClipItem) (QuickClipItem, bool) {
		for i := range list {
			if list[i].ID == id {
				if title != nil {
					list[i].Title = strings.TrimSpace(*title)
				}
				if text != nil {
					list[i].Text = *text
					list[i].CharCount = utf8.RuneCountInString(*text)
					list[i].Kind = detectClipKind("", *text)
					list[i].ContentHash = "txt:" + hashText(*text)
				}
				if ocrText != nil {
					cleanOCR := truncateOCR(*ocrText)
					list[i].OCRText = cleanOCR
					// Also enrich mirrored PersonalGroup image message with OCR text
					if list[i].ImageID != "" {
						for mi := range m.messages {
							if m.messages[mi].Kind == "image" && m.messages[mi].ImageID == list[i].ImageID {
								m.messages[mi].OCRText = cleanOCR
								m.saveStateLocked()
								break
							}
						}
					}
				}
				return list[i], true
			}
		}
		return QuickClipItem{}, false
	}
	if updated, ok := updateList(m.quickPinned); ok {
		m.saveQuickStateLocked()
		m.mu.Unlock()
		m.publish(Event{Type: "quick_updated", Payload: updated})
		return updated, nil
	}
	if updated, ok := updateList(m.quickHistory); ok {
		m.saveQuickStateLocked()
		m.mu.Unlock()
		m.publish(Event{Type: "quick_updated", Payload: updated})
		return updated, nil
	}
	m.mu.Unlock()
	return QuickClipItem{}, errors.New("卡片不存在")
}

// DeleteQuickClip deletes a card from either history or a Pinboard.
func (m *Manager) DeleteQuickClip(id string) error {
	m.mu.Lock()
	found := false
	imgID := ""
	for i, it := range m.quickHistory {
		if it.ID == id {
			imgID = it.ImageID
			m.quickHistory = append(m.quickHistory[:i], m.quickHistory[i+1:]...)
			found = true
			break
		}
	}
	if !found {
		for i, it := range m.quickPinned {
			if it.ID == id {
				imgID = it.ImageID
				m.quickPinned = append(m.quickPinned[:i], m.quickPinned[i+1:]...)
				found = true
				break
			}
		}
	}
	if !found {
		m.mu.Unlock()
		return errors.New("卡片不存在")
	}
	m.gcImageIfUnreferencedLocked(imgID)
	m.saveQuickStateLocked()
	m.mu.Unlock()
	m.publish(Event{Type: "quick_updated", Payload: map[string]string{"deleted_item": id}})
	return nil
}

// ClearQuickHistory clears all live clipboard history (preserves Pinboards!).
func (m *Manager) ClearQuickHistory() {
	m.mu.Lock()
	old := m.quickHistory
	m.quickHistory = nil
	for _, it := range old {
		m.gcImageIfUnreferencedLocked(it.ImageID)
	}
	m.saveQuickStateLocked()
	m.mu.Unlock()
	m.publish(Event{Type: "quick_updated", Payload: map[string]bool{"history_cleared": true}})
}

// QuickImagePath returns the safe absolute path for a stored clipboard image ID.
func (m *Manager) QuickImagePath(imageID string) string {
	clean := filepath.Base(strings.TrimSuffix(strings.TrimSpace(imageID), ".png"))
	if clean == "" || clean == "." || strings.Contains(clean, "..") {
		return ""
	}
	return filepath.Join(m.quickImagesDir(), clean+".png")
}

// AppIconPath returns the safe absolute path for a cached source app icon ID.
func (m *Manager) AppIconPath(iconID string) string {
	clean := filepath.Base(strings.TrimSuffix(strings.TrimSpace(iconID), ".png"))
	if clean == "" || clean == "." || strings.Contains(clean, "..") {
		return ""
	}
	return filepath.Join(m.appIconsDir(), clean+".png")
}


// ReloadQuickState reloads quickpanel.json from disk into memory (called after Cloud Sync applies Pinboards).
func (m *Manager) ReloadQuickState() {
	m.mu.Lock()
	m.loadQuickStateLocked()
	m.mu.Unlock()
	m.publish(Event{Type: "quick_updated", Payload: map[string]bool{"reloaded": true}})
}

func truncateOCR(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 0 {
		return ""
	}
	if utf8.RuneCountInString(s) > 8000 {
		runes := []rune(s)
		return string(runes[:8000])
	}
	return s
}


// MarkOwnClipboardText tells the daemon clipboard watcher to ignore the next poll matching text,
// preventing copies triggered from QuickPanel from being re-ingested and reordering history.
func (m *Manager) MarkOwnClipboardText(text string) {
	if len(text) == 0 {
		return
	}
	h := hashText(text)
	m.mu.Lock()
	m.lastClipHash = h
	m.mu.Unlock()
}


// TouchDesktopObserver marks the native GUI clipboard observer (Ferry.app) as active for 45s,
// suppressing redundant root-daemon launchctl/sudo/pbpaste subprocess polling.
func (m *Manager) TouchDesktopObserver() {
	m.mu.Lock()
	m.desktopObserverUntil = time.Now().Add(45 * time.Second)
	m.mu.Unlock()
}


// BumpQuickClip moves an existing live-history item to position 0 (latest) immediately.
// Pinned items inside Pinboards keep their fixed board order.
func (m *Manager) BumpQuickClip(id string) (QuickClipItem, bool) {
	m.mu.Lock()
	for i, existing := range m.quickHistory {
		if existing.ID == id {
			updated := existing
			updated.CreatedAt = time.Now().UnixMilli()
			if i > 0 {
				m.quickHistory = append(m.quickHistory[:i], m.quickHistory[i+1:]...)
				m.quickHistory = append([]QuickClipItem{updated}, m.quickHistory...)
			} else {
				m.quickHistory[0] = updated
			}
			if (updated.Kind == "text" || updated.Kind == "link") && updated.Text != "" {
				m.lastClipHash = hashText(updated.Text)
			}
			m.saveQuickStateLocked()
			m.mu.Unlock()
			m.publish(Event{Type: "quick_updated", Payload: updated})
			return updated, true
		}
	}
	m.mu.Unlock()
	return QuickClipItem{}, false
}
