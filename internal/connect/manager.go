package connect

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"ferry/internal/config"
	"ferry/internal/mitm"
)

const (
	maxClipboardItems  = 50
	maxClipboardBytes  = 512 * 1024 // 512 KiB
	maxUploadFileBytes = 1 << 30    // 1 GiB
	deviceCookieName   = "ferry_connect_dev"
	onlineWindowSec    = 50
)

// Device represents a paired phone, tablet, or peer computer on the LAN.
type Device struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Name        string `json:"name"`
	Platform    string `json:"platform"` // iOS, Android, macOS, Windows, Linux, Web
	IP          string `json:"ip"`
	Port        int    `json:"port,omitempty"`
	GroupID     string `json:"group_id,omitempty"`
	UserAgent   string `json:"user_agent,omitempty"`
	Token       string `json:"token,omitempty"`
	RemoteToken string `json:"remote_token,omitempty"`
	PairedAt    int64  `json:"paired_at"`
	LastSeen    int64  `json:"last_seen"`
	Online      bool   `json:"online"`
	AutoAccept  bool   `json:"auto_accept,omitempty"`
}

// DevicePublic omits sensitive auth tokens when serialized to UI APIs.
type DevicePublic struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	IP          string `json:"ip"`
	Port        int    `json:"port,omitempty"`
	GroupID     string   `json:"group_id"`
	GroupName   string   `json:"group_name,omitempty"`
	GroupIDs    []string `json:"group_ids,omitempty"`
	GroupNames  []string `json:"group_names,omitempty"`
	PairedAt    int64  `json:"paired_at"`
	LastSeen    int64  `json:"last_seen"`
	Online      bool   `json:"online"`
	AutoAccept  bool   `json:"auto_accept,omitempty"`
}

// ClipboardItem stores a synced clipboard text entry.
type ClipboardItem struct {
	ID             string `json:"id"`
	GroupID        string `json:"group_id"`
	Content        string `json:"content"`
	FromDeviceID   string `json:"from_device_id"`
	FromDeviceName string `json:"from_device_name"`
	CreatedAt      int64  `json:"created_at"`
}

// TransferFile represents a file shared between host and connected devices.
type TransferFile struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Size           int64  `json:"size"`
	MimeType       string `json:"mime_type,omitempty"`
	StoredPath     string `json:"stored_path,omitempty"`
	FromDeviceID   string `json:"from_device_id"`
	FromDeviceName string `json:"from_device_name"`
	Direction      string `json:"direction"` // "received" or "sent"
	FromPublic     bool   `json:"from_public,omitempty"`
	Encrypted      bool   `json:"encrypted,omitempty"`
	CreatedAt      int64  `json:"created_at"`
}

// TransferFilePublic strips local absolute disk path when sent to mobile peers.
type TransferFilePublic struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Size           int64  `json:"size"`
	MimeType       string `json:"mime_type,omitempty"`
	FromDeviceID   string `json:"from_device_id"`
	FromDeviceName string `json:"from_device_name"`
	Direction      string `json:"direction"`
	FromPublic     bool   `json:"from_public,omitempty"`
	Encrypted      bool   `json:"encrypted,omitempty"`
	CreatedAt      int64  `json:"created_at"`
}

// Event is pushed over SSE to both Desktop UI and paired mobile companions.
type Event struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

// Status describes the full runtime state of the LAN Device Connect hub.
type Status struct {
	Enabled        bool              `json:"enabled"`
	Running        bool              `json:"running"`
	Port           int               `json:"port"`
	ListenAddr     string            `json:"listen_addr"`
	SelfID           string            `json:"self_id"`
	DeviceName       string            `json:"device_name"`
	Visibility       string            `json:"visibility"`   // "nearby" | "groups" | "hidden"
	ReceiveMode      string            `json:"receive_mode"` // "confirm" | "auto_trusted" | "auto_all"
	AutoClipboard  bool              `json:"auto_clipboard"`
	SaveDir        string            `json:"save_dir"`
	LANIPs         []string          `json:"lan_ips"`
	PairPIN        string            `json:"pair_pin"`
	PairToken      string            `json:"pair_token"`
	PairURLs       map[string]string `json:"pair_urls"`
	Groups           []GroupPublic     `json:"groups"`
	Devices          []DevicePublic    `json:"devices"`
	NearbyPeers      []NearbyPeer      `json:"nearby_peers"`
	PendingOffers    []TransferOffer   `json:"pending_offers"`
	PendingTransfers []PendingTransfer `json:"pending_transfers"`
	OnlineCount    int               `json:"online_count"`
	ClipboardCount int               `json:"clipboard_count"`
	FileCount      int               `json:"file_count"`
	MessageCount   int               `json:"message_count"`
	LastError      string            `json:"last_error,omitempty"`
}

type persistedState struct {
	SelfID    string         `json:"self_id,omitempty"`
	PairPIN   string         `json:"pair_pin"`
	PairToken string         `json:"pair_token"`
	Groups    []DeviceGroup  `json:"groups,omitempty"`
	Devices   []Device       `json:"devices"`
	Files     []TransferFile `json:"files"`
	Messages  []ChatMessage  `json:"messages,omitempty"`
}

// Manager coordinates LAN device pairing, clipboard sync, file transfers, and capture linkage.
type Manager struct {
	store *config.Store
	mitm  *mitm.Manager
	owner ownerIdentity

	stateDir  string
	statePath string

	mu             sync.RWMutex
	selfID         string
	pairPIN        string
	pairToken      string
	groups         map[string]*DeviceGroup
	devices        map[string]*Device
	tokenIndex     map[string]string // token -> device ID
	activeStreams  map[string]int    // device ID -> active SSE count
	clipboard      []ClipboardItem
	files          []TransferFile
	messages       []ChatMessage
	pinboards      []Pinboard
	quickHistory   []QuickClipItem
	quickPinned          []QuickClipItem
	desktopObserverUntil time.Time
	pending        []PendingTransfer
	offers         map[string]*TransferOffer
	ignoredPeers   map[string]int64
	seenSenders    map[string]bool
	lastClipHash   string
	running        bool
	listenAddr     string
	listener       net.Listener
	httpServer     *http.Server
	lastError      string
	watchCancel    context.CancelFunc
	discCancel     context.CancelFunc
	discConn       *net.UDPConn
	nearbyPeers    map[string]*NearbyPeer

	subMu       sync.Mutex
	subscribers map[chan Event]struct{}
}

