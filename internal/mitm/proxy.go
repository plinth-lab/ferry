package mitm

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"ferry/internal/config"
)

const maxProcessBodyBytes = 4 * 1024 * 1024 // 4 MiB max buffered body for rewrite/breakpoint

// Status describes the runtime status of the embedded MITM capture server.
type Status struct {
	Running            bool     `json:"running"`
	SysProxyUseMitm    bool     `json:"sysproxy_use_mitm"`
	ListenAddr         string   `json:"listen_addr"`
	Port               int      `json:"port"`
	AllowLAN           bool     `json:"allow_lan"`
	DecryptMode        string   `json:"decrypt_mode"`
	DecryptAll         bool     `json:"decrypt_all"`
	BlockQUIC          bool     `json:"block_quic"`
	Allowlist          []string `json:"allowlist"`
	Denylist           []string `json:"denylist"`
	SmartBypassList    []string `json:"smart_bypass_list"`
	ActiveTunnels      int      `json:"active_tunnels"`
	FlowCount          int      `json:"flow_count"`
	FlowBytes          int64    `json:"flow_bytes"`
	FlowMaxBytes       int64    `json:"flow_max_bytes"`
	PendingBreakpoints int      `json:"pending_breakpoints"`
	RuleCount          int      `json:"rule_count"`
	CAFingerprint      string   `json:"ca_fingerprint"`
	CACertPath         string   `json:"ca_cert_path"`
	CANotAfter         int64    `json:"ca_not_after"`
	LANIPs             []string `json:"lan_ips"`
	LastError          string   `json:"last_error,omitempty"`
}

// Manager runs the embedded pure-Go MITM capture & rewrite proxy upstreaming into Mihomo.
type Manager struct {
	store *config.Store
	ca    *CA
	flows *FlowStore
	bps   *BreakpointHub

	mu               sync.Mutex
	running          bool
	listenAddr       string
	listener         net.Listener
	httpServer       *http.Server
	upstreamOverride string
	directUpstream   bool
	lastError        string

	transportMu     sync.Mutex
	transportKey    string
	upstreamTr      *http.Transport
	upstreamRootCAs *x509.CertPool

	tunnelsMu      sync.Mutex
	tunnels        map[string]map[*activeTunnel]struct{}
	decryptedConns map[string]map[net.Conn]struct{}
}

type activeTunnel struct {
	host         string
	clientConn   net.Conn
	upstreamConn net.Conn
	closeOnce    sync.Once
}

func (t *activeTunnel) Close() {
	t.closeOnce.Do(func() {
		if t.clientConn != nil {
			_ = t.clientConn.Close()
		}
		if t.upstreamConn != nil {
			_ = t.upstreamConn.Close()
		}
	})
}

// NewManager initializes the CA, ring buffer, and breakpoint hub.
func NewManager(store *config.Store) (*Manager, error) {
	ca, err := LoadOrCreateCA(store.CADir())
	if err != nil {
		return nil, err
	}
	st := store.Get()
	flows := NewFlowStore(st.MitmMaxRecords)
	bps := NewBreakpointHub(flows.Publish)
	return &Manager{
		store:          store,
		ca:             ca,
		flows:          flows,
		bps:            bps,
		tunnels:        make(map[string]map[*activeTunnel]struct{}),
		decryptedConns: make(map[string]map[net.Conn]struct{}),
	}, nil
}

func (m *Manager) CA() *CA                     { return m.ca }
func (m *Manager) Flows() *FlowStore           { return m.flows }
func (m *Manager) Breakpoints() *BreakpointHub { return m.bps }

// SetDirectUpstream bypasses Mihomo upstream dialing (used by standalone unit tests).
func (m *Manager) SetDirectUpstream(direct bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.directUpstream = direct
}

// Sync reconciles the running MITM listener with the persisted Settings.
func (m *Manager) Sync() error {
	st := m.store.Get()
	m.flows.SetMaxSize(st.MitmMaxRecords)

	m.mu.Lock()
	defer m.mu.Unlock()

	if !st.MitmEnabled {
		m.stopLocked()
		m.lastError = ""
		return nil
	}

	host := "127.0.0.1"
	if st.MitmAllowLAN {
		host = "0.0.0.0"
	}
	wantAddr := net.JoinHostPort(host, strconv.Itoa(st.MitmPort))
	if m.running && m.listenAddr == wantAddr {
		return nil
	}

	m.stopLocked()
	ln, err := net.Listen("tcp", wantAddr)
	if err != nil {
		m.lastError = err.Error()
		return fmt.Errorf("listen mitm proxy on %s: %w", wantAddr, err)
	}

	srv := &http.Server{
		Handler:           http.HandlerFunc(m.serveProxyHTTP),
		ReadHeaderTimeout: 30 * time.Second,
	}
	m.listener = ln
	m.httpServer = srv
	m.listenAddr = ln.Addr().String()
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
	return nil
}

// Stop shuts down the MITM listener and releases any paused breakpoints.
func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
}

func (m *Manager) stopLocked() {
	m.bps.ReleaseAll()
	m.closeAllActiveTunnels()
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
	m.transportMu.Lock()
	if m.upstreamTr != nil {
		m.upstreamTr.CloseIdleConnections()
		m.upstreamTr = nil
		m.transportKey = ""
	}
	m.transportMu.Unlock()
	m.running = false
	m.listenAddr = ""
}

// Status returns a snapshot of the MITM manager state.
func (m *Manager) Status() Status {
	st := m.store.Get()
	m.mu.Lock()
	running := m.running
	addr := m.listenAddr
	lastErr := m.lastError
	m.mu.Unlock()

	if addr == "" {
		host := "127.0.0.1"
		if st.MitmAllowLAN {
			host = "0.0.0.0"
		}
		addr = net.JoinHostPort(host, strconv.Itoa(st.MitmPort))
	}
	return Status{
		Running:            running,
		SysProxyUseMitm:    st.SysProxyUseMitm,
		ListenAddr:         addr,
		Port:               st.MitmPort,
		AllowLAN:           st.MitmAllowLAN,
		DecryptMode:        EffectiveDecryptMode(st),
		DecryptAll:         EffectiveDecryptMode(st) == "all",
		BlockQUIC:          st.MitmBlockQUIC,
		Allowlist:          st.MitmAllowlist,
		Denylist:           st.MitmDenylist,
		SmartBypassList:    DefaultSmartBypassList(),
		ActiveTunnels:      m.activeTunnelCount(),
		FlowCount:          m.flows.Count(),
		FlowBytes:          m.flows.TotalBytes(),
		FlowMaxBytes:       m.flows.MaxBytes(),
		PendingBreakpoints: m.bps.Count(),
		RuleCount:          len(st.MitmRules),
		CAFingerprint:      m.ca.Fingerprint(),
		CACertPath:         m.ca.CertPath(),
		CANotAfter:         m.ca.NotAfter(),
		LANIPs:             LANAddresses(),
		LastError:          lastErr,
	}
}

