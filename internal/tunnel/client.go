package tunnel

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ferry/internal/config"
)

const (
	clientDialTimeout      = 10 * time.Second
	clientLocalDialTimeout = 5 * time.Second
	clientPingInterval     = 15 * time.Second
	clientPingTimeout      = 8 * time.Second
	clientBackoffMin       = 1 * time.Second
	clientBackoffMax       = 30 * time.Second
)

// RuleStatus combines persisted TunnelRule config with live runtime stats & assigned public endpoint.
type RuleStatus struct {
	config.TunnelRule
	Status      string `json:"status"` // "disabled" | "connecting" | "active" | "error"
	PublicURL   string `json:"public_url,omitempty"`
	PublicAddr  string `json:"public_addr,omitempty"`
	AssignedPort int   `json:"assigned_port,omitempty"`
	Error       string `json:"error,omitempty"`
	ActiveConns int64  `json:"active_conns"`
	TotalConns  int64  `json:"total_conns"`
	BytesIn     int64  `json:"bytes_in"`
	BytesOut    int64  `json:"bytes_out"`
}

// StatusSnapshot is returned by GET /api/tunnel/status (token is NEVER exposed).
type StatusSnapshot struct {
	Enabled            bool         `json:"enabled"`
	State              string       `json:"state"` // "disabled" | "connecting" | "connected" | "reconnecting" | "error"
	ServerAddr         string       `json:"server_addr"`
	UseTLS             bool         `json:"use_tls"`
	InsecureSkipVerify bool         `json:"insecure_skip_verify"`
	ServerName         string       `json:"server_name,omitempty"`
	BaseDomain         string       `json:"base_domain,omitempty"`
	HasToken           bool         `json:"has_token"`
	SessionID          string       `json:"session_id,omitempty"`
	ConnectedAt        int64        `json:"connected_at,omitempty"`
	LatencyMs          int64        `json:"latency_ms,omitempty"`
	ReconnectAttempts  int          `json:"reconnect_attempts"`
	LastError          string       `json:"last_error,omitempty"`
	ActiveConns        int64        `json:"active_conns"`
	TotalConns         int64        `json:"total_conns"`
	BytesIn            int64        `json:"bytes_in"`
	BytesOut           int64        `json:"bytes_out"`
	Rules              []RuleStatus `json:"rules"`
}

// TestResult is returned by POST /api/tunnel/test.
type TestResult struct {
	OK         bool   `json:"ok"`
	LatencyMs  int64  `json:"latency_ms"`
	SessionID  string `json:"session_id,omitempty"`
	BaseDomain string `json:"base_domain,omitempty"`
	HTTPPort   int    `json:"http_port,omitempty"`
	Error      string `json:"error,omitempty"`
}

type ruleCounters struct {
	active atomic.Int64
	total  atomic.Int64
	in     atomic.Int64
	out    atomic.Int64
}

type connIdentity struct {
	serverAddr         string
	token              string
	useTLS             bool
	insecureSkipVerify bool
	serverName         string
}

// Manager supervises the reverse tunnel client inside the Ferry daemon with strict fault isolation.
type Manager struct {
	store *config.Store

	lifecycleMu       sync.Mutex
	mu                sync.Mutex
	running           bool
	stopCh            chan struct{}
	wakeCh            chan struct{}
	supervisorDone    chan struct{}
	state             string
	sessionID         string
	relayBaseDomain   string
	connectedAt       int64
	latencyMs         int64
	reconnectAttempts int
	lastError         string
	activeMux         *MuxSession
	activeIdent       connIdentity
	appliedSyncGen    uint64
	bindings          map[string]TunnelBinding
	counters          map[string]*ruleCounters

	syncMu   sync.Mutex
	syncSeq  atomic.Uint32
	syncGen  atomic.Uint64
	syncWait map[uint32]chan SyncTunnelsResponse

	totalActive atomic.Int64
	totalConns  atomic.Int64
	totalIn     atomic.Int64
	totalOut    atomic.Int64
}

func NewManager(store *config.Store) *Manager {
	return &Manager{
		store:    store,
		state:    "disabled",
		bindings: make(map[string]TunnelBinding),
		counters: make(map[string]*ruleCounters),
		syncWait: make(map[uint32]chan SyncTunnelsResponse),
	}
}

func (m *Manager) getRuleCounters(id string) *ruleCounters {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.counters[id]
	if !ok {
		c = &ruleCounters{}
		m.counters[id] = c
	}
	return c
}

