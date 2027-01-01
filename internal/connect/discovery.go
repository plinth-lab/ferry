package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"time"

	"ferry/internal/config"
)

const (
	DiscoveryPort      = 19096
	discoveryMagic     = "ferry-lan-v1"
	discoveryProbeType = "probe"
	discoveryBeacon    = "beacon"
	nearbyTTLSec       = 45
)

// NearbyPeer represents a discoverable LAN Ferry peer (public or matched via GroupKey HMAC).
type NearbyPeer struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Platform      string   `json:"platform"`
	IP            string   `json:"ip"`
	Port          int      `json:"port"`
	Visibility    string   `json:"visibility"`
	MatchedGroups []string `json:"matched_groups,omitempty"`
	LastSeen      int64    `json:"last_seen"`
}

type lanPacket struct {
	Magic      string   `json:"magic"`
	Type       string   `json:"type"` // "probe" | "beacon"
	ID         string   `json:"id,omitempty"`
	Name       string   `json:"name,omitempty"`
	Platform   string   `json:"platform,omitempty"`
	Port       int      `json:"port,omitempty"`
	Visibility string   `json:"visibility,omitempty"`
	Nonce      string   `json:"nonce,omitempty"`
	GroupTags  []string `json:"group_tags,omitempty"`
}

func currentPlatformLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "android":
		return "Android"
	case "ios":
		return "iOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	default:
		return runtime.GOOS
	}
}

func (m *Manager) effectiveVisibility(st config.Settings) string {
	switch strings.ToLower(strings.TrimSpace(st.ConnectVisibility)) {
	case "nearby", "public":
		return "nearby"
	case "hidden":
		return "hidden"
	default:
		return "groups"
	}
}

func (m *Manager) startDiscoveryLocked() {
	if m.discCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.discCancel = cancel
	go m.discoveryLoop(ctx)
}

func (m *Manager) stopDiscoveryLocked() {
	if m.discCancel != nil {
		m.discCancel()
		m.discCancel = nil
	}
	if m.discConn != nil {
		_ = m.discConn.Close()
		m.discConn = nil
	}
}

func (m *Manager) buildBeaconBytes() []byte {
	st := m.store.Get()
	port := st.ConnectPort
	if port <= 0 {
		port = config.DefaultConnectPort
	}
	nonce := randomHex(6)
	m.mu.RLock()
	selfID := m.selfID
	tags := make([]string, 0, len(m.groups))
	for _, g := range m.groups {
		if t := computeGroupTag(g.GroupKey, nonce); t != "" {
			tags = append(tags, t)
		}
	}
	m.mu.RUnlock()
	pkt := lanPacket{
		Magic:      discoveryMagic,
		Type:       discoveryBeacon,
		ID:         selfID,
		Name:       m.effectiveDeviceName(st),
		Platform:   currentPlatformLabel(),
		Port:       port,
		Visibility: m.effectiveVisibility(st),
		Nonce:      nonce,
		GroupTags:  tags,
	}
	raw, _ := json.Marshal(pkt)
	return raw
}

func (m *Manager) discoveryLoop(ctx context.Context) {
	addr := &net.UDPAddr{IP: net.IPv4zero, Port: DiscoveryPort}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		// Port busy or restricted; stay passive gracefully
		return
	}
	m.mu.Lock()
	m.discConn = conn
	m.mu.Unlock()

	defer func() {
		_ = conn.Close()
		m.mu.Lock()
		if m.discConn == conn {
			m.discConn = nil
		}
		m.mu.Unlock()
	}()

	// Periodic beacon broadcaster (only emits when visibility == "nearby")
	go func() {
		tk := time.NewTicker(12 * time.Second)
		defer tk.Stop()
		// Initial probe so we learn nearby public peers immediately
		m.broadcastUDP(conn, []byte(`{"magic":"`+discoveryMagic+`","type":"`+discoveryProbeType+`"}`))
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
				if m.effectiveVisibility(m.store.Get()) != "hidden" {
					m.broadcastUDP(conn, m.buildBeaconBytes())
				}
				m.pruneNearbyPeers()
			}
		}
	}()

	buf := make([]byte, 2048)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		if n <= 0 || remote == nil {
			continue
		}
		var pkt lanPacket
		if json.Unmarshal(buf[:n], &pkt) != nil || pkt.Magic != discoveryMagic {
			continue
		}
		switch pkt.Type {
		case discoveryProbeType:
			if m.effectiveVisibility(m.store.Get()) != "hidden" {
				_, _ = conn.WriteToUDP(m.buildBeaconBytes(), remote)
			}
		case discoveryBeacon:
			if pkt.Visibility == "hidden" || pkt.Port <= 0 || pkt.Port > 65535 {
				continue
			}
			m.mu.Lock()
			if pkt.ID != "" && pkt.ID == m.selfID {
				m.mu.Unlock()
				continue
			}
			ip := remote.IP.String()
			nowSec := time.Now().Unix()
			peerID := pkt.ID
			if peerID == "" {
				peerID = "lan-" + ip
			}
			name := strings.TrimSpace(pkt.Name)
			if name == "" {
				name = ip
			}
			plat := strings.TrimSpace(pkt.Platform)
			if plat == "" {
				plat = "Ferry"
			}
			// Verify HMAC group tags against our local GroupKeys
			var matchedGroups []string
			if pkt.Nonce != "" && len(pkt.GroupTags) > 0 {
				tagSet := make(map[string]bool, len(pkt.GroupTags))
				for _, t := range pkt.GroupTags {
					tagSet[t] = true
				}
				for _, g := range m.groups {
					if exp := computeGroupTag(g.GroupKey, pkt.Nonce); exp != "" && tagSet[exp] {
						matchedGroups = append(matchedGroups, g.ID)
					}
				}
			}
			// Auto-heal paired device IP & online status on Wi-Fi subnet drift!
			ipHealed := false
			for _, dev := range m.devices {
				matchByID := pkt.ID != "" && (dev.Fingerprint == pkt.ID || dev.ID == pkt.ID)
				matchByGroupAndName := len(matchedGroups) > 0 && strings.EqualFold(strings.TrimSpace(dev.Name), name)
				if matchByID || matchByGroupAndName {
					if dev.IP != ip || dev.Port != pkt.Port {
						dev.IP = ip
						dev.Port = pkt.Port
						ipHealed = true
					}
					dev.LastSeen = nowSec
					dev.Online = true
				}
			}
			if ipHealed {
				m.saveStateLocked()
			}
			if pkt.Visibility == "nearby" || len(matchedGroups) > 0 {
				if m.nearbyPeers == nil {
					m.nearbyPeers = make(map[string]*NearbyPeer)
				}
				m.nearbyPeers[peerID] = &NearbyPeer{
					ID:            peerID,
					Name:          name,
					Platform:      plat,
					IP:            ip,
					Port:          pkt.Port,
					Visibility:    pkt.Visibility,
					MatchedGroups: matchedGroups,
					LastSeen:      nowSec,
				}
			}
			m.mu.Unlock()
			if ipHealed {
				m.BroadcastStatus()
			}
		}
	}
}