func (m *Manager) upstreamProxyAddr() string {
	m.mu.Lock()
	direct := m.directUpstream
	override := m.upstreamOverride
	m.mu.Unlock()
	if direct {
		return ""
	}
	if override != "" {
		return override
	}
	st := m.store.Get()
	return fmt.Sprintf("127.0.0.1:%d", st.MixedPort)
}

// SetUpstreamRootCAs configures an explicit RootCAs pool for upstream TLS verification
// (e.g. enterprise CAs or self-signed test backends) while keeping certificate verification enabled.
func (m *Manager) SetUpstreamRootCAs(pool *x509.CertPool) {
	m.transportMu.Lock()
	defer m.transportMu.Unlock()
	m.upstreamRootCAs = pool
	if m.upstreamTr != nil {
		m.upstreamTr.CloseIdleConnections()
		m.upstreamTr = nil
		m.transportKey = ""
	}
}

func (m *Manager) getUpstreamTransport() *http.Transport {
	up := m.upstreamProxyAddr()
	insecure := m.store.Get().MitmInsecureUpstream
	key := fmt.Sprintf("%s|insecure=%v", up, insecure)

	m.transportMu.Lock()
	defer m.transportMu.Unlock()
	if m.upstreamTr != nil && m.transportKey == key {
		return m.upstreamTr
	}
	if m.upstreamTr != nil {
		m.upstreamTr.CloseIdleConnections()
	}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: insecure,
			RootCAs:            m.upstreamRootCAs,
		},
		ForceAttemptHTTP2:     false,
		DisableCompression:    true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}
	if up != "" {
		proxyURL := &url.URL{Scheme: "http", Host: up}
		tr.Proxy = http.ProxyURL(proxyURL)
	}
	m.upstreamTr = tr
	m.transportKey = key
	return tr
}

func (m *Manager) shouldDecryptHost(host string, st config.Settings) bool {
	h := strings.ToLower(stripPort(host))
	if h == "" {
		return false
	}
	mode := EffectiveDecryptMode(st)

	// User-configured denylist always forces passthrough (safe bypass)
	for _, pat := range st.MitmDenylist {
		if matchHostPattern(h, pat) {
			return false
		}
	}

	switch mode {
	case "all":
		return true
	case "smart":
		// Explicit user allowlist overrides built-in smart bypass
		for _, pat := range st.MitmAllowlist {
			if matchHostPattern(h, pat) {
				return true
			}
		}
		if MatchesSmartBypass(h) {
			return false
		}
		return true
	default: // "allowlist"
		for _, pat := range st.MitmAllowlist {
			if matchHostPattern(h, pat) {
				return true
			}
		}
		return false
	}
}

func (m *Manager) activeTunnelCount() int {
	m.tunnelsMu.Lock()
	defer m.tunnelsMu.Unlock()
	total := 0
	for _, set := range m.tunnels {
		total += len(set)
	}
	return total
}

func (m *Manager) registerTunnel(t *activeTunnel) {
	h := strings.ToLower(strings.TrimSpace(t.host))
	if h == "" {
		return
	}
	m.tunnelsMu.Lock()
	defer m.tunnelsMu.Unlock()
	if m.tunnels == nil {
		m.tunnels = make(map[string]map[*activeTunnel]struct{})
	}
	if m.tunnels[h] == nil {
		m.tunnels[h] = make(map[*activeTunnel]struct{})
	}
	m.tunnels[h][t] = struct{}{}
}

func (m *Manager) unregisterTunnel(t *activeTunnel) {
	h := strings.ToLower(strings.TrimSpace(t.host))
	m.tunnelsMu.Lock()
	defer m.tunnelsMu.Unlock()
	if set, ok := m.tunnels[h]; ok {
		delete(set, t)
		if len(set) == 0 {
			delete(m.tunnels, h)
		}
	}
}

func (m *Manager) registerDecryptedConn(host string, c net.Conn) {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || c == nil {
		return
	}
	m.tunnelsMu.Lock()
	defer m.tunnelsMu.Unlock()
	if m.decryptedConns == nil {
		m.decryptedConns = make(map[string]map[net.Conn]struct{})
	}
	if m.decryptedConns[h] == nil {
		m.decryptedConns[h] = make(map[net.Conn]struct{})
	}
	m.decryptedConns[h][c] = struct{}{}
}

func (m *Manager) unregisterDecryptedConn(host string, c net.Conn) {
	h := strings.ToLower(strings.TrimSpace(host))
	m.tunnelsMu.Lock()
	defer m.tunnelsMu.Unlock()
	if set, ok := m.decryptedConns[h]; ok {
		delete(set, c)
		if len(set) == 0 {
			delete(m.decryptedConns, h)
		}
	}
}

// ClosePassthroughMatching terminates all active HTTPS passthrough tunnels matching pattern
// so browsers immediately open fresh connections that pick up newly enabled HTTPS decryption.
func (m *Manager) ClosePassthroughMatching(pattern string) int {
	p := strings.ToLower(strings.TrimSpace(pattern))
	if p == "" {
		return 0
	}
	var toClose []*activeTunnel
	m.tunnelsMu.Lock()
	for h, set := range m.tunnels {
		if matchHostPattern(h, p) {
			for t := range set {
				toClose = append(toClose, t)
			}
		}
	}
	m.tunnelsMu.Unlock()
	for _, t := range toClose {
		t.Close()
	}
	return len(toClose)
}

// CloseDecryptedMatching closes active MITM TLS connections matching pattern so re-locking a host takes effect immediately.
func (m *Manager) CloseDecryptedMatching(pattern string) int {
	p := strings.ToLower(strings.TrimSpace(pattern))
	if p == "" {
		return 0
	}
	var toClose []net.Conn
	m.tunnelsMu.Lock()
	for h, set := range m.decryptedConns {
		if matchHostPattern(h, p) {
			for c := range set {
				toClose = append(toClose, c)
			}
		}
	}
	m.tunnelsMu.Unlock()
	for _, c := range toClose {
		_ = c.Close()
	}
	return len(toClose)
}

// ReconcileActiveTunnels closes any active passthrough tunnel whose host should now be decrypted
// (and any active decrypted connection whose host should now pass through).
func (m *Manager) ReconcileActiveTunnels(st config.Settings) int {
	var closeTunnels []*activeTunnel
	var closeDecrypted []net.Conn
	m.tunnelsMu.Lock()
	for h, set := range m.tunnels {
		if m.shouldDecryptHost(h, st) {
			for t := range set {
				closeTunnels = append(closeTunnels, t)
			}
		}
	}
	for h, set := range m.decryptedConns {
		if !m.shouldDecryptHost(h, st) {
			for c := range set {
				closeDecrypted = append(closeDecrypted, c)
			}
		}
	}
	m.tunnelsMu.Unlock()
	for _, t := range closeTunnels {
		t.Close()
	}
	for _, c := range closeDecrypted {
		_ = c.Close()
	}
	return len(closeTunnels) + len(closeDecrypted)
}