func (m *Manager) deviceIdentity() (string, string) {
	st := m.store.Get()
	devID := strings.TrimSpace(st.Sync.DeviceID)
	if devID == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "ferry"
		}
		devID = "dev-" + host
	}
	devName := strings.TrimSpace(st.ConnectDeviceName)
	if devName == "" {
		devName = strings.TrimSpace(st.Sync.DeviceName)
	}
	if devName == "" {
		devName, _ = os.Hostname()
	}
	return devID, devName
}

// Sync reconciles the running tunnel client with persisted Settings.Tunnel.
// Serialized by lifecycleMu so concurrent Sync/Stop/Reconnect transitions never race.
func (m *Manager) Sync() error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	return m.syncLocked()
}

func (m *Manager) syncLocked() error {
	cfg := m.store.Get().Tunnel
	if !cfg.Enabled || strings.TrimSpace(cfg.ServerAddr) == "" || strings.TrimSpace(cfg.Token) == "" {
		m.stopLocked()
		if cfg.Enabled {
			m.mu.Lock()
			m.state = "error"
			if strings.TrimSpace(cfg.ServerAddr) == "" {
				m.lastError = "未配置 ferry-relay 服务端地址"
			} else {
				m.lastError = "未配置隧道鉴权 Token"
			}
			m.mu.Unlock()
		}
		return nil
	}

	wantIdent := connIdentityFromConfig(cfg)

	m.mu.Lock()
	if m.running {
		if m.activeMux != nil && !m.activeMux.IsClosed() && m.activeIdent == wantIdent {
			mux := m.activeMux
			m.mu.Unlock()
			gen := m.syncGen.Add(1)
			// Fast path: hot-sync tunnel rules over live mux without dropping existing streams!
			go m.pushDynamicTunnels(mux, gen, enabledTunnelSpecs(cfg.Rules))
			return nil
		}
		// Connection parameters changed or disconnected: drop current session and wake supervisor immediately.
		if m.activeMux != nil {
			_ = m.activeMux.Close()
		}
		m.mu.Unlock()
		m.signalWake()
		return nil
	}

	stopCh := make(chan struct{})
	wakeCh := make(chan struct{}, 1)
	doneCh := make(chan struct{})
	m.running = true
	m.stopCh = stopCh
	m.wakeCh = wakeCh
	m.supervisorDone = doneCh
	m.state = "connecting"
	m.lastError = ""
	m.reconnectAttempts = 0
	m.appliedSyncGen = 0
	m.mu.Unlock()

	go m.supervisorLoop(stopCh, wakeCh, doneCh)
	return nil
}

// Reconnect drops any active session and triggers immediate redial.
func (m *Manager) Reconnect() {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.mu.Lock()
	running := m.running
	if m.activeMux != nil {
		_ = m.activeMux.Close()
	}
	m.mu.Unlock()
	if running {
		m.signalWake()
	} else {
		_ = m.syncLocked()
	}
}

// Stop terminates the tunnel supervisor and active control session cleanly.
func (m *Manager) Stop() {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.stopLocked()
}

func (m *Manager) stopLocked() {
	m.mu.Lock()
	if !m.running {
		m.state = "disabled"
		m.lastError = ""
		m.bindings = make(map[string]TunnelBinding)
		m.mu.Unlock()
		return
	}
	stopCh := m.stopCh
	doneCh := m.supervisorDone
	mux := m.activeMux
	m.running = false
	m.activeMux = nil
	m.supervisorDone = nil
	m.state = "disabled"
	m.sessionID = ""
	m.connectedAt = 0
	m.latencyMs = 0
	m.lastError = ""
	m.bindings = make(map[string]TunnelBinding)
	m.mu.Unlock()

	close(stopCh)
	if mux != nil {
		_ = mux.Close()
	}
	if doneCh != nil {
		<-doneCh
	}
}

func connIdentityFromConfig(cfg config.TunnelConfig) connIdentity {
	return connIdentity{
		serverAddr:         strings.TrimSpace(cfg.ServerAddr),
		token:              cfg.Token,
		useTLS:             cfg.UseTLS,
		insecureSkipVerify: cfg.InsecureSkipVerify,
		serverName:         strings.TrimSpace(cfg.ServerName),
	}
}