// NewManager initializes the Device Connect manager and loads persisted pairing state.
func NewManager(store *config.Store, mitmMgr *mitm.Manager) (*Manager, error) {
	stateDir := filepath.Join(store.DataDir(), "connect")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("create connect dir: %w", err)
	}
	owner := detectOwnerIdentity(store.DataDir())
	chownToOwner(stateDir, owner)

	m := &Manager{
		store:         store,
		mitm:          mitmMgr,
		owner:         owner,
		stateDir:      stateDir,
		statePath:     filepath.Join(stateDir, "state.json"),
		groups:        make(map[string]*DeviceGroup),
		devices:       make(map[string]*Device),
		offers:        make(map[string]*TransferOffer),
		ignoredPeers:  make(map[string]int64),
		seenSenders:   make(map[string]bool),
		tokenIndex:    make(map[string]string),
		activeStreams: make(map[string]int),
		nearbyPeers:   make(map[string]*NearbyPeer),
		subscribers:   make(map[chan Event]struct{}),
	}
	m.cleanupPendingDir()
	m.loadState()
	return m, nil
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func randomPIN6() string {
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "541210"
	}
	return fmt.Sprintf("%06d", 100000+n.Int64())
}

func hashText(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (m *Manager) loadState() {
	raw, err := os.ReadFile(m.statePath)
	if err == nil {
		var ps persistedState
		if json.Unmarshal(raw, &ps) == nil {
			m.selfID = strings.TrimSpace(ps.SelfID)
			m.pairPIN = strings.TrimSpace(ps.PairPIN)
			m.pairToken = strings.TrimSpace(ps.PairToken)
			for i := range ps.Groups {
				g := ps.Groups[i]
				if g.ID != "" {
					cp := g
					m.groups[cp.ID] = &cp
				}
			}
			for i := range ps.Devices {
				d := ps.Devices[i]
				if d.ID == "" || d.Token == "" {
					continue
				}
				cp := d
				m.devices[cp.ID] = &cp
				m.tokenIndex[cp.Token] = cp.ID
			}
			m.messages = ps.Messages
			if len(m.messages) > maxChatMessages {
				m.messages = m.messages[:maxChatMessages]
			}
			for _, f := range ps.Files {
				if f.StoredPath != "" {
					if _, err := os.Stat(f.StoredPath); err == nil {
						m.files = append(m.files, f)
					}
				}
			}
		}
	}
	changed := false
	if m.selfID == "" {
		m.selfID = "peer-" + randomHex(6)
		changed = true
	}
	if len(m.pairPIN) != 6 {
		m.pairPIN = randomPIN6()
		changed = true
	}
	if len(m.pairToken) < 16 {
		m.pairToken = randomHex(12)
		changed = true
	}
	if m.ensureDefaultGroupLocked() {
		changed = true
	}
	m.loadQuickStateLocked()
	if changed {
		m.saveStateLocked()
	}
}

func (m *Manager) saveStateLocked() {
	devs := make([]Device, 0, len(m.devices))
	for _, d := range m.devices {
		devs = append(devs, *d)
	}
	sort.Slice(devs, func(i, j int) bool { return devs[i].PairedAt < devs[j].PairedAt })
	grps := make([]DeviceGroup, 0, len(m.groups))
	for _, g := range m.groups {
		grps = append(grps, *g)
	}
	sort.Slice(grps, func(i, j int) bool { return grps[i].CreatedAt < grps[j].CreatedAt })
	ps := persistedState{
		SelfID:    m.selfID,
		PairPIN:   m.pairPIN,
		PairToken: m.pairToken,
		Groups:    grps,
		Devices:   devs,
		Files:     m.files,
		Messages:  m.messages,
	}
	raw, err := json.MarshalIndent(ps, "", "  ")
	if err != nil {
		return
	}
	tmp := m.statePath + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err == nil {
		chownToOwner(tmp, m.owner)
		_ = os.Rename(tmp, m.statePath)
		chownToOwner(m.statePath, m.owner)
	}
}

func (m *Manager) effectiveDeviceName(st config.Settings) string {
	if name := strings.TrimSpace(st.ConnectDeviceName); name != "" {
		return name
	}
	if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
		return strings.TrimSuffix(strings.TrimSpace(h), ".local")
	}
	return "Ferry 电脑端"
}

func (m *Manager) effectiveSaveDir(st config.Settings) string {
	if d := strings.TrimSpace(st.ConnectSaveDir); d != "" {
		if strings.HasPrefix(d, "~/") && m.owner.homeDir != "" {
			return filepath.Join(m.owner.homeDir, strings.TrimPrefix(d, "~/"))
		}
		return d
	}
	return defaultDownloadsDir(m.store.DataDir())
}

// Sync aligns the LAN listener and clipboard watcher with persisted settings.
func (m *Manager) Sync() error {
	st := m.store.Get()
	m.mu.Lock()
	defer m.mu.Unlock()

	if !st.ConnectEnabled {
		m.stopLocked()
		m.lastError = ""
		return nil
	}

	port := st.ConnectPort
	if port <= 0 || port > 65535 {
		port = config.DefaultConnectPort
	}
	wantAddr := fmt.Sprintf("0.0.0.0:%d", port)
	if !m.running || m.listenAddr != wantAddr {
		m.stopServerLocked()
		ln, err := net.Listen("tcp", wantAddr)
		if err != nil {
			m.lastError = err.Error()
			return fmt.Errorf("listen connect server on %s: %w", wantAddr, err)
		}
		srv := &http.Server{
			Handler:           m.buildLANHandler(),
			ReadHeaderTimeout: 30 * time.Second,
		}
		m.listener = ln
		m.httpServer = srv
		m.listenAddr = wantAddr
		m.running = true
		m.lastError = ""
		go func() {
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				m.mu.Lock()
				m.lastError = err.Error()
				m.running = false
				m.mu.Unlock()
			}
		}()
	}

	// Start LAN discovery listener (only advertises self when visibility == "public")
	m.startDiscoveryLocked()

	// Reconcile background clipboard watcher (strictly bound to personal group)
	if pg := m.groups[PersonalGroupID]; pg != nil && st.ConnectAutoClipboard && !pg.AutoClipboard {
		pg.ClipboardEnabled = true
		pg.AutoClipboard = true
		m.saveStateLocked()
	} else if pg != nil && !st.ConnectAutoClipboard && pg.AutoClipboard {
		pg.AutoClipboard = false
		m.saveStateLocked()
	}
	wantWatch := false
	if pg := m.groups[PersonalGroupID]; pg != nil && pg.ClipboardEnabled && pg.AutoClipboard {
		wantWatch = true
	}
	if wantWatch {
		if m.watchCancel == nil {
			ctx, cancel := context.WithCancel(context.Background())
			m.watchCancel = cancel
			go m.clipboardWatchLoop(ctx)
		}
	} else if m.watchCancel != nil {
		m.watchCancel()
		m.watchCancel = nil
	}
	return nil
}