func (m *Manager) closeAllActiveTunnels() {
	var closeTunnels []*activeTunnel
	var closeDecrypted []net.Conn
	m.tunnelsMu.Lock()
	for _, set := range m.tunnels {
		for t := range set {
			closeTunnels = append(closeTunnels, t)
		}
	}
	for _, set := range m.decryptedConns {
		for c := range set {
			closeDecrypted = append(closeDecrypted, c)
		}
	}
	m.tunnelsMu.Unlock()
	for _, t := range closeTunnels {
		t.Close()
	}
	for _, c := range closeDecrypted {
		_ = c.Close()
	}
}

func matchHostPattern(host, pattern string) bool {
	p := strings.ToLower(strings.TrimSpace(pattern))
	if p == "" {
		return false
	}
	if p == "*" {
		return true
	}
	if strings.HasPrefix(p, "*.") {
		suffix := strings.TrimPrefix(p, "*.")
		return host == suffix || strings.HasSuffix(host, "."+suffix)
	}
	if strings.Contains(p, "*") {
		rx := wildcardToRegexp(p)
		return rx.MatchString(host)
	}
	return host == p
}

func matchURLPattern(rawURL, pattern string) bool {
	p := strings.TrimSpace(pattern)
	if p == "" || p == "*" {
		return true
	}
	if strings.Contains(p, "*") {
		return wildcardToRegexp(p).MatchString(rawURL)
	}
	return strings.Contains(strings.ToLower(rawURL), strings.ToLower(p))
}

func wildcardToRegexp(pattern string) *regexp.Regexp {
	parts := strings.Split(pattern, "*")
	for i, part := range parts {
		parts[i] = regexp.QuoteMeta(part)
	}
	re, err := regexp.Compile("(?i)" + strings.Join(parts, ".*"))
	if err != nil {
		return regexp.MustCompile("(?i)" + regexp.QuoteMeta(pattern))
	}
	return re
}

func (m *Manager) serveProxyHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		m.handleConnect(w, r)
		return
	}

	hostOnly := strings.ToLower(stripPort(r.Host))
	if hostOnly == "ferry.ca" || hostOnly == "ca.ferry" || hostOnly == "liteproxy.ca" || hostOnly == "chls.pro" {
		m.serveMagicCAPortal(w, r)
		return
	}

	// Plain HTTP proxy request
	scheme := "http"
	fullURL := r.URL.String()
	if !r.URL.IsAbs() {
		fullURL = scheme + "://" + r.Host + r.URL.RequestURI()
	}
	r.URL, _ = url.Parse(fullURL)

	resp, streamMode, err := m.executeHTTPTransaction(r, scheme, r.RemoteAddr)
	if err != nil {
		http.Error(w, "Ferry MITM error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	copyResponseHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	if streamMode {
		if err := copyWithFlush(w, resp.Body); err != nil {
			panic(http.ErrAbortHandler)
		}
	} else {
		if _, err := io.Copy(w, resp.Body); err != nil {
			panic(http.ErrAbortHandler)
		}
	}
}

func (m *Manager) serveMagicCAPortal(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, ".crt") || strings.HasSuffix(r.URL.Path, ".pem") || strings.Contains(r.URL.Path, "ssl") {
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Header().Set("Content-Disposition", `attachment; filename="Ferry-Root-CA.crt"`)
		_, _ = w.Write(m.ca.CertPEM())
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, BuildCAPortalHTML(m.ca.Fingerprint(), m.store.Get().MitmPort, LANAddresses()))
}

func (m *Manager) handleConnect(w http.ResponseWriter, r *http.Request) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return
	}
	clientConn, clientBuf, err := hj.Hijack()
	if err != nil {
		return
	}

	targetAddr := r.Host
	if !strings.Contains(targetAddr, ":") {
		targetAddr += ":443"
	}

	_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

	var br *bufio.Reader
	if clientBuf != nil && clientBuf.Reader != nil {
		br = clientBuf.Reader
	} else {
		br = bufio.NewReader(clientConn)
	}
	peekedConn := &bufferedConn{Conn: clientConn, r: br}

	// Sniff first byte inside CONNECT tunnel:
	//   - 0x16 => TLS ClientHello (HTTPS decrypt or passthrough)
	//   - HTTP/1.x verb => plaintext HTTP forwarded over CONNECT (e.g. Mihomo TUN -> http outbound)
	//   - anything else / server-speaks-first timeout => transparent raw TCP passthrough
	_ = clientConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	first, peekErr := br.Peek(1)
	_ = clientConn.SetReadDeadline(time.Time{})
	if peekErr != nil {
		if ne, ok := peekErr.(net.Error); ok && ne.Timeout() {
			m.handlePassthroughEstablished(peekedConn, targetAddr, r.RemoteAddr, "tcp")
			return
		}
		_ = clientConn.Close()
		return
	}

	if first[0] != 0x16 {
		_ = clientConn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		head, _ := br.Peek(4)
		_ = clientConn.SetReadDeadline(time.Time{})
		if looksLikeHTTPMethod(head) {
			m.servePlainHTTPInTunnel(clientConn, br, targetAddr, r.RemoteAddr)
			return
		}
		m.handlePassthroughEstablished(peekedConn, targetAddr, r.RemoteAddr, "tcp")
		return
	}

	st := m.store.Get()
	if !m.shouldDecryptHost(targetAddr, st) {
		m.handlePassthroughEstablished(peekedConn, targetAddr, r.RemoteAddr, "https")
		return
	}

	hostName := stripPort(targetAddr)
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			sni := hello.ServerName
			if sni == "" {
				sni = hostName
			}
			return m.ca.CertForHost(sni)
		},
	}

	tlsConn := tls.Server(peekedConn, tlsCfg)
	if err := tlsConn.Handshake(); err != nil {
		_ = tlsConn.Close()
		id, seq := m.flows.NextID()
		m.flows.Save(&FlowRecord{
			ID:        id,
			Seq:       seq,
			StartedAt: time.Now().UnixMilli(),
			ClientIP:  stripPort(r.RemoteAddr),
			Scheme:    "https",
			Method:    "TLS",
			Host:      hostName,
			Path:      "/",
			URL:       "https://" + hostName,
			Decrypted: true,
			Error:     "TLS 握手失败（客户端可能未信任 CA 或启用了 SSL Pinning）: " + err.Error(),
		})
		return
	}
	defer tlsConn.Close()
	m.registerDecryptedConn(hostName, tlsConn)
	defer m.unregisterDecryptedConn(hostName, tlsConn)

	reader := bufio.NewReader(tlsConn)
	for {
		_ = tlsConn.SetReadDeadline(time.Now().Add(60 * time.Second))
		req, err := http.ReadRequest(reader)
		if err != nil {
			return
		}
		_ = tlsConn.SetReadDeadline(time.Time{})

		reqHost := req.Host
		if reqHost == "" {
			reqHost = targetAddr
		}
		req.URL.Scheme = "https"
		req.URL.Host = reqHost
		req.RequestURI = ""

		resp, streamMode, txErr := m.executeHTTPTransaction(req, "https", r.RemoteAddr)
		if txErr != nil {
			errResp := &http.Response{
				StatusCode: http.StatusBadGateway,
				ProtoMajor: 1,
				ProtoMinor: 1,
				Header:     http.Header{"Content-Type": []string{"text/plain; charset=utf-8"}},
				Body:       io.NopCloser(strings.NewReader("Ferry MITM error: " + txErr.Error())),
			}
			_ = errResp.Write(tlsConn)
			return
		}
		closeAfter := writeRawHTTPResponse(tlsConn, req, resp, streamMode)
		_ = resp.Body.Close()
		if closeAfter {
			return
		}
	}
}