func (m *Manager) signalWake() {
	m.mu.Lock()
	ch := m.wakeCh
	m.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// Status returns a concurrency-safe snapshot for Web/Desktop UI and MCP.
func (m *Manager) Status() StatusSnapshot {
	cfg := m.store.Get().Tunnel
	m.mu.Lock()
	snap := StatusSnapshot{
		Enabled:            cfg.Enabled,
		State:              m.state,
		ServerAddr:         cfg.ServerAddr,
		UseTLS:             cfg.UseTLS,
		InsecureSkipVerify: cfg.InsecureSkipVerify,
		ServerName:         cfg.ServerName,
		BaseDomain:         cfg.BaseDomain,
		HasToken:           strings.TrimSpace(cfg.Token) != "",
		SessionID:          m.sessionID,
		ConnectedAt:        m.connectedAt,
		LatencyMs:          m.latencyMs,
		ReconnectAttempts:  m.reconnectAttempts,
		LastError:          m.lastError,
		ActiveConns:        m.totalActive.Load(),
		TotalConns:         m.totalConns.Load(),
		BytesIn:            m.totalIn.Load(),
		BytesOut:           m.totalOut.Load(),
		Rules:              make([]RuleStatus, 0, len(cfg.Rules)),
	}
	if snap.BaseDomain == "" && m.relayBaseDomain != "" {
		snap.BaseDomain = m.relayBaseDomain
	}
	for _, r := range cfg.Rules {
		rs := RuleStatus{TunnelRule: r}
		if !cfg.Enabled || !r.Enabled {
			rs.Status = "disabled"
		} else if b, ok := m.bindings[r.ID]; ok {
			rs.Status = b.Status
			rs.PublicURL = b.PublicURL
			rs.PublicAddr = b.PublicAddr
			rs.AssignedPort = b.RemotePort
			rs.Error = b.Error
		} else if m.state == "connected" {
			rs.Status = "connecting"
		} else if m.state == "error" {
			rs.Status = "error"
			rs.Error = m.lastError
		} else {
			rs.Status = "connecting"
		}
		if c, ok := m.counters[r.ID]; ok {
			rs.ActiveConns = c.active.Load()
			rs.TotalConns = c.total.Load()
			rs.BytesIn = c.in.Load()
			rs.BytesOut = c.out.Load()
		}
		snap.Rules = append(snap.Rules, rs)
	}
	m.mu.Unlock()
	return snap
}

// TestConnection verifies reachability and HMAC auth against a ferry-relay without disturbing active tunnels.
func (m *Manager) TestConnection(ctx context.Context, cfg config.TunnelConfig) (TestResult, error) {
	if strings.TrimSpace(cfg.ServerAddr) == "" {
		return TestResult{Error: "请先填写 ferry-relay 服务端地址"}, errors.New("server_addr required")
	}
	if strings.TrimSpace(cfg.Token) == "" {
		cfg.Token = m.store.Get().Tunnel.Token
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return TestResult{Error: "请先填写鉴权 Token"}, errors.New("token required")
	}
	start := time.Now()
	devID, devName := m.deviceIdentity()
	conn, resp, err := dialAndAuth(ctx, cfg, devID+"-probe", devName, nil)
	if err != nil {
		return TestResult{Error: err.Error()}, err
	}
	_ = conn.Close()
	return TestResult{
		OK:         true,
		LatencyMs:  time.Since(start).Milliseconds(),
		SessionID:  resp.SessionID,
		BaseDomain: resp.BaseDomain,
		HTTPPort:   resp.HTTPPort,
	}, nil
}

func (m *Manager) supervisorLoop(stopCh <-chan struct{}, wakeCh <-chan struct{}, doneCh chan struct{}) {
	defer close(doneCh)
	backoff := clientBackoffMin

	for {
		select {
		case <-stopCh:
			return
		default:
		}

		cfg := m.store.Get().Tunnel
		if !cfg.Enabled || strings.TrimSpace(cfg.ServerAddr) == "" || strings.TrimSpace(cfg.Token) == "" {
			return
		}

		m.mu.Lock()
		if m.reconnectAttempts > 0 {
			m.state = "reconnecting"
		} else {
			m.state = "connecting"
		}
		m.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), clientDialTimeout)
		stopWatch := make(chan struct{})
		go func() {
			select {
			case <-stopCh:
				cancel()
			case <-stopWatch:
			}
		}()

		devID, devName := m.deviceIdentity()
		specs := enabledTunnelSpecs(cfg.Rules)
		conn, authResp, err := dialAndAuth(ctx, cfg, devID, devName, specs)
		close(stopWatch)
		cancel()

		if err != nil {
			select {
			case <-stopCh:
				return
			default:
			}
			m.mu.Lock()
			m.state = "reconnecting"
			m.lastError = err.Error()
			m.reconnectAttempts++
			m.bindings = make(map[string]TunnelBinding)
			m.mu.Unlock()

			timer := time.NewTimer(backoff)
			select {
			case <-stopCh:
				timer.Stop()
				return
			case <-wakeCh:
				timer.Stop()
				backoff = clientBackoffMin
			case <-timer.C:
				backoff *= 2
				if backoff > clientBackoffMax {
					backoff = clientBackoffMax
				}
			}
			continue
		}

		// Connected successfully — re-verify config didn't change mid-handshake (P1-11).
		ident := connIdentityFromConfig(cfg)
		latestCfg := m.store.Get().Tunnel
		if !latestCfg.Enabled || connIdentityFromConfig(latestCfg) != ident {
			_ = conn.Close()
			backoff = clientBackoffMin
			continue
		}

		backoff = clientBackoffMin
		mux := NewMuxSession(conn, false, m.handleIncomingStream, m.handleControlFrame)

		m.mu.Lock()
		m.activeMux = mux
		m.activeIdent = ident
		m.appliedSyncGen = m.syncGen.Add(1)
		m.state = "connected"
		m.sessionID = authResp.SessionID
		m.relayBaseDomain = authResp.BaseDomain
		m.connectedAt = time.Now().UnixMilli()
		m.lastError = ""
		m.reconnectAttempts = 0
		m.applyBindingsLocked(authResp.Bindings)
		m.mu.Unlock()

		// Run keepalive heartbeat loop until session closes or Stop() called
		pingDone := make(chan struct{})
		go m.pingLoop(mux, stopCh, pingDone)

		select {
		case <-stopCh:
			_ = mux.Close()
			<-pingDone
			return
		case <-mux.Done():
			<-pingDone
			closeErr := mux.CloseErr()
			m.mu.Lock()
			if m.activeMux == mux {
				m.activeMux = nil
			}
			m.sessionID = ""
			m.connectedAt = 0
			m.latencyMs = 0
			m.bindings = make(map[string]TunnelBinding)
			if m.running {
				m.state = "reconnecting"
				if closeErr != nil && !errors.Is(closeErr, ErrSessionClosed) {
					m.lastError = closeErr.Error()
				}
				m.reconnectAttempts++
			}
			m.mu.Unlock()
		}

		// Brief pause before reconnect unless woken immediately
		timer := time.NewTimer(backoff)
		select {
		case <-stopCh:
			timer.Stop()
			return
		case <-wakeCh:
			timer.Stop()
			backoff = clientBackoffMin
		case <-timer.C:
		}
	}
}