// Stop shuts down the LAN server and clipboard watcher cleanly.
func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
}

func (m *Manager) stopLocked() {
	m.stopDiscoveryLocked()
	if m.watchCancel != nil {
		m.watchCancel()
		m.watchCancel = nil
	}
	m.stopServerLocked()
}

func (m *Manager) stopServerLocked() {
	if m.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = m.httpServer.Shutdown(ctx)
		cancel()
		m.httpServer = nil
	}
	if m.listener != nil {
		_ = m.listener.Close()
		m.listener = nil
	}
	m.running = false
	m.listenAddr = ""
}

func (m *Manager) clipboardWatchLoop(ctx context.Context) {
	// Prime current clipboard hash so we don't spam existing stale text on startup
	if cur, err := readSystemClipboard(m.owner); err == nil && strings.TrimSpace(cur) != "" {
		m.mu.Lock()
		if m.lastClipHash == "" {
			m.lastClipHash = hashText(cur)
		}
		m.mu.Unlock()
	}

	ticker := time.NewTicker(2500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Zero-fork fast path: when Ferry.app native NSPasteboard observer is active,
			// NEVER spawn launchctl/sudo/pbpaste subprocesses in the root daemon!
			m.mu.RLock()
			nativeAlive := time.Now().Before(m.desktopObserverUntil)
			m.mu.RUnlock()
			if nativeAlive {
				continue
			}
			cur, err := readSystemClipboard(m.owner)
			if err != nil {
				continue
			}
			if cur == "" || len(cur) > maxClipboardBytes {
				continue
			}
			h := hashText(cur)
			m.mu.RLock()
			same := h == m.lastClipHash
			m.mu.RUnlock()
			if same {
				continue
			}
			name := m.effectiveDeviceName(m.store.Get())
			_, _ = m.PushClipboardToGroup(PersonalGroupID, cur, "host", name, false)
		}
	}
}

// Subscribe registers an SSE subscriber channel for live UI/mobile updates.
func (m *Manager) Subscribe() chan Event {
	ch := make(chan Event, 32)
	m.subMu.Lock()
	m.subscribers[ch] = struct{}{}
	m.subMu.Unlock()
	return ch
}

// Unsubscribe removes an SSE subscriber channel.
func (m *Manager) Unsubscribe(ch chan Event) {
	m.subMu.Lock()
	delete(m.subscribers, ch)
	m.subMu.Unlock()
}

func (m *Manager) publish(ev Event) {
	m.subMu.Lock()
	defer m.subMu.Unlock()
	for ch := range m.subscribers {
		select {
		case ch <- ev:
		default:
		}
	}
}

// RotatePairing refreshes the 6-digit PIN and QR pairing token (existing paired devices remain valid).
func (m *Manager) RotatePairing() {
	m.mu.Lock()
	m.pairPIN = randomPIN6()
	m.pairToken = randomHex(12)
	if pg := m.groups[PersonalGroupID]; pg != nil {
		pg.InviteCode = m.pairPIN
		pg.InviteToken = m.pairToken
	}
	m.saveStateLocked()
	m.mu.Unlock()
	m.publish(Event{Type: "status_changed", Payload: m.Status()})
}

// Status returns a complete snapshot for Desktop UI.
func (m *Manager) Status() Status {
	st := m.store.Get()
	ips := mitm.LANAddresses()
	port := st.ConnectPort
	if port <= 0 {
		port = config.DefaultConnectPort
	}

	m.mu.RLock()
	running := m.running
	listenAddr := m.listenAddr
	pin := m.pairPIN
	token := m.pairToken
	lastErr := m.lastError
	selfID := m.selfID
	clipCount := len(m.clipboard)
	fileCount := len(m.files)
	msgCount := len(m.messages)
	now := time.Now().Unix()
	groups := m.listGroupsLocked(now)
	devs := make([]DevicePublic, 0, len(m.devices))
	onlineCount := 0
	for _, d := range m.devices {
		on := m.activeStreams[d.ID] > 0 || (now-d.LastSeen <= onlineWindowSec)
		if on {
			onlineCount++
		}
		gName := ""
		if g := m.groups[d.GroupID]; g != nil {
			gName = g.Name
		}
		gIDs, gNames := m.deviceGroupsLocked(d)
		devs = append(devs, DevicePublic{
			ID:          d.ID,
			Fingerprint: d.Fingerprint,
			Name:        d.Name,
			Platform:    d.Platform,
			IP:          d.IP,
			Port:        d.Port,
			GroupID:     d.GroupID,
			GroupName:   gName,
			GroupIDs:    gIDs,
			GroupNames:  gNames,
			PairedAt:    d.PairedAt,
			LastSeen:    d.LastSeen,
			Online:      on,
			AutoAccept:  d.AutoAccept,
		})
	}
	m.mu.RUnlock()

	sort.Slice(devs, func(i, j int) bool {
		if devs[i].Online != devs[j].Online {
			return devs[i].Online
		}
		return devs[i].LastSeen > devs[j].LastSeen
	})

	urls := make(map[string]string, len(ips))
	for _, ip := range ips {
		urls[ip] = fmt.Sprintf("http:"+"//%s:%d/pair?token=%s", ip, port, token)
	}

	return Status{
		Enabled:        st.ConnectEnabled,
		Running:        running,
		Port:           port,
		ListenAddr:     listenAddr,
		SelfID:           selfID,
		DeviceName:       m.effectiveDeviceName(st),
		Visibility:       m.effectiveVisibility(st),
		ReceiveMode:      m.effectiveReceiveMode(st),
		AutoClipboard:  st.ConnectAutoClipboard,
		SaveDir:        m.effectiveSaveDir(st),
		LANIPs:         ips,
		PairPIN:        pin,
		PairToken:      token,
		PairURLs:       urls,
		Groups:           groups,
		Devices:          devs,
		NearbyPeers:      m.ListNearbyPeers(),
		PendingOffers:    m.ListPendingOffers(),
		PendingTransfers: m.ListPending(),
		OnlineCount:    onlineCount,
		ClipboardCount: clipCount,
		FileCount:      fileCount,
		MessageCount:   msgCount,
		LastError:      lastErr,
	}
}

// RenderQRSVG renders a clean crisp SVG QR code for the given payload text.
func RenderQRSVG(content string) ([]byte, error) {
	qr, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return nil, err
	}
	bmp := qr.Bitmap()
	n := len(bmp)
	if n == 0 {
		return nil, errors.New("empty qr bitmap")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<svg xmlns=\"http:"+"//www.w3.org/2000/svg\" viewBox=\"0 0 %d %d\" shape-rendering=\"crispEdges\">", n, n)
	b.WriteString("<rect width=\"100%\" height=\"100%\" fill=\"#ffffff\"/>")
	b.WriteString("<path fill=\"#0f172a\" d=\"")
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if bmp[y][x] {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	b.WriteString("\"/></svg>")
	return []byte(b.String()), nil
}