func looksLikeHTTPMethod(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	switch string(b[:4]) {
	case "GET ", "POST", "PUT ", "HEAD", "DELE", "OPTI", "PATC", "TRAC":
		return true
	default:
		return false
	}
}

func (m *Manager) servePlainHTTPInTunnel(clientConn net.Conn, reader *bufio.Reader, targetAddr, remoteAddr string) {
	defer clientConn.Close()
	_, targetPort, _ := net.SplitHostPort(targetAddr)

	for {
		_ = clientConn.SetReadDeadline(time.Now().Add(60 * time.Second))
		req, err := http.ReadRequest(reader)
		if err != nil {
			return
		}
		_ = clientConn.SetReadDeadline(time.Time{})

		reqHost := strings.TrimSpace(req.Host)
		if reqHost == "" {
			reqHost = targetAddr
		} else if !strings.Contains(reqHost, ":") && targetPort != "" && targetPort != "80" && targetPort != "443" {
			reqHost = net.JoinHostPort(reqHost, targetPort)
		}

		hostOnly := strings.ToLower(stripPort(reqHost))
		if hostOnly == "ferry.ca" || hostOnly == "ca.ferry" || hostOnly == "liteproxy.ca" || hostOnly == "chls.pro" {
			var body []byte
			ct := "text/html; charset=utf-8"
			if strings.HasSuffix(req.URL.Path, ".crt") || strings.HasSuffix(req.URL.Path, ".pem") || strings.Contains(req.URL.Path, "ssl") {
				body = m.ca.CertPEM()
				ct = "application/x-x509-ca-cert"
			} else {
				body = []byte(BuildCAPortalHTML(m.ca.Fingerprint(), m.store.Get().MitmPort, LANAddresses()))
			}
			resp := &http.Response{
				StatusCode:    http.StatusOK,
				ProtoMajor:    1,
				ProtoMinor:    1,
				Header:        http.Header{"Content-Type": []string{ct}},
				Body:          io.NopCloser(bytes.NewReader(body)),
				ContentLength: int64(len(body)),
			}
			_ = resp.Write(clientConn)
			_ = resp.Body.Close()
			if req.Close {
				return
			}
			continue
		}

		req.URL.Scheme = "http"
		req.URL.Host = reqHost
		req.Host = reqHost
		req.RequestURI = ""

		resp, streamMode, txErr := m.executeHTTPTransaction(req, "http", remoteAddr)
		if txErr != nil {
			errResp := &http.Response{
				StatusCode: http.StatusBadGateway,
				ProtoMajor: 1,
				ProtoMinor: 1,
				Header:     http.Header{"Content-Type": []string{"text/plain; charset=utf-8"}},
				Body:       io.NopCloser(strings.NewReader("Ferry MITM error: " + txErr.Error())),
			}
			_ = errResp.Write(clientConn)
			return
		}
		closeAfter := writeRawHTTPResponse(clientConn, req, resp, streamMode)
		_ = resp.Body.Close()
		if closeAfter {
			return
		}
	}
}

func (m *Manager) handlePassthroughEstablished(clientConn net.Conn, targetAddr, remoteAddr, scheme string) {
	defer clientConn.Close()
	started := time.Now()
	id, seq := m.flows.NextID()
	hostName := stripPort(targetAddr)
	if scheme == "" {
		scheme = "https"
	}

	pathHint := "（未解密直通，点击可加入白名单）"
	if scheme == "tcp" {
		pathHint = "（原始 TCP 直通隧道）"
	}
	rec := &FlowRecord{
		ID:         id,
		Seq:        seq,
		StartedAt:  started.UnixMilli(),
		ClientIP:   stripPort(remoteAddr),
		Scheme:     scheme,
		Method:     "CONNECT",
		Host:       hostName,
		Path:       pathHint,
		URL:        scheme + "://" + targetAddr,
		StatusCode: 200,
		Decrypted:  false,
	}

	upstreamConn, err := m.dialTunnelUpstream(targetAddr)
	if err != nil {
		rec.StatusCode = 502
		rec.Error = err.Error()
		rec.DurationMs = time.Since(started).Milliseconds()
		m.flows.Save(rec)
		return
	}
	defer upstreamConn.Close()

	tun := &activeTunnel{
		host:         strings.ToLower(hostName),
		clientConn:   clientConn,
		upstreamConn: upstreamConn,
	}
	m.registerTunnel(tun)
	defer m.unregisterTunnel(tun)

	m.flows.Save(rec)

	var upBytes, downBytes int64
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		n, _ := io.Copy(upstreamConn, clientConn)
		upBytes = n
		if tc, ok := upstreamConn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		n, _ := io.Copy(clientConn, upstreamConn)
		downBytes = n
		if tc, ok := clientConn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	wg.Wait()

	rec.ReqSize = upBytes
	rec.RespSize = downBytes
	rec.DurationMs = time.Since(started).Milliseconds()
	m.flows.Save(rec)
}