func (m *Manager) broadcastUDP(conn *net.UDPConn, payload []byte) {
	if conn == nil || len(payload) == 0 {
		return
	}
	targets := map[string]struct{}{"255.255.255.255": {}}
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			nLow := strings.ToLower(iface.Name)
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || strings.HasPrefix(nLow, "tun") || strings.HasPrefix(nLow, "utun") || strings.HasPrefix(nLow, "rmnet") || strings.HasPrefix(nLow, "ccmni") || strings.HasPrefix(nLow, "dummy") {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				ipNet, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				ip4 := ipNet.IP.To4()
				if ip4 == nil || len(ipNet.Mask) != 4 {
					continue
				}
				bcast := make(net.IP, 4)
				for i := 0; i < 4; i++ {
					bcast[i] = ip4[i] | ^ipNet.Mask[i]
				}
				targets[bcast.String()] = struct{}{}
			}
		}
	}
	for ipStr := range targets {
		ip := net.ParseIP(ipStr)
		if ip == nil {
			continue
		}
		_, _ = conn.WriteToUDP(payload, &net.UDPAddr{IP: ip, Port: DiscoveryPort})
	}
}

func (m *Manager) pruneNearbyPeers() {
	cutoff := time.Now().Unix() - nearbyTTLSec
	m.mu.Lock()
	for id, p := range m.nearbyPeers {
		if p.LastSeen < cutoff {
			delete(m.nearbyPeers, id)
		}
	}
	m.mu.Unlock()
}

// ProbeNearbyPeers sends a LAN UDP discovery probe to refresh public peers immediately.
func (m *Manager) ProbeNearbyPeers() {
	m.mu.RLock()
	conn := m.discConn
	m.mu.RUnlock()
	probe := []byte(`{"magic":"` + discoveryMagic + `","type":"` + discoveryProbeType + `"}`)
	if conn != nil {
		m.broadcastUDP(conn, probe)
		if m.effectiveVisibility(m.store.Get()) == "nearby" {
			m.broadcastUDP(conn, m.buildBeaconBytes())
		}
		return
	}
	if tmp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0}); err == nil {
		m.broadcastUDP(tmp, probe)
		_ = tmp.Close()
	}
}

// ListNearbyPeers returns currently visible public peers on the same LAN.
func (m *Manager) ListNearbyPeers() []NearbyPeer {
	cutoff := time.Now().Unix() - nearbyTTLSec
	m.mu.RLock()
	out := make([]NearbyPeer, 0, len(m.nearbyPeers))
	for _, p := range m.nearbyPeers {
		if p.LastSeen >= cutoff {
			out = append(out, *p)
		}
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].IP < out[j].IP
	})
	return out
}

// SendFileToPeer uploads a file directly to a nearby public Ferry peer over LAN HTTP.
func (m *Manager) SendFileToPeer(targetIP string, targetPort int, fileName string, body io.Reader) error {
	targetIP = strings.TrimSpace(targetIP)
	if targetIP == "" || targetPort <= 0 || targetPort > 65535 {
		return errors.New("目标设备地址无效")
	}
	if strings.TrimSpace(fileName) == "" {
		fileName = "file.bin"
	}
	senderName := m.effectiveDeviceName(m.store.Get())

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		_ = mw.WriteField("sender_name", senderName)
		part, err := mw.CreateFormFile("file", fileName)
		if err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		if _, err := io.Copy(part, body); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		_ = pw.CloseWithError(mw.Close())
	}()

	url := fmt.Sprintf("http://%s:%d/m/api/public-upload", targetIP, targetPort)
	req, err := http.NewRequest(http.MethodPost, url, pr)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Ferry-Sender-Name", senderName)

	cli := &http.Client{Timeout: 5 * time.Minute}
	resp, err := cli.Do(req)
	if err != nil {
		return fmt.Errorf("发送到 %s 失败: %w", targetIP, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.TrimSpace(string(raw))
		var errObj struct {
			Error string `json:"error"`
		}
		if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) && json.Unmarshal(raw, &errObj) == nil && errObj.Error != "" {
			msg = errObj.Error
		}
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("对方拒绝接收: %s", msg)
	}
	return nil
}