// PairDevice authenticates a LAN device using either a group QR token or 6-digit invite/PIN code.
func (m *Manager) PairDevice(pin, token, customName, ua, remoteIP string) (*Device, error) {
	return m.PairDeviceWithMeta(pin, token, customName, "", "", 0, ua, remoteIP)
}

// PairDeviceWithMeta authenticates a LAN device into the matching group and records its persistent fingerprint.
func (m *Manager) PairDeviceWithMeta(pin, token, customName, fingerprint, explicitPlatform string, peerPort int, ua, remoteIP string) (*Device, error) {
	m.mu.Lock()
	grp := m.findGroupByCredentialLocked(pin, token)
	if grp == nil {
		m.mu.Unlock()
		return nil, errors.New("配对码或群验证码无效，请核对 6 位验证码")
	}

	platform, defaultName := parseDeviceUA(ua)
	if strings.TrimSpace(explicitPlatform) != "" {
		platform = strings.TrimSpace(explicitPlatform)
	}
	name := strings.TrimSpace(customName)
	if name == "" {
		name = defaultName
	}
	fp := strings.TrimSpace(fingerprint)
	now := time.Now().Unix()

	var dev *Device
	for _, existing := range m.devices {
		sameFP := fp != "" && existing.Fingerprint != "" && existing.Fingerprint == fp
		sameName := strings.EqualFold(strings.TrimSpace(existing.Name), name) && existing.Platform == platform
		sameIP := existing.IP == remoteIP && existing.Platform == platform && (customName == "" || sameName)
		if sameFP || sameName || sameIP {
			if dev == nil {
				dev = existing
				dev.Name = name
				if fp != "" {
					dev.Fingerprint = fp
				}
				if peerPort > 0 {
					dev.Port = peerPort
				}
				dev.GroupID = grp.ID
				dev.IP = remoteIP
				dev.LastSeen = now
				dev.UserAgent = ua
				dev.Online = true
			} else {
				delete(m.tokenIndex, existing.Token)
				delete(m.devices, existing.ID)
			}
		}
	}
	if dev == nil {
		dev = &Device{
			ID:          "dev-" + randomHex(5),
			Fingerprint: fp,
			Name:        name,
			Platform:    platform,
			IP:          remoteIP,
			Port:        peerPort,
			GroupID:     grp.ID,
			UserAgent:   ua,
			Token:       randomHex(16),
			PairedAt:    now,
			LastSeen:    now,
			Online:      true,
		}
		m.devices[dev.ID] = dev
		m.tokenIndex[dev.Token] = dev.ID
	}
	m.saveStateLocked()
	cp := *dev
	m.mu.Unlock()

	m.publish(Event{Type: "device_updated", Payload: m.Status()})
	return &cp, nil
}

// RenameDevice updates a paired device's display name.
func (m *Manager) RenameDevice(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("设备名称不能为空")
	}
	m.mu.Lock()
	dev, ok := m.devices[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("未找到设备 %q", id)
	}
	dev.Name = name
	m.saveStateLocked()
	m.mu.Unlock()
	m.publish(Event{Type: "device_updated", Payload: m.Status()})
	return nil
}

// RemoveDevice unpairs and revokes a device's session token.
func (m *Manager) RemoveDevice(id string) error {
	m.mu.Lock()
	dev, ok := m.devices[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("未找到设备 %q", id)
	}
	delete(m.tokenIndex, dev.Token)
	delete(m.devices, id)
	m.saveStateLocked()
	m.mu.Unlock()
	m.publish(Event{Type: "device_updated", Payload: m.Status()})
	return nil
}

func (m *Manager) authDevice(r *http.Request) (*Device, bool) {
	tok := strings.TrimSpace(r.Header.Get("X-Ferry-Device-Token"))
	if tok == "" {
		if c, err := r.Cookie(deviceCookieName); err == nil {
			tok = strings.TrimSpace(c.Value)
		}
	}
	if tok == "" {
		tok = strings.TrimSpace(r.URL.Query().Get("dt"))
	}
	if tok == "" {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.tokenIndex[tok]
	if !ok {
		return nil, false
	}
	dev, ok := m.devices[id]
	if !ok {
		return nil, false
	}
	ip := extractClientIP(r)
	if ip != "" {
		dev.IP = ip
	}
	dev.LastSeen = time.Now().Unix()
	cp := *dev
	cp.Online = true
	return &cp, true
}

// ListClipboard returns shared clipboard items newest-first.
func (m *Manager) ListClipboard() []ClipboardItem {
	return m.ListClipboardByGroup("")
}

// ListClipboardByGroup returns clipboard items belonging to groupID (or all items if groupID is empty).
func (m *Manager) ListClipboardByGroup(groupID string) []ClipboardItem {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if groupID != "" {
		if g := m.groups[groupID]; g == nil || !g.ClipboardEnabled {
			return []ClipboardItem{}
		}
	}
	out := make([]ClipboardItem, 0, len(m.clipboard))
	for _, it := range m.clipboard {
		if groupID == "" || it.GroupID == groupID {
			out = append(out, it)
		}
	}
	return out
}

// ReadHostClipboard returns the current OS clipboard text.
func (m *Manager) ReadHostClipboard() (string, error) {
	return readSystemClipboard(m.owner)
}

// PushClipboard appends text to the personal group (kept for compatibility).
func (m *Manager) PushClipboard(content, fromID, fromName string, writeHostOS bool) (ClipboardItem, error) {
	return m.PushClipboardToGroup(PersonalGroupID, content, fromID, fromName, writeHostOS)
}

// PushClipboardToGroup strictly enforces per-group clipboard isolation.
func (m *Manager) PushClipboardToGroup(groupID, content, fromID, fromName string, writeHostOS bool) (ClipboardItem, error) {
	if strings.TrimSpace(groupID) == "" {
		groupID = PersonalGroupID
	}
	if len(content) == 0 {
		return ClipboardItem{}, errors.New("剪切板内容为空")
	}
	if len(content) > maxClipboardBytes {
		return ClipboardItem{}, errors.New("剪切板内容超过 512KB 限制")
	}

	m.mu.Lock()
	grp, ok := m.groups[groupID]
	if !ok {
		m.mu.Unlock()
		return ClipboardItem{}, errors.New("目标分组不存在")
	}
	if !grp.ClipboardEnabled && fromID != "host_copy_only" {
		m.mu.Unlock()
		return ClipboardItem{}, fmt.Errorf("分组「%s」未开启剪切板分享", grp.Name)
	}
	isPersonal := grp.IsPersonal
	m.mu.Unlock()

	h := hashText(content)
	if writeHostOS && (isPersonal || fromID == "host" || fromID == "host_copy_only") {
		_ = writeSystemClipboard(m.owner, content)
	}
	if fromID == "host_copy_only" {
		return ClipboardItem{Content: content, GroupID: groupID}, nil
	}

	m.mu.Lock()
	if isPersonal {
		m.lastClipHash = h
	}
	for _, existing := range m.clipboard {
		if existing.GroupID == groupID {
			if existing.Content == content {
				m.mu.Unlock()
				return existing, nil
			}
			break
		}
	}
	item := ClipboardItem{
		ID:             "clip-" + randomHex(5),
		GroupID:        groupID,
		Content:        content,
		FromDeviceID:   fromID,
		FromDeviceName: fromName,
		CreatedAt:      time.Now().UnixMilli(),
	}
	m.clipboard = append([]ClipboardItem{item}, m.clipboard...)
	if len(m.clipboard) > maxClipboardItems {
		m.clipboard = m.clipboard[:maxClipboardItems]
	}
	m.recordRemoteClipboardIntoQuickLocked(item)
	chatMsg := m.appendMessageLocked(ChatMessage{
		ID:         "msg-" + item.ID,
		GroupID:    groupID,
		Kind:       "clipboard",
		SenderID:   fromID,
		SenderName: fromName,
		CreatedAt:  item.CreatedAt,
		Text:       content,
	})
	m.mu.Unlock()

	m.publish(Event{Type: "clipboard", Payload: item})
	m.publish(Event{Type: "message_added", Payload: chatMsg})
	return item, nil
}

// ClearClipboard clears shared clipboard history.
func (m *Manager) ClearClipboard() {
	m.ClearClipboardGroup("")
}

func (m *Manager) ClearClipboardGroup(groupID string) {
	m.mu.Lock()
	if groupID == "" {
		m.clipboard = nil
	} else {
		kept := m.clipboard[:0]
		for _, it := range m.clipboard {
			if it.GroupID != groupID {
				kept = append(kept, it)
			}
		}
		m.clipboard = kept
	}
	m.mu.Unlock()
	m.publish(Event{Type: "clipboard_cleared", Payload: map[string]any{"ok": true, "group_id": groupID}})
}

// ListFiles returns transferred files newest-first.
func (m *Manager) ListFiles() []TransferFile {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]TransferFile, len(m.files))
	copy(out, m.files)
	return out
}