func (m *Manager) dialTunnelUpstream(targetAddr string) (net.Conn, error) {
	up := m.upstreamProxyAddr()
	if up == "" {
		return net.DialTimeout("tcp", targetAddr, 15*time.Second)
	}
	conn, err := net.DialTimeout("tcp", up, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("connect upstream mihomo %s: %w", up, err)
	}
	reqLine := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", targetAddr, targetAddr)
	if _, err := conn.Write([]byte(reqLine)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = conn.Close()
		return nil, fmt.Errorf("upstream CONNECT rejected: %s", resp.Status)
	}
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

type bufferedConn struct {
	net.Conn
	r io.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }

func (m *Manager) executeHTTPTransaction(req *http.Request, scheme, remoteAddr string) (*http.Response, bool, error) {
	started := time.Now()
	id, seq := m.flows.NextID()
	st := m.store.Get()

	fullURL := req.URL.String()
	hostName := stripPort(req.Host)
	if hostName == "" {
		hostName = stripPort(req.URL.Host)
	}

	// Collect matched enabled rules before reading bodies so streaming & large uploads bypass buffering.
	var mockRule *config.MitmRule
	var rewriteRules []config.MitmRule
	var bpReqRule *config.MitmRule
	var bpRespRule *config.MitmRule
	hasRespReplace := false

	for i := range st.MitmRules {
		rule := st.MitmRules[i]
		if !rule.Enabled {
			continue
		}
		if rule.Method != "" && !strings.EqualFold(rule.Method, req.Method) {
			continue
		}
		if !matchURLPattern(fullURL, rule.URLPattern) {
			continue
		}
		switch rule.Action {
		case "map_local":
			if mockRule == nil {
				cp := rule
				mockRule = &cp
			}
		case "rewrite":
			rewriteRules = append(rewriteRules, rule)
			if rule.ReplaceFind != "" {
				hasRespReplace = true
			}
		case "breakpoint":
			ph := strings.ToLower(strings.TrimSpace(rule.Phase))
			if ph == "" || ph == "both" || ph == "request" {
				if bpReqRule == nil {
					cp := rule
					bpReqRule = &cp
				}
			}
			if ph == "" || ph == "both" || ph == "response" {
				if bpRespRule == nil {
					cp := rule
					bpRespRule = &cp
				}
			}
		}
	}

	rec := &FlowRecord{
		ID:         id,
		Seq:        seq,
		StartedAt:  started.UnixMilli(),
		ClientIP:   stripPort(remoteAddr),
		Scheme:     scheme,
		Method:     req.Method,
		Host:       hostName,
		Path:       req.URL.RequestURI(),
		URL:        fullURL,
		Decrypted:  true,
		ReqHeaders: flattenHeaders(req.Header),
	}

	// 1. Apply Rewrite rules on request headers.
	for _, rr := range rewriteRules {
		for k, v := range rr.SetReqHeaders {
			if v == "" {
				req.Header.Del(k)
			} else {
				req.Header.Set(k, v)
			}
			rec.Modified = true
			rec.RuleAction = "rewrite"
			rec.RuleName = rr.Name
		}
	}

	// 2. Prepare request body (lossless streaming by default; bounded probe only when request breakpoint is active).
	reqCapLimit := captureLimitForContentType(req.Header.Get("Content-Type"))
	var outReqBody io.ReadCloser
	var outReqLen int64 = req.ContentLength
	var reqStreamCap *captureReadCloser

	hasReqBody := req.Body != nil && req.Body != http.NoBody && req.ContentLength != 0
	if bpReqRule != nil {
		var reqBodyBytes []byte
		var reqExceeded bool
		if hasReqBody {
			var reqReadErr error
			reqBodyBytes, reqExceeded, reqReadErr = readUpTo(req.Body, maxProcessBodyBytes)
			if reqReadErr != nil {
				_ = req.Body.Close()
				rec.StatusCode = 400
				rec.Error = "读取请求体中断: " + reqReadErr.Error()
				rec.DurationMs = time.Since(started).Milliseconds()
				m.flows.Save(rec)
				return nil, false, fmt.Errorf("read request body: %w", reqReadErr)
			}
			if !reqExceeded {
				_ = req.Body.Close()
			}
		} else if req.Body != nil {
			_ = req.Body.Close()
		}

		bpPreview := reqBodyBytes
		if reqExceeded && len(bpPreview) > maxProcessBodyBytes {
			bpPreview = bpPreview[:maxProcessBodyBytes]
		}
		dec := m.bps.Wait(PendingBreakpoint{
			FlowID:   id,
			RuleName: bpReqRule.Name,
			Phase:    "request",
			Method:   req.Method,
			URL:      fullURL,
			Headers:  flattenHeaders(req.Header),
			Body:     string(bpPreview),
		})
		if dec.Action == "abort" {
			if reqExceeded && req.Body != nil {
				_ = req.Body.Close()
			}
			rec.ReqHeaders = flattenHeaders(req.Header)
			rec.ReqBody = formatBodyForStoreWithSize(bpPreview, int64(len(bpPreview)), reqExceeded)
			rec.ReqSize = int64(len(bpPreview))
			rec.ReqTruncated = reqExceeded || len(bpPreview) > maxCaptureBodyBytes
			rec.StatusCode = 499
			rec.Error = "断点手动中止请求"
			rec.RuleAction = "breakpoint"
			rec.RuleName = bpReqRule.Name
			rec.DurationMs = time.Since(started).Milliseconds()
			m.flows.Save(rec)
			return nil, false, fmt.Errorf("aborted by request breakpoint")
		}
		bodyEdited := false
		if dec.Action == "resume" {
			if dec.Headers != nil {
				req.Header = mapToHeader(dec.Headers)
				rec.Modified = true
			}
			if dec.Body != nil {
				if reqExceeded && req.Body != nil {
					_ = req.Body.Close()
				}
				reqBodyBytes = []byte(*dec.Body)
				reqExceeded = false
				bodyEdited = true
				rec.Modified = true
			}
			rec.RuleAction = "breakpoint"
			rec.RuleName = bpReqRule.Name
		}

		if reqExceeded && !bodyEdited && hasReqBody {
			// Seamless zero-truncation fallback for >4 MiB uploads when breakpoint did not replace body.
			stitched := &multiReadCloser{
				Reader: io.MultiReader(bytes.NewReader(reqBodyBytes), req.Body),
				closer: req.Body,
			}
			reqStreamCap = newCaptureReadCloser(stitched, reqCapLimit, req.ContentLength, nil)
			outReqBody = reqStreamCap
			outReqLen = req.ContentLength
		} else {
			outReqBody = io.NopCloser(bytes.NewReader(reqBodyBytes))
			outReqLen = int64(len(reqBodyBytes))
			rec.ReqBody = formatBodyForStoreWithSize(reqBodyBytes, outReqLen, len(reqBodyBytes) > maxCaptureBodyBytes)
			rec.ReqSize = outReqLen
			rec.ReqTruncated = len(reqBodyBytes) > maxCaptureBodyBytes
		}
	} else if mockRule != nil {
		if hasReqBody {
			probe, exceeded, _ := readUpTo(req.Body, int64(reqCapLimit))
			_ = req.Body.Close()
			total := int64(len(probe))
			if exceeded && req.ContentLength > total {
				total = req.ContentLength
			}
			rec.ReqBody = formatBodyForStoreWithSize(probe, total, exceeded)
			rec.ReqSize = total
			rec.ReqTruncated = exceeded || total > int64(maxCaptureBodyBytes)
		} else if req.Body != nil {
			_ = req.Body.Close()
		}
	} else if hasReqBody {
		// Stream request body straight to upstream with zero buffering beyond the preview cap.
		reqStreamCap = newCaptureReadCloser(req.Body, reqCapLimit, req.ContentLength, nil)
		outReqBody = reqStreamCap
		outReqLen = req.ContentLength
	} else {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		outReqBody = nil
		outReqLen = 0
	}

	rec.ReqHeaders = flattenHeaders(req.Header)

	finalizeReqCapture := func() {
		if reqStreamCap == nil {
			return
		}
		capBytes, total, trunc, _ := reqStreamCap.Snapshot()
		rec.ReqSize = total
		rec.ReqBody = formatBodyForStoreWithSize(capBytes, total, trunc)
		rec.ReqTruncated = trunc || total > int64(maxCaptureBodyBytes)
	}

	// 3. Map Local Mock OR forward upstream via pooled Transport.
	if mockRule != nil {
		if mockRule.DelayMs > 0 {
			time.Sleep(time.Duration(mockRule.DelayMs) * time.Millisecond)
		}
		status := mockRule.MockStatus
		if status <= 0 {
			status = http.StatusOK
		}
		hdr := http.Header{}
		hdr.Set("Content-Type", "application/json; charset=utf-8")
		for k, v := range mockRule.MockHeaders {
			hdr.Set(k, v)
		}
		respBodyBytes := []byte(mockRule.MockBody)
		resp := &http.Response{
			StatusCode:    status,
			Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
			Proto:         "HTTP/1.1",
			ProtoMajor:    1,
			ProtoMinor:    1,
			Header:        hdr,
			ContentLength: int64(len(respBodyBytes)),
		}
		rec.Modified = true
		rec.RuleAction = "map_local"
		rec.RuleName = mockRule.Name

		return m.finalizeBufferedResponse(req, started, rec, resp, respBodyBytes, false, rewriteRules, bpRespRule, fullURL)
	}

	outReq := req.Clone(req.Context())
	outReq.RequestURI = ""
	outReq.Header = req.Header.Clone()
	stripHopByHopHeaders(outReq.Header)
	needsRespBodyMutation := hasRespReplace || bpRespRule != nil
	// Request gzip only when inspecting/mutating non-streaming responses and client did not already accept gzip.
	if needsRespBodyMutation && !isStreamingRequest(req) {
		if enc := outReq.Header.Get("Accept-Encoding"); enc != "" && !strings.Contains(strings.ToLower(enc), "gzip") {
			outReq.Header.Set("Accept-Encoding", "gzip")
		}
	}
	outReq.Body = outReqBody
	outReq.ContentLength = outReqLen
	if outReqLen >= 0 {
		outReq.TransferEncoding = nil
	}

	tr := m.getUpstreamTransport()
	upResp, err := tr.RoundTrip(outReq)
	finalizeReqCapture()
	if err != nil {
		if reqStreamCap != nil {
			_ = reqStreamCap.Close()
		}
		rec.StatusCode = 502
		rec.Error = err.Error()
		rec.DurationMs = time.Since(started).Milliseconds()
		m.flows.Save(rec)
		return nil, false, err
	}

	// Responses with no allowed body (HEAD, 1xx, 204, 304) finish immediately.
	if !bodyAllowedForResponse(req.Method, upResp.StatusCode) {
		_ = upResp.Body.Close()
		m.applyRespHeaderRewrites(rec, upResp, rewriteRules)
		stripHopByHopHeaders(upResp.Header)
		upResp.Body = http.NoBody
		rec.StatusCode = upResp.StatusCode
		rec.ContentType = upResp.Header.Get("Content-Type")
		rec.RespHeaders = flattenHeaders(upResp.Header)
		rec.RespSize = 0
		rec.DurationMs = time.Since(started).Milliseconds()
		m.flows.Save(rec)
		return upResp, false, nil
	}

	// Determine whether to stream directly without buffering the response body.
	streamDirect := isStreamingResponse(req, upResp) ||
		!needsRespBodyMutation ||
		upResp.ContentLength > maxProcessBodyBytes

	if streamDirect {
		m.applyRespHeaderRewrites(rec, upResp, rewriteRules)
		return m.wrapStreamingResponse(started, rec, upResp, upResp.Body, upResp.ContentLength), true, nil
	}

	// Body-mutating rule (ReplaceFind or response breakpoint) on non-streaming <=4 MiB candidate:
	// probe up to maxProcessBodyBytes; if actual payload overflows 4 MiB, seamlessly stitch & stream with zero truncation.
	rawRespBytes, respExceeded, respReadErr := readUpTo(upResp.Body, maxProcessBodyBytes)
	if respReadErr != nil {
		_ = upResp.Body.Close()
		rec.StatusCode = 502
		rec.Error = "上游响应体读取中断: " + respReadErr.Error()
		rec.DurationMs = time.Since(started).Milliseconds()
		m.flows.Save(rec)
		return nil, false, fmt.Errorf("read upstream response body: %w", respReadErr)
	}
	if respExceeded {
		m.applyRespHeaderRewrites(rec, upResp, rewriteRules)
		stitched := &multiReadCloser{
			Reader: io.MultiReader(bytes.NewReader(rawRespBytes), upResp.Body),
			closer: upResp.Body,
		}
		return m.wrapStreamingResponse(started, rec, upResp, stitched, upResp.ContentLength), true, nil
	}
	_ = upResp.Body.Close()

	// Transparently decompress gzip so Rewrite/Breakpoint inspect plaintext JSON/HTML,
	// falling back to untouched gzip wire bytes if decompressed payload exceeds 4 MiB.
	var previewOverride []byte
	gzipOverflow := false
	if strings.EqualFold(strings.TrimSpace(upResp.Header.Get("Content-Encoding")), "gzip") && len(rawRespBytes) > 0 {
		if gz, err := gzip.NewReader(bytes.NewReader(rawRespBytes)); err == nil {
			plain, gzExceeded, err2 := readUpTo(gz, maxProcessBodyBytes)
			_ = gz.Close()
			if err2 == nil && !gzExceeded {
				rawRespBytes = plain
				upResp.Header.Del("Content-Encoding")
			} else if gzExceeded {
				gzipOverflow = true
				previewOverride = plain
			}
		}
	}

	if gzipOverflow {
		// Preserve full lossless gzip wire bytes while keeping capped plaintext preview.
		m.applyRespHeaderRewrites(rec, upResp, rewriteRules)
		stripHopByHopHeaders(upResp.Header)
		upResp.Header.Del("Transfer-Encoding")
		upResp.Header.Set("Content-Length", strconv.Itoa(len(rawRespBytes)))
		upResp.ContentLength = int64(len(rawRespBytes))
		upResp.Body = io.NopCloser(bytes.NewReader(rawRespBytes))

		rec.StatusCode = upResp.StatusCode
		rec.ContentType = upResp.Header.Get("Content-Type")
		rec.RespHeaders = flattenHeaders(upResp.Header)
		rec.RespBody = formatBodyForStoreWithSize(previewOverride, int64(len(previewOverride)), true)
		rec.RespSize = int64(len(rawRespBytes))
		rec.RespTruncated = true
		rec.DurationMs = time.Since(started).Milliseconds()
		m.flows.Save(rec)
		return upResp, false, nil
	}

	return m.finalizeBufferedResponse(req, started, rec, upResp, rawRespBytes, false, rewriteRules, bpRespRule, fullURL)
}

func (m *Manager) applyRespHeaderRewrites(rec *FlowRecord, resp *http.Response, rewriteRules []config.MitmRule) {
	for _, rr := range rewriteRules {
		if rr.DelayMs > 0 {
			time.Sleep(time.Duration(rr.DelayMs) * time.Millisecond)
		}
		for k, v := range rr.SetRespHeaders {
			if v == "" {
				resp.Header.Del(k)
			} else {
				resp.Header.Set(k, v)
			}
			rec.Modified = true
			rec.RuleAction = "rewrite"
			rec.RuleName = rr.Name
		}
	}
}

func (m *Manager) wrapStreamingResponse(started time.Time, rec *FlowRecord, resp *http.Response, src io.ReadCloser, expectedLen int64) *http.Response {
	stripHopByHopHeaders(resp.Header)
	ct := resp.Header.Get("Content-Type")
	isGzip := strings.EqualFold(strings.TrimSpace(resp.Header.Get("Content-Encoding")), "gzip")
	capLimit := captureLimitForContentType(ct)

	rec.StatusCode = resp.StatusCode
	rec.ContentType = ct
	rec.RespHeaders = flattenHeaders(resp.Header)
	if expectedLen >= 0 {
		rec.RespSize = expectedLen
	}
	// Publish live metadata immediately so long-lived SSE / large downloads appear right away.
	m.flows.Save(rec)

	baseRec := *rec
	baseRec.ReqHeaders = cloneMap(rec.ReqHeaders)
	baseRec.RespHeaders = cloneMap(rec.RespHeaders)

	resp.Body = newCaptureReadCloser(src, capLimit, expectedLen, func(captured []byte, total int64, truncated bool) {
		finalRec := baseRec
		finalRec.ReqHeaders = cloneMap(baseRec.ReqHeaders)
		finalRec.RespHeaders = cloneMap(baseRec.RespHeaders)
		finalRec.RespSize = total
		finalRec.DurationMs = time.Since(started).Milliseconds()

		preview := captured
		previewTrunc := truncated || total > int64(maxCaptureBodyBytes)
		if isGzip && len(captured) > 0 {
			if plain, ok := tryGunzipPrefix(captured, maxCaptureBodyBytes); ok {
				preview = plain
				if len(plain) >= maxCaptureBodyBytes {
					previewTrunc = true
				}
			}
		}
		finalRec.RespBody = formatBodyForStoreWithSize(preview, total, previewTrunc)
		finalRec.RespTruncated = previewTrunc
		m.flows.Save(&finalRec)
	})
	return resp
}

func (m *Manager) finalizeBufferedResponse(
	req *http.Request,
	started time.Time,
	rec *FlowRecord,
	resp *http.Response,
	respBodyBytes []byte,
	respTrunc bool,
	rewriteRules []config.MitmRule,
	bpRespRule *config.MitmRule,
	fullURL string,
) (*http.Response, bool, error) {
	// 4. Apply Rewrite rules on response headers & body.
	for _, rr := range rewriteRules {
		if rr.DelayMs > 0 {
			time.Sleep(time.Duration(rr.DelayMs) * time.Millisecond)
		}
		for k, v := range rr.SetRespHeaders {
			if v == "" {
				resp.Header.Del(k)
			} else {
				resp.Header.Set(k, v)
			}
			rec.Modified = true
			rec.RuleAction = "rewrite"
			rec.RuleName = rr.Name
		}
		if rr.ReplaceFind != "" {
			replaced := strings.ReplaceAll(string(respBodyBytes), rr.ReplaceFind, rr.ReplaceWith)
			if replaced != string(respBodyBytes) {
				respBodyBytes = []byte(replaced)
				rec.Modified = true
				rec.RuleAction = "rewrite"
				rec.RuleName = rr.Name
			}
		}
	}

	// 5. Response-phase Breakpoint.
	if bpRespRule != nil {
		dec := m.bps.Wait(PendingBreakpoint{
			FlowID:     rec.ID,
			RuleName:   bpRespRule.Name,
			Phase:      "response",
			Method:     req.Method,
			URL:        fullURL,
			StatusCode: resp.StatusCode,
			Headers:    flattenHeaders(resp.Header),
			Body:       string(respBodyBytes),
		})
		if dec.Action == "abort" {
			rec.StatusCode = 499
			rec.Error = "断点手动中止响应"
			rec.RuleAction = "breakpoint"
			rec.RuleName = bpRespRule.Name
			rec.DurationMs = time.Since(started).Milliseconds()
			m.flows.Save(rec)
			return nil, false, fmt.Errorf("aborted by response breakpoint")
		}
		if dec.Action == "resume" {
			if dec.StatusCode > 0 {
				resp.StatusCode = dec.StatusCode
				resp.Status = fmt.Sprintf("%d %s", dec.StatusCode, http.StatusText(dec.StatusCode))
				rec.Modified = true
			}
			if dec.Headers != nil {
				resp.Header = mapToHeader(dec.Headers)
				rec.Modified = true
			}
			if dec.Body != nil {
				respBodyBytes = []byte(*dec.Body)
				rec.Modified = true
			}
			rec.RuleAction = "breakpoint"
			rec.RuleName = bpRespRule.Name
		}
	}

	stripHopByHopHeaders(resp.Header)
	resp.Header.Del("Transfer-Encoding")
	resp.Header.Set("Content-Length", strconv.Itoa(len(respBodyBytes)))
	resp.ContentLength = int64(len(respBodyBytes))
	resp.Body = io.NopCloser(bytes.NewReader(respBodyBytes))

	rec.StatusCode = resp.StatusCode
	rec.ContentType = resp.Header.Get("Content-Type")
	rec.RespHeaders = flattenHeaders(resp.Header)
	rec.RespSize = int64(len(respBodyBytes))
	rec.RespTruncated = respTrunc || len(respBodyBytes) > maxCaptureBodyBytes
	rec.RespBody = formatBodyForStoreWithSize(respBodyBytes, rec.RespSize, rec.RespTruncated)
	rec.DurationMs = time.Since(started).Milliseconds()
	m.flows.Save(rec)

	return resp, false, nil
}

func mapToHeader(m map[string]string) http.Header {
	h := http.Header{}
	for k, v := range m {
		if strings.TrimSpace(k) != "" {
			h.Set(k, v)
		}
	}
	return h
}

func copyResponseHeaders(dst, src http.Header) {
	for k, vals := range src {
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func stripHopByHopHeaders(h http.Header) {
	for _, k := range []string{
		"Connection",
		"Proxy-Connection",
		"Keep-Alive",
		"Proxy-Authenticate",
		"Proxy-Authorization",
		"Te",
		"Trailer",
		"Transfer-Encoding",
		"Upgrade",
	} {
		h.Del(k)
	}
}

// LANAddresses returns non-loopback IPv4 addresses for phone proxy setup.
func LANAddresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		nameLower := strings.ToLower(iface.Name)
		if strings.HasPrefix(nameLower, "utun") || strings.HasPrefix(nameLower, "tun") || strings.HasPrefix(nameLower, "docker") || strings.HasPrefix(nameLower, "veth") || strings.HasPrefix(nameLower, "rmnet") || strings.HasPrefix(nameLower, "ccmni") || strings.HasPrefix(nameLower, "dummy") || strings.HasPrefix(nameLower, "p2p") {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || (ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19)) {
				continue
			}
			out = append(out, ip4.String())
		}
	}
	return out
}