func (m *Manager) pingLoop(mux *MuxSession, stopCh <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	// Immediate initial ping to populate latencyMs right after connect
	m.runOnePing(mux)
	ticker := time.NewTicker(clientPingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-mux.Done():
			return
		case <-ticker.C:
			if !m.runOnePing(mux) {
				return
			}
		}
	}
}

func (m *Manager) runOnePing(mux *MuxSession) bool {
	ctx, cancel := context.WithTimeout(context.Background(), clientPingTimeout)
	rtt, err := mux.Ping(ctx)
	cancel()
	if err != nil {
		_ = mux.Close()
		return false
	}
	m.mu.Lock()
	m.latencyMs = rtt.Milliseconds()
	m.mu.Unlock()
	return true
}

func (m *Manager) applyBindingsLocked(list []TunnelBinding) {
	next := make(map[string]TunnelBinding, len(list))
	for _, b := range list {
		next[b.TunnelID] = b
	}
	m.bindings = next
}

func (m *Manager) handleControlFrame(f Frame) {
	if f.Type == FrameSyncAck {
		var resp SyncTunnelsResponse
		_ = json.Unmarshal(f.Payload, &resp)
		m.syncMu.Lock()
		if ch, ok := m.syncWait[f.StreamID]; ok {
			delete(m.syncWait, f.StreamID)
			ch <- resp
			close(ch)
		}
		m.syncMu.Unlock()
	}
}