// SaveUploadedFile persists a streamed file into SaveDir with sanitized name and correct user ownership.
func (m *Manager) SaveUploadedFile(origName, mimeType string, body io.Reader, fromID, fromName, direction string) (TransferFile, error) {
	return m.saveUploadedFileInternal(origName, mimeType, body, fromID, fromName, direction, false)
}

func (m *Manager) saveUploadedFileInternal(origName, mimeType string, body io.Reader, fromID, fromName, direction string, fromPublic bool) (TransferFile, error) {
	saveDir := m.effectiveSaveDir(m.store.Get())
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		return TransferFile{}, fmt.Errorf("创建保存目录失败: %w", err)
	}
	chownToOwner(saveDir, m.owner)

	safeName := sanitizeFileName(origName)
	dstPath := uniqueFilePath(saveDir, safeName)

	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return TransferFile{}, fmt.Errorf("创建文件失败: %w", err)
	}
	n, cpErr := io.Copy(f, io.LimitReader(body, maxUploadFileBytes+1))
	clErr := f.Close()
	if cpErr != nil {
		_ = os.Remove(dstPath)
		return TransferFile{}, fmt.Errorf("写入文件失败: %w", cpErr)
	}
	if clErr != nil {
		_ = os.Remove(dstPath)
		return TransferFile{}, clErr
	}
	if n > maxUploadFileBytes {
		_ = os.Remove(dstPath)
		return TransferFile{}, errors.New("文件超过 1GB 大小限制")
	}
	chownToOwner(dstPath, m.owner)

	if mimeType == "" {
		mimeType = mime.TypeByExtension(filepath.Ext(safeName))
	}

	item := TransferFile{
		ID:             "file-" + randomHex(5),
		Name:           filepath.Base(dstPath),
		Size:           n,
		MimeType:       mimeType,
		StoredPath:     dstPath,
		FromDeviceID:   fromID,
		FromDeviceName: fromName,
		Direction:      direction,
		FromPublic:     fromPublic,
		CreatedAt:      time.Now().UnixMilli(),
	}

	m.mu.Lock()
	m.files = append([]TransferFile{item}, m.files...)
	if len(m.files) > 200 {
		m.files = m.files[:200]
	}
	m.saveStateLocked()
	m.mu.Unlock()

	m.publish(Event{Type: "file_added", Payload: item.public()})
	return item, nil
}

func (f TransferFile) public() TransferFilePublic {
	return TransferFilePublic{
		ID:             f.ID,
		Name:           f.Name,
		Size:           f.Size,
		MimeType:       f.MimeType,
		FromDeviceID:   f.FromDeviceID,
		FromDeviceName: f.FromDeviceName,
		Direction:      f.Direction,
		FromPublic:     f.FromPublic,
		Encrypted:      f.Encrypted,
		CreatedAt:      f.CreatedAt,
	}
}

// GetFile finds a transferred file by ID.
func (m *Manager) GetFile(id string) (TransferFile, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, f := range m.files {
		if f.ID == id {
			return f, true
		}
	}
	return TransferFile{}, false
}