// BuildCAPortalHTML renders a clean mobile-friendly CA certificate installation page.
func BuildCAPortalHTML(fingerprint string, mitmPort int, lanIPs []string) string {
	ipHint := "电脑局域网 IP"
	if len(lanIPs) > 0 {
		ipHint = lanIPs[0]
	}
	return fmt.Sprintf(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Ferry 根证书安装</title>
<style>
  body { margin:0; font-family:-apple-system,BlinkMacSystemFont,"SF Pro Text",sans-serif; background:#f5f6f8; color:#1c1c1e; padding:24px 16px; }
  .card { max-width:520px; margin:0 auto; background:#fff; border-radius:14px; padding:22px; box-shadow:0 4px 20px rgba(0,0,0,0.06); border:1px solid rgba(0,0,0,0.06); }
  h1 { margin:0 0 8px; font-size:20px; }
  .muted { color:#6e6e73; font-size:13px; line-height:1.5; }
  .btn { display:block; text-align:center; margin:18px 0; padding:12px 16px; background:#007aff; color:#fff; border-radius:10px; text-decoration:none; font-weight:600; font-size:15px; }
  .step { background:#f7f8fa; border:1px solid rgba(0,0,0,0.07); border-radius:10px; padding:12px 14px; margin-top:12px; font-size:13px; line-height:1.6; }
  code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:12px; background:rgba(0,0,0,0.05); padding:2px 5px; border-radius:4px; word-break:break-all; }
</style>
</head>
<body>
<div class="card">
  <h1>Ferry 本地根证书</h1>
  <div class="muted">用于在局域网 HTTPS 抓包与接口调试。证书仅保存在本机，按 Apple 规范动态签发 365 天 SAN 站点证书。</div>
  <a class="btn" href="/ca.crt">下载并安装 Ferry-Root-CA.crt</a>
  <div class="step">
    <b>代理地址：</b><code>%s:%d</code><br/>
    <b>SHA-256 指纹：</b><code>%s</code>
  </div>
  <div class="step">
    <b>iOS 安装步骤（必须两步）：</b><br/>
    1. 用 Safari 点击上方蓝色按钮下载描述文件，前往 <b>设置 → 已下载描述文件</b> 点击安装。<br/>
    2. 前往 <b>设置 → 通用 → 关于本机 → 证书信任设置</b>，开启对 <b>Ferry Local Root CA</b> 的完全信任。
  </div>
  <div class="step">
    <b>Android 安装步骤：</b><br/>
    下载证书后前往 <b>设置 → 安全 / 加密与凭据 → 安装证书 → CA 证书</b> 选择下载的 <code>.crt</code> 文件（测试包需配置 network_security_config 信任用户证书）。
  </div>
</div>
</body>
</html>`, ipHint, mitmPort, fingerprint)
}

// Replay re-executes a captured HTTP/HTTPS request through the active MITM proxy so the new response
// appears live in the flow list.
func (m *Manager) Replay(ctx context.Context, flowID string) (int, error) {
	rec, ok := m.flows.Get(flowID)
	if !ok {
		return 0, fmt.Errorf("未找到抓包记录 %q", flowID)
	}
	if !rec.Decrypted && strings.EqualFold(rec.Method, "CONNECT") {
		return 0, fmt.Errorf("该记录是未解密直通隧道，请先点击域名旁的锁图标开启 HTTPS 解密")
	}
	if strings.TrimSpace(rec.URL) == "" {
		return 0, fmt.Errorf("该记录缺少请求 URL")
	}

	if rec.ReqTruncated || strings.HasPrefix(rec.ReqBody, "<binary payload:") {
		return 0, fmt.Errorf("该请求的 Body 为二进制或已被截断预览，为避免发送残缺数据已禁止直接重放")
	}
	st := m.store.Get()
	var bodyReader io.Reader
	if rec.ReqBody != "" {
		bodyReader = strings.NewReader(rec.ReqBody)
	}
	req, err := http.NewRequestWithContext(ctx, rec.Method, rec.URL, bodyReader)
	if err != nil {
		return 0, fmt.Errorf("构造重放请求失败: %w", err)
	}
	for k, v := range rec.ReqHeaders {
		lk := strings.ToLower(k)
		if lk == "host" || lk == "content-length" || lk == "connection" || lk == "proxy-connection" || lk == "transfer-encoding" {
			continue
		}
		req.Header.Set(k, v)
	}

	rootPool, _ := x509.SystemCertPool()
	if rootPool == nil {
		rootPool = x509.NewCertPool()
	}
	useOwnMitm := m.Status().Running && st.MitmPort > 0
	if useOwnMitm && m.ca != nil {
		rootPool.AppendCertsFromPEM(m.ca.CertPEM())
	}
	m.transportMu.Lock()
	if m.upstreamRootCAs != nil && !useOwnMitm {
		rootPool = m.upstreamRootCAs
	}
	m.transportMu.Unlock()
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			RootCAs:            rootPool,
			InsecureSkipVerify: st.MitmInsecureUpstream,
		},
	}
	if useOwnMitm {
		proxyURL := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", st.MitmPort)}
		tr.Proxy = http.ProxyURL(proxyURL)
	} else if st.MixedPort > 0 {
		proxyURL := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", st.MixedPort)}
		tr.Proxy = http.ProxyURL(proxyURL)
	}
	client := &http.Client{Transport: tr, Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("重放请求失败: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, nil
}