func (m *Manager) pushDynamicTunnels(mux *MuxSession, gen uint64, specs []TunnelSpec) {
	if mux == nil || mux.IsClosed() {
		return
	}
	seq := m.syncSeq.Add(1)
	ch := make(chan SyncTunnelsResponse, 1)
	m.syncMu.Lock()
	m.syncWait[seq] = ch
	m.syncMu.Unlock()

	defer func() {
		m.syncMu.Lock()
		delete(m.syncWait, seq)
		m.syncMu.Unlock()
	}()

	if err := mux.WriteFrame(Frame{
		Type:     FrameSyncTunnels,
		StreamID: seq,
		Payload:  marshalJSON(SyncTunnelsRequest{Tunnels: specs}),
	}); err != nil {
		m.mu.Lock()
		if m.activeMux == mux {
			m.lastError = "动态同步隧道规则失败: " + err.Error()
		}
		m.mu.Unlock()
		return
	}

	timer := time.NewTimer(6 * time.Second)
	defer timer.Stop()
	select {
	case resp, ok := <-ch:
		m.mu.Lock()
		if m.activeMux == mux && gen >= m.appliedSyncGen {
			if ok && resp.OK {
				m.appliedSyncGen = gen
				m.applyBindingsLocked(resp.Bindings)
				m.lastError = ""
			} else if ok && resp.Error != "" {
				m.lastError = "隧道规则同步被拒: " + resp.Error
			}
		}
		m.mu.Unlock()
	case <-mux.Done():
	case <-timer.C:
		m.mu.Lock()
		if m.activeMux == mux && gen >= m.appliedSyncGen {
			m.lastError = "动态同步隧道规则超时"
		}
		m.mu.Unlock()
	}
}

func (m *Manager) findEnabledRule(tunnelID string) (config.TunnelRule, bool) {
	cfg := m.store.Get().Tunnel
	if !cfg.Enabled {
		return config.TunnelRule{}, false
	}
	for _, r := range cfg.Rules {
		if r.ID == tunnelID && r.Enabled {
			return r, true
		}
	}
	return config.TunnelRule{}, false
}

func (m *Manager) handleIncomingStream(stream *MuxStream, payload OpenPayload) {
	defer stream.Close()

	// Strict security allowlist: ONLY dial local addresses explicitly configured and enabled in Tunnel.Rules,
	// and enforce loopback-only destination unless AllowNonLoopback was explicitly opted in locally (P1-12).
	rule, ok := m.findEnabledRule(payload.TunnelID)
	if !ok {
		_ = stream.SendOpenAck(false, fmt.Sprintf("tunnel %q is disabled or not found", payload.TunnelID))
		return
	}
	if !IsLoopbackLocalAddr(rule.LocalAddr) && !rule.AllowNonLoopback {
		_ = stream.SendOpenAck(false, fmt.Sprintf("tunnel %q target %s blocked (loopback-only policy)", payload.TunnelID, rule.LocalAddr))
		return
	}

	localConn, err := net.DialTimeout("tcp", rule.LocalAddr, clientLocalDialTimeout)
	if err != nil {
		_ = stream.SendOpenAck(false, fmt.Sprintf("dial local %s failed: %v", rule.LocalAddr, err))
		return
	}
	defer localConn.Close()

	if err := stream.SendOpenAck(true, ""); err != nil {
		return
	}

	rc := m.getRuleCounters(rule.ID)
	rc.active.Add(1)
	rc.total.Add(1)
	m.totalActive.Add(1)
	m.totalConns.Add(1)
	defer func() {
		rc.active.Add(-1)
		m.totalActive.Add(-1)
	}()

	var streamReader io.Reader = stream
	if rule.Protocol == "http" && strings.TrimSpace(rule.HostHeader) != "" {
		br := bufio.NewReader(stream)
		rawHead, _, _, sniffErr := sniffHTTPHeaderBlock(br)
		if sniffErr == nil && len(rawHead) > 0 {
			rewritten := rewriteHTTPRequestHost(rawHead, rule.HostHeader)
			streamReader = io.MultiReader(bytes.NewReader(rewritten), br)
		} else if len(rawHead) > 0 {
			streamReader = io.MultiReader(bytes.NewReader(rawHead), br)
		} else {
			streamReader = br
		}
	}

	const halfCloseDrainGrace = 5 * time.Second
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		n, err := io.Copy(localConn, streamReader)
		rc.in.Add(n)
		m.totalIn.Add(n)
		if tc, ok := localConn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		if err != nil {
			_ = localConn.SetReadDeadline(time.Now().Add(halfCloseDrainGrace))
		}
	}()
	go func() {
		defer wg.Done()
		n, err := io.Copy(stream, localConn)
		rc.out.Add(n)
		m.totalOut.Add(n)
		_ = stream.CloseWrite()
		if err != nil {
			_ = stream.SetReadDeadline(time.Now().Add(halfCloseDrainGrace))
		}
	}()
	wg.Wait()
}