// DeleteFile removes a file from index (and deletes the stored file on disk).
func (m *Manager) DeleteFile(id string, removeDisk bool) error {
	m.mu.Lock()
	idx := -1
	var target TransferFile
	for i, f := range m.files {
		if f.ID == id {
			idx = i
			target = f
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return fmt.Errorf("未找到文件 %q", id)
	}
	m.files = append(m.files[:idx], m.files[idx+1:]...)
	m.saveStateLocked()
	m.mu.Unlock()

	if removeDisk && target.StoredPath != "" {
		_ = os.Remove(target.StoredPath)
	}
	m.publish(Event{Type: "file_deleted", Payload: map[string]string{"id": id}})
	return nil
}

// RevealFile opens Finder / Explorer highlighting the saved file.
func (m *Manager) RevealFile(id string) error {
	f, ok := m.GetFile(id)
	if !ok {
		return fmt.Errorf("未找到文件 %q", id)
	}
	return revealFileInOS(m.owner, f.StoredPath)
}

// OpenSaveDir opens the downloads/transfer folder in OS file manager.
func (m *Manager) OpenSaveDir() error {
	dir := m.effectiveSaveDir(m.store.Get())
	_ = os.MkdirAll(dir, 0o755)
	chownToOwner(dir, m.owner)
	return revealFileInOS(m.owner, dir)
}

func (m *Manager) buildLANHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", m.handleMobileIndex)
	mux.HandleFunc("/pair", m.handleMobileIndex)
	mux.HandleFunc("/ca.crt", m.handleMobileCACert)
	mux.HandleFunc("/m/api/public", m.handleMobilePublicInfo)
	mux.HandleFunc("/m/api/public-upload", m.handleMobilePublicUpload)
	mux.HandleFunc("/m/api/offers", m.handleMobileOffers)
	mux.HandleFunc("/m/api/offers/", m.handleMobileOfferAction)
	mux.HandleFunc("/m/api/pair", m.handleMobilePair)
	mux.HandleFunc("/m/api/info", m.handleMobileInfo)
	mux.HandleFunc("/m/api/heartbeat", m.handleMobileHeartbeat)
	mux.HandleFunc("/m/api/clipboard", m.handleMobileClipboard)
	mux.HandleFunc("/m/api/files", m.handleMobileFiles)
	mux.HandleFunc("/m/api/files/", m.handleMobileFileAction)
	mux.HandleFunc("/m/api/events", m.handleMobileEvents)
	mux.HandleFunc("/m/api/sync-bundle", m.handleMobileSyncBundle)
	mux.HandleFunc("/m/api/messages", m.handleMobileMessages)
	mux.HandleFunc("/m/api/groups/sync", m.handleMobileGroupsSync)
	return mux
}

func (m *Manager) handleMobileIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, mobileCompanionHTML)
}

func (m *Manager) handleMobileCACert(w http.ResponseWriter, r *http.Request) {
	if m.mitm == nil {
		http.Error(w, "CA unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", "attachment; filename=\"Ferry-Root-CA.crt\"")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(m.mitm.CA().CertPEM())
}

func (m *Manager) handleMobilePublicInfo(w http.ResponseWriter, r *http.Request) {
	st := m.store.Get()
	m.mu.RLock()
	selfID := m.selfID
	m.mu.RUnlock()
	writeJSONResp(w, http.StatusOK, map[string]any{
		"id":         selfID,
		"host_name":  m.effectiveDeviceName(st),
		"platform":   currentPlatformLabel(),
		"visibility": m.effectiveVisibility(st),
		"port":       st.ConnectPort,
	})
}

func (m *Manager) handleMobilePublicUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrResp(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st := m.store.Get()
	if m.effectiveVisibility(st) == "hidden" {
		writeErrResp(w, http.StatusForbidden, "对方已开启隐身模式，暂不接受陌生设备传输")
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErrResp(w, http.StatusBadRequest, "解析上传文件失败: "+err.Error())
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErrResp(w, http.StatusBadRequest, "缺少 file 字段")
		return
	}
	defer file.Close()

	clientIP := extractClientIP(r)
	senderName := strings.TrimSpace(r.FormValue("sender_name"))
	if senderName == "" {
		senderName = strings.TrimSpace(r.Header.Get("X-Ferry-Sender-Name"))
	}
	if senderName == "" {
		senderName = "局域网访客 (" + clientIP + ")"
	}
	saved, pend, err := m.ReceiveIncomingFile(hdr.Filename, hdr.Header.Get("Content-Type"), file, nil, "public:"+clientIP, senderName, clientIP, true)
	if err != nil {
		writeErrResp(w, http.StatusInternalServerError, err.Error())
		return
	}
	if pend != nil {
		writeJSONResp(w, http.StatusAccepted, map[string]any{"ok": true, "status": "pending", "pending": pend, "message": "已发送，等待对方确认接收"})
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "status": "saved", "file": saved.public()})
}

func (m *Manager) handleMobilePair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrResp(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		PIN         string `json:"pin"`
		Token       string `json:"token"`
		Name        string `json:"name"`
		Fingerprint string `json:"fingerprint"`
		Platform    string `json:"platform"`
		Port        int    `json:"port"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeErrResp(w, http.StatusBadRequest, "invalid json")
		return
	}
	dev, err := m.PairDeviceWithMeta(req.PIN, req.Token, req.Name, req.Fingerprint, req.Platform, req.Port, r.UserAgent(), extractClientIP(r))
	if err != nil {
		writeErrResp(w, http.StatusUnauthorized, err.Error())
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     deviceCookieName,
		Value:    dev.Token,
		Path:     "/",
		MaxAge:   86400 * 30,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	m.mu.RLock()
	selfID := m.selfID
	gName := ""
	clipOn := false
	if g := m.groups[dev.GroupID]; g != nil {
		gName = g.Name
		clipOn = g.ClipboardEnabled
	}
	m.mu.RUnlock()
	writeJSONResp(w, http.StatusOK, map[string]any{
		"ok":                true,
		"host_id":           selfID,
		"host_name":         m.effectiveDeviceName(m.store.Get()),
		"device_token":      dev.Token,
		"group_id":          dev.GroupID,
		"group_name":        gName,
		"clipboard_enabled": clipOn,
		"device": DevicePublic{
			ID:          dev.ID,
			Fingerprint: dev.Fingerprint,
			Name:        dev.Name,
			Platform:    dev.Platform,
			IP:          dev.IP,
			Port:        dev.Port,
			GroupID:     dev.GroupID,
			GroupName:   gName,
			PairedAt:    dev.PairedAt,
			LastSeen:    dev.LastSeen,
			Online:      true,
			AutoAccept:  dev.AutoAccept,
		},
	})
}

func (m *Manager) handleMobileInfo(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(r)
	if !ok {
		writeErrResp(w, http.StatusUnauthorized, "未配对或登录已失效")
		return
	}
	st := m.store.Get()
	hostIP := stripHostPort(r.Host)
	if hostIP == "" {
		if ips := mitm.LANAddresses(); len(ips) > 0 {
			hostIP = ips[0]
		}
	}
	mitmRunning := false
	mitmAllowLAN := st.MitmAllowLAN
	if m.mitm != nil {
		ms := m.mitm.Status()
		mitmRunning = ms.Running
		mitmAllowLAN = ms.AllowLAN
	}
	m.mu.RLock()
	selfID := m.selfID
	gName := "我的设备"
	clipOn := false
	autoClip := false
	isPersonal := dev.GroupID == PersonalGroupID
	if g := m.groups[dev.GroupID]; g != nil {
		gName = g.Name
		clipOn = g.ClipboardEnabled
		autoClip = g.AutoClipboard
		isPersonal = g.IsPersonal
	}
	gIDs, gNames := m.deviceGroupsLocked(dev)
	allowSync := m.deviceAllowsConfigSyncLocked(dev)
	m.mu.RUnlock()
	writeJSONResp(w, http.StatusOK, map[string]any{
		"host_id":           selfID,
		"host_name":         m.effectiveDeviceName(st),
		"group_ids":         gIDs,
		"group_names":       gNames,
		"allow_config_sync": allowSync,
		"host_ip":           hostIP,
		"group_id":          dev.GroupID,
		"group_name":        gName,
		"is_personal":       isPersonal,
		"clipboard_enabled": clipOn,
		"auto_clipboard":    autoClip,
		"proxy_port":        st.MixedPort,
		"proxy_allow_lan":   st.AllowLAN,
		"mitm_port":         st.MitmPort,
		"mitm_running":      mitmRunning,
		"mitm_allow_lan":    mitmAllowLAN,
		"device": DevicePublic{
			ID:          dev.ID,
			Fingerprint: dev.Fingerprint,
			Name:        dev.Name,
			Platform:    dev.Platform,
			IP:          dev.IP,
			GroupID:     dev.GroupID,
			GroupName:   gName,
			PairedAt:    dev.PairedAt,
			LastSeen:    dev.LastSeen,
			Online:      true,
			AutoAccept:  dev.AutoAccept,
		},
	})
}

func (m *Manager) handleMobileHeartbeat(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(r)
	if !ok {
		writeErrResp(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "device_id": dev.ID})
}

func (m *Manager) handleMobileClipboard(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(r)
	if !ok {
		writeErrResp(w, http.StatusUnauthorized, "未配对")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSONResp(w, http.StatusOK, map[string]any{"items": m.ListClipboardByGroup(dev.GroupID)})
	case http.MethodPost:
		var req struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, maxClipboardBytes+4096)).Decode(&req); err != nil {
			writeErrResp(w, http.StatusBadRequest, "invalid json")
			return
		}
		item, err := m.PushClipboardToGroup(dev.GroupID, req.Content, dev.ID, dev.Name, dev.GroupID == PersonalGroupID)
		if err != nil {
			status := http.StatusBadRequest
			if strings.Contains(err.Error(), "未开启剪切板") {
				status = http.StatusForbidden
			}
			writeErrResp(w, status, err.Error())
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "item": item})
	default:
		writeErrResp(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (m *Manager) handleMobileFiles(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(r)
	if !ok {
		writeErrResp(w, http.StatusUnauthorized, "未配对")
		return
	}
	switch r.Method {
	case http.MethodGet:
		all := m.ListFiles()
		pub := make([]TransferFilePublic, 0, len(all))
		for _, f := range all {
			pub = append(pub, f.public())
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"files": pub})
	case http.MethodPost:
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeErrResp(w, http.StatusBadRequest, "解析上传文件失败: "+err.Error())
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErrResp(w, http.StatusBadRequest, "缺少 file 字段")
			return
		}
		defer file.Close()
		saved, pend, err := m.ReceiveIncomingFile(hdr.Filename, hdr.Header.Get("Content-Type"), file, dev, dev.ID, dev.Name, extractClientIP(r), false)
		if err != nil {
			writeErrResp(w, http.StatusInternalServerError, err.Error())
			return
		}
		if pend != nil {
			writeJSONResp(w, http.StatusAccepted, map[string]any{"ok": true, "status": "pending", "pending": pend, "message": "已发送，等待对方确认接收"})
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "status": "saved", "file": saved.public()})
	default:
		writeErrResp(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (m *Manager) handleMobileFileAction(w http.ResponseWriter, r *http.Request) {
	if _, ok := m.authDevice(r); !ok {
		writeErrResp(w, http.StatusUnauthorized, "未配对")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/m/api/files/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	if r.Method == http.MethodGet && (len(parts) == 1 || parts[1] == "download") {
		f, ok := m.GetFile(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
		http.ServeFile(w, r, f.StoredPath)
		return
	}
	writeErrResp(w, http.StatusMethodNotAllowed, "method not allowed")
}

func (m *Manager) handleMobileEvents(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(r)
	if !ok {
		writeErrResp(w, http.StatusUnauthorized, "未配对")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErrResp(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	m.mu.Lock()
	m.activeStreams[dev.ID]++
	m.mu.Unlock()
	m.publish(Event{Type: "device_updated", Payload: m.Status()})

	defer func() {
		m.mu.Lock()
		m.activeStreams[dev.ID]--
		if m.activeStreams[dev.ID] <= 0 {
			delete(m.activeStreams, dev.ID)
		}
		if d, exists := m.devices[dev.ID]; exists {
			d.LastSeen = time.Now().Unix()
		}
		m.mu.Unlock()
		m.publish(Event{Type: "device_updated", Payload: m.Status()})
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "event: ready\ndata: {}\n\n")
	flusher.Flush()

	ch := m.Subscribe()
	defer m.Unsubscribe(ch)

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.mu.Lock()
			if d, exists := m.devices[dev.ID]; exists {
				d.LastSeen = time.Now().Unix()
			}
			m.mu.Unlock()
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case ev := <-ch:
			// Re-authorize device on every outbound SSE event using current membership;
			// terminate stream immediately if device was revoked/removed.
			m.mu.RLock()
			curDev, stillPaired := m.devices[dev.ID]
			if !stillPaired {
				m.mu.RUnlock()
				return
			}
			allowed := true
			outEv := ev
			switch ev.Type {
			case "clipboard":
				if item, ok := ev.Payload.(ClipboardItem); ok {
					grp := m.groups[item.GroupID]
					if grp == nil || !grp.ClipboardEnabled || !m.deviceInGroupLocked(curDev, item.GroupID) {
						allowed = false
					}
				} else {
					allowed = false
				}
			case "message_added":
				if msg, ok := ev.Payload.(ChatMessage); ok {
					if !m.deviceInGroupLocked(curDev, msg.GroupID) {
						allowed = false
					}
				} else {
					allowed = false
				}
			case "messages_cleared", "clipboard_cleared":
				if pMap, ok := ev.Payload.(map[string]any); ok {
					if gid, _ := pMap["group_id"].(string); gid != "" && !m.deviceInGroupLocked(curDev, gid) {
						allowed = false
					}
				}
			case "device_updated", "status_changed":
				// Never broadcast full desktop Status (contains pair_pin / pair_token / pair_urls / all devices) to mobile SSE.
				outEv = Event{
					Type: ev.Type,
					Payload: map[string]any{
						"device_id":   curDev.ID,
						"group_id":    curDev.GroupID,
						"auto_accept": curDev.AutoAccept,
					},
				}
			case "offer_added", "offers_updated", "transfer_pending", "transfer_resolved":
				// Desktop approval queue events are desktop-only; strip payload for mobile clients.
				allowed = false
			}
			m.mu.RUnlock()
			if !allowed {
				continue
			}
			if raw, err := json.Marshal(outEv); err == nil {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
				flusher.Flush()
			}
		}
	}
}

func parseDeviceUA(ua string) (platform, defaultName string) {
	l := strings.ToLower(ua)
	switch {
	case strings.Contains(l, "iphone"):
		return "iOS", "iPhone"
	case strings.Contains(l, "ipad"):
		return "iOS", "iPad"
	case strings.Contains(l, "android"):
		return "Android", "Android 手机"
	case strings.Contains(l, "macintosh") || strings.Contains(l, "mac os x"):
		return "macOS", "Mac 浏览器"
	case strings.Contains(l, "windows"):
		return "Windows", "Windows 电脑"
	case strings.Contains(l, "linux"):
		return "Linux", "Linux 设备"
	default:
		return "Web", "局域网设备"
	}
}

func extractClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func stripHostPort(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

func sanitizeFileName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == "/" || name == ".." {
		return "ferry-file-" + strconv.FormatInt(time.Now().Unix(), 10)
	}
	return name
}

func uniqueFilePath(dir, name string) string {
	cand := filepath.Join(dir, name)
	if _, err := os.Stat(cand); os.IsNotExist(err) {
		return cand
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		cand = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, time.Now().Unix(), ext))
}

func writeJSONResp(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErrResp(w http.ResponseWriter, status int, msg string) {
	writeJSONResp(w, status, map[string]any{"error": msg})
}

func (m *Manager) handleMobileSyncBundle(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(r)
	if !ok {
		writeErrResp(w, http.StatusUnauthorized, "未配对")
		return
	}
	m.mu.RLock()
	allowSync := m.deviceAllowsConfigSyncLocked(dev)
	m.mu.RUnlock()
	if !allowSync {
		writeErrResp(w, http.StatusForbidden, "当前设备所在分组未开启「允许配置同步」")
		return
	}
	if r.Method != http.MethodGet {
		writeErrResp(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st := m.store.Get()
	type syncedProfile struct {
		ID       string            `json:"id"`
		Name     string            `json:"name"`
		URL      string            `json:"url,omitempty"`
		Enabled  bool              `json:"enabled"`
		YAML     string            `json:"yaml"`
		Selected map[string]string `json:"selected,omitempty"`
	}
	enabledSet := make(map[string]bool)
	for _, id := range st.EnabledProfileIDs {
		enabledSet[id] = true
	}
	if len(enabledSet) == 0 && st.ActiveProfileID != "" {
		enabledSet[st.ActiveProfileID] = true
	}
	var profiles []syncedProfile
	for _, pm := range st.Profiles {
		raw, err := os.ReadFile(m.store.ProfilePath(pm.File))
		if err != nil || len(raw) == 0 {
			continue
		}
		profiles = append(profiles, syncedProfile{
			ID:       pm.ID,
			Name:     pm.Name,
			URL:      pm.URL,
			Enabled:  enabledSet[pm.ID],
			YAML:     string(raw),
			Selected: pm.Selected,
		})
	}
	writeJSONResp(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"host_name":          m.effectiveDeviceName(st),
		"mode":               st.Mode,
		"routing_preset":     st.RoutingPreset,
		"adblock_enabled":    st.AdBlockEnabled,
		"auto_region_groups": st.AutoRegionGroups,
		"custom_routes":      st.CustomRoutes,
		"custom_groups":      st.CustomGroups,
		"service_routes":     st.ServiceRoutes,
		"hosts_enabled":      st.HostsEnabled,
		"hosts":              st.Hosts,
		"profiles":           profiles,
	})
}

// BroadcastStatus pushes the latest Status snapshot to all SSE subscribers.
func (m *Manager) BroadcastStatus() {
	m.publish(Event{Type: "device_updated", Payload: m.Status()})
}

func (m *Manager) handleMobileOffers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrResp(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req CreateOfferRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		writeErrResp(w, http.StatusBadRequest, "invalid json")
		return
	}
	dev, _ := m.authDevice(r)
	of, tok, err := m.CreateOffer(req, dev, extractClientIP(r))
	if err != nil {
		code := http.StatusBadRequest
		if strings.Contains(err.Error(), "隐身") || strings.Contains(err.Error(), "忽略") {
			code = http.StatusForbidden
		}
		writeErrResp(w, code, err.Error())
		return
	}
	resp := map[string]any{
		"ok":         true,
		"offer_id":   of.ID,
		"status":     of.Status,
		"expires_at": of.ExpiresAt,
	}
	if tok != "" {
		resp["upload_token"] = tok
	}
	status := http.StatusOK
	if of.Status == OfferStatusPending {
		status = http.StatusAccepted
	}
	writeJSONResp(w, status, resp)
}

func (m *Manager) handleMobileOfferAction(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/m/api/offers/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		writeErrResp(w, http.StatusNotFound, "not found")
		return
	}
	offerID, action := parts[0], parts[1]
	switch action {
	case "status":
		if r.Method != http.MethodGet {
			writeErrResp(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		waitSec, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("wait")))
		of, tok, err := m.WaitOfferStatus(offerID, waitSec)
		if err != nil {
			writeErrResp(w, http.StatusNotFound, err.Error())
			return
		}
		resp := map[string]any{
			"ok":             true,
			"offer_id":       of.ID,
			"status":         of.Status,
			"uploaded_count": of.UploadedCount,
		}
		if tok != "" && of.Status == OfferStatusAccepted {
			resp["upload_token"] = tok
		}
		writeJSONResp(w, http.StatusOK, resp)
	case "upload":
		if r.Method != http.MethodPost {
			writeErrResp(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		tok := strings.TrimSpace(r.Header.Get("X-Ferry-Upload-Token"))
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeErrResp(w, http.StatusBadRequest, "解析上传文件失败: "+err.Error())
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErrResp(w, http.StatusBadRequest, "缺少 file 字段")
			return
		}
		defer file.Close()
		saved, err := m.UploadOfferFile(offerID, tok, hdr.Filename, hdr.Header.Get("Content-Type"), file)
		if err != nil {
			code := http.StatusBadRequest
			if strings.Contains(err.Error(), "授权") || strings.Contains(err.Error(), "令牌") {
				code = http.StatusForbidden
			}
			writeErrResp(w, code, err.Error())
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "file": saved.public()})
	default:
		writeErrResp(w, http.StatusNotFound, "not found")
	}
}