func rewriteHTTPRequestHost(rawHeader []byte, newHost string) []byte {
	lines := bytes.Split(rawHeader, []byte("\r\n"))
	replaced := false
	for i := 1; i < len(lines); i++ {
		if len(lines[i]) == 0 {
			break
		}
		if colon := bytes.IndexByte(lines[i], ':'); colon > 0 {
			if strings.EqualFold(strings.TrimSpace(string(lines[i][:colon])), "Host") {
				lines[i] = []byte("Host: " + newHost)
				replaced = true
				break
			}
		}
	}
	if !replaced && len(lines) >= 2 {
		out := make([][]byte, 0, len(lines)+1)
		out = append(out, lines[0], []byte("Host: "+newHost))
		out = append(out, lines[1:]...)
		lines = out
	}
	return bytes.Join(lines, []byte("\r\n"))
}

func enabledTunnelSpecs(rules []config.TunnelRule) []TunnelSpec {
	specs := make([]TunnelSpec, 0, len(rules))
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		specs = append(specs, TunnelSpec{
			ID:         r.ID,
			Name:       r.Name,
			Protocol:   r.Protocol,
			Subdomain:  r.Subdomain,
			RemotePort: r.RemotePort,
		})
	}
	return specs
}

func dialAndAuth(ctx context.Context, cfg config.TunnelConfig, deviceID, deviceName string, specs []TunnelSpec) (net.Conn, AuthResponse, error) {
	var zero AuthResponse
	addr := strings.TrimSpace(cfg.ServerAddr)
	if !strings.Contains(addr, ":") {
		addr += ":19443"
	}

	dialer := &net.Dialer{Timeout: clientDialTimeout, KeepAlive: 30 * time.Second}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, zero, fmt.Errorf("连接 ferry-relay (%s) 失败: %w", addr, err)
	}

	conn := rawConn
	if cfg.UseTLS {
		sni := strings.TrimSpace(cfg.ServerName)
		if sni == "" {
			if h, _, splitErr := net.SplitHostPort(addr); splitErr == nil {
				sni = h
			}
		}
		tlsConn := tls.Client(rawConn, &tls.Config{
			MinVersion:         tls.VersionTLS12,
			ServerName:         sni,
			InsecureSkipVerify: cfg.InsecureSkipVerify,
		})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return nil, zero, fmt.Errorf("TLS 握手失败: %w", err)
		}
		conn = tlsConn
	}

	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(clientDialTimeout)
	}
	_ = conn.SetDeadline(deadline)

	if err := writeAll(conn, []byte(ProtocolMagic)); err != nil {
		_ = conn.Close()
		return nil, zero, fmt.Errorf("发送协议头失败: %w", err)
	}
	now := time.Now().Unix()
	nonce := RandomHex(8)
	req := AuthRequest{
		Version:    ProtocolVersion,
		DeviceID:   deviceID,
		DeviceName: deviceName,
		Timestamp:  now,
		Nonce:      nonce,
		Signature:  SignAuth(cfg.Token, deviceID, now, nonce, specs...),
		Tunnels:    specs,
	}
	if err := WriteFrame(conn, Frame{Type: FrameAuth, Payload: marshalJSON(req)}); err != nil {
		_ = conn.Close()
		return nil, zero, fmt.Errorf("发送鉴权请求失败: %w", err)
	}

	respFrame, err := ReadFrame(conn)
	if err != nil {
		_ = conn.Close()
		return nil, zero, fmt.Errorf("读取鉴权响应失败: %w", err)
	}
	if respFrame.Type != FrameAuthResp {
		_ = conn.Close()
		return nil, zero, fmt.Errorf("服务端响应帧异常: 0x%02x", respFrame.Type)
	}
	var authResp AuthResponse
	if err := json.Unmarshal(respFrame.Payload, &authResp); err != nil {
		_ = conn.Close()
		return nil, zero, fmt.Errorf("解析鉴权响应失败: %w", err)
	}
	if !authResp.OK {
		_ = conn.Close()
		msg := authResp.Error
		if msg == "" {
			msg = "鉴权被拒绝"
		}
		return nil, zero, errors.New(msg)
	}

	_ = conn.SetDeadline(time.Time{})
	return conn, authResp, nil
}
