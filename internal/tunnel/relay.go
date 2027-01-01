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
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxHTTPHeaderSniffBytes = 16 * 1024
	relayAuthTimeout        = 10 * time.Second
	relayOpenStreamTimeout  = 8 * time.Second
	maxConcurrentHandshakes = 64
	maxActiveSessions       = 128
	maxGlobalRelayStreams   = 2048
	maxTrackedNonces        = 16384
)

// RelayConfig configures a standalone or embedded ferry-relay server.
type RelayConfig struct {
	ControlAddr string      // e.g. ":19443" or "127.0.0.1:0"
	HTTPAddr    string      // optional HTTP ingress, e.g. ":18080" or "127.0.0.1:0"
	PublicHost  string      // optional public hostname/IP shown in TCP public_addr
	BaseDomain  string      // e.g. "tunnel.example.com" for subdomain routing
	Token       string      // required shared HMAC secret
	TLSCertFile string      // optional TLS cert file for control plane
	TLSKeyFile  string      // optional TLS key file for control plane
	TLSConfig   *tls.Config // optional prebuilt TLS config (takes precedence over files)
	TCPPortMin  int         // optional min allowed explicit TCP port (0 = unrestricted)
	TCPPortMax  int         // optional max allowed explicit TCP port (0 = unrestricted)
	Logger      func(format string, args ...any)
}

// RelayStats summarizes live ferry-relay server state.
type RelayStats struct {
	ControlAddr    string `json:"control_addr"`
	HTTPAddr       string `json:"http_addr,omitempty"`
	BaseDomain     string `json:"base_domain,omitempty"`
	ActiveSessions int    `json:"active_sessions"`
	HTTPRoutes     int    `json:"http_routes"`
	TCPListeners   int    `json:"tcp_listeners"`
	ActiveStreams  int64  `json:"active_streams"`
	BytesIn        int64  `json:"bytes_in"`
	BytesOut       int64  `json:"bytes_out"`
}

type relayHTTPRoute struct {
	subdomain string
	tunnelID  string
	session   *relayClientSession
}

type relayTCPRoute struct {
	tunnelID string
	port     int
	ln       net.Listener
	session  *relayClientSession
}

type relayClientSession struct {
	id         string
	deviceID   string
	deviceName string
	mux        atomic.Pointer[MuxSession]
	connected  time.Time

	mu        sync.Mutex
	httpSubs  map[string]string         // subdomain -> tunnelID
	tcpRoutes map[string]*relayTCPRoute // tunnelID -> listener
}

func (s *relayClientSession) getMux() *MuxSession {
	if s == nil {
		return nil
	}
	return s.mux.Load()
}

// RelayServer accepts authenticated Ferry clients and routes external HTTP & TCP traffic to them.
type RelayServer struct {
	cfg RelayConfig

	mu         sync.Mutex
	started    bool
	stopped    bool
	controlLn  net.Listener
	httpLn     net.Listener
	httpSrv    *http.Server
	httpPort   int
	sessions   map[string]*relayClientSession // sessionID -> session
	byDeviceID map[string]*relayClientSession // deviceID -> latest session
	httpRoutes map[string]*relayHTTPRoute     // subdomain -> route
	tcpByPort  map[int]*relayTCPRoute         // port -> route

	handshakeSem chan struct{}
	nonceMu      sync.Mutex
	usedNonces   map[string]int64

	activeStreams atomic.Int64
	bytesIn       atomic.Int64
	bytesOut      atomic.Int64
}

func NewRelayServer(cfg RelayConfig) (*RelayServer, error) {
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("ferry-relay requires a non-empty auth token")
	}
	if strings.TrimSpace(cfg.ControlAddr) == "" {
		cfg.ControlAddr = ":19443"
	}
	cfg.BaseDomain = strings.Trim(strings.ToLower(strings.TrimSpace(cfg.BaseDomain)), ".")
	return &RelayServer{
		cfg:          cfg,
		sessions:     make(map[string]*relayClientSession),
		byDeviceID:   make(map[string]*relayClientSession),
		httpRoutes:   make(map[string]*relayHTTPRoute),
		tcpByPort:    make(map[int]*relayTCPRoute),
		handshakeSem: make(chan struct{}, maxConcurrentHandshakes),
		usedNonces:   make(map[string]int64),
	}, nil
}

func (r *RelayServer) logf(format string, args ...any) {
	if r.cfg.Logger != nil {
		r.cfg.Logger(format, args...)
	}
}

func (r *RelayServer) Start() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return nil
	}

	var ctrlLn net.Listener
	var err error
	if r.cfg.TLSConfig != nil {
		ctrlLn, err = tls.Listen("tcp", r.cfg.ControlAddr, r.cfg.TLSConfig)
	} else if r.cfg.TLSCertFile != "" || r.cfg.TLSKeyFile != "" {
		cert, cerr := tls.LoadX509KeyPair(r.cfg.TLSCertFile, r.cfg.TLSKeyFile)
		if cerr != nil {
			return fmt.Errorf("load relay TLS keypair: %w", cerr)
		}
		tlsCfg := &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cert},
		}
		ctrlLn, err = tls.Listen("tcp", r.cfg.ControlAddr, tlsCfg)
	} else {
		ctrlLn, err = net.Listen("tcp", r.cfg.ControlAddr)
	}
	if err != nil {
		return fmt.Errorf("listen relay control %s: %w", r.cfg.ControlAddr, err)
	}
	r.controlLn = ctrlLn

	if strings.TrimSpace(r.cfg.HTTPAddr) != "" {
		hln, herr := net.Listen("tcp", r.cfg.HTTPAddr)
		if herr != nil {
			_ = ctrlLn.Close()
			r.controlLn = nil
			return fmt.Errorf("listen relay HTTP %s: %w", r.cfg.HTTPAddr, herr)
		}
		r.httpLn = hln
		if ta, ok := hln.Addr().(*net.TCPAddr); ok {
			r.httpPort = ta.Port
		}
		hsrv := &http.Server{
			Handler:           http.HandlerFunc(r.serveHTTP),
			ReadHeaderTimeout: 15 * time.Second,
		}
		r.httpSrv = hsrv
		go func() {
			_ = hsrv.Serve(hln)
		}()
	}

	r.started = true
	r.stopped = false
	go r.acceptControlLoop(ctrlLn)
	return nil
}

func (r *RelayServer) Stop() error {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return nil
	}
	r.stopped = true
	r.started = false
	ctrlLn := r.controlLn
	httpLn := r.httpLn
	httpSrv := r.httpSrv
	r.controlLn = nil
	r.httpLn = nil
	r.httpSrv = nil
	sessions := make([]*relayClientSession, 0, len(r.sessions))
	for _, s := range r.sessions {
		sessions = append(sessions, s)
	}
	r.mu.Unlock()

	if ctrlLn != nil {
		_ = ctrlLn.Close()
	}
	if httpSrv != nil {
		_ = httpSrv.Close()
	}
	if httpLn != nil {
		_ = httpLn.Close()
	}
	for _, s := range sessions {
		if m := s.getMux(); m != nil {
			_ = m.Close()
		}
		r.cleanupSession(s)
	}
	return nil
}

func (r *RelayServer) ControlAddr() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.controlLn != nil {
		return r.controlLn.Addr().String()
	}
	return r.cfg.ControlAddr
}

func (r *RelayServer) HTTPAddr() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.httpLn != nil {
		return r.httpLn.Addr().String()
	}
	return r.cfg.HTTPAddr
}

func (r *RelayServer) Stats() RelayStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	ctrl := r.cfg.ControlAddr
	if r.controlLn != nil {
		ctrl = r.controlLn.Addr().String()
	}
	httpA := r.cfg.HTTPAddr
	if r.httpLn != nil {
		httpA = r.httpLn.Addr().String()
	}
	return RelayStats{
		ControlAddr:    ctrl,
		HTTPAddr:       httpA,
		BaseDomain:     r.cfg.BaseDomain,
		ActiveSessions: len(r.sessions),
		HTTPRoutes:     len(r.httpRoutes),
		TCPListeners:   len(r.tcpByPort),
		ActiveStreams:  r.activeStreams.Load(),
		BytesIn:        r.bytesIn.Load(),
		BytesOut:       r.bytesOut.Load(),
	}
}

func (r *RelayServer) acceptControlLoop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		select {
		case r.handshakeSem <- struct{}{}:
			go func(c net.Conn) {
				defer func() { <-r.handshakeSem }()
				r.handleControlConn(c)
			}(conn)
		default:
			_ = conn.Close()
		}
	}
}

func (r *RelayServer) checkAndConsumeNonce(deviceID, nonce string, now time.Time) bool {
	key := strings.TrimSpace(deviceID) + "|" + strings.TrimSpace(nonce)
	nowSec := now.Unix()
	expireAt := nowSec + AuthClockSkewSecs + 30

	r.nonceMu.Lock()
	defer r.nonceMu.Unlock()
	if len(r.usedNonces) >= maxTrackedNonces {
		for k, exp := range r.usedNonces {
			if exp <= nowSec {
				delete(r.usedNonces, k)
			}
		}
		if len(r.usedNonces) >= maxTrackedNonces {
			// Still full after pruning expired entries: reject new handshakes safely rather than growing unboundedly.
			return false
		}
	}
	if exp, seen := r.usedNonces[key]; seen && exp > nowSec {
		return false
	}
	r.usedNonces[key] = expireAt
	return true
}

func (r *RelayServer) handleControlConn(conn net.Conn) {
	_ = conn.SetDeadline(time.Now().Add(relayAuthTimeout))
	var magic [4]byte
	if _, err := io.ReadFull(conn, magic[:]); err != nil || string(magic[:]) != ProtocolMagic {
		_ = conn.Close()
		return
	}
	frame, err := ReadFrame(conn)
	if err != nil || frame.Type != FrameAuth {
		_ = conn.Close()
		return
	}
	var authReq AuthRequest
	if err := json.Unmarshal(frame.Payload, &authReq); err != nil {
		_ = WriteFrame(conn, Frame{
			Type:    FrameAuthResp,
			Payload: marshalJSON(AuthResponse{OK: false, Error: "malformed auth payload"}),
		})
		_ = conn.Close()
		return
	}
	now := time.Now()
	if err := VerifyAuth(r.cfg.Token, authReq, now); err != nil {
		r.logf("[relay] auth rejected from %s (%s): %v", conn.RemoteAddr(), authReq.DeviceID, err)
		_ = WriteFrame(conn, Frame{
			Type:    FrameAuthResp,
			Payload: marshalJSON(AuthResponse{OK: false, Error: err.Error()}),
		})
		_ = conn.Close()
		return
	}
	if !r.checkAndConsumeNonce(authReq.DeviceID, authReq.Nonce, now) {
		r.logf("[relay] replayed auth nonce rejected from %s (%s)", conn.RemoteAddr(), authReq.DeviceID)
		_ = WriteFrame(conn, Frame{
			Type:    FrameAuthResp,
			Payload: marshalJSON(AuthResponse{OK: false, Error: "auth nonce already used (replay blocked)"}),
		})
		_ = conn.Close()
		return
	}
	_ = conn.SetDeadline(time.Time{})

	sess := &relayClientSession{
		id:         "rs-" + RandomHex(6),
		deviceID:   strings.TrimSpace(authReq.DeviceID),
		deviceName: strings.TrimSpace(authReq.DeviceName),
		connected:  time.Now(),
		httpSubs:   make(map[string]string),
		tcpRoutes:  make(map[string]*relayTCPRoute),
	}

	// Replace any stale session from the same device_id so fast reconnects never collide on subdomain/port
	var replaced *relayClientSession
	r.mu.Lock()
	if prev, ok := r.byDeviceID[sess.deviceID]; ok {
		replaced = prev
	}
	r.mu.Unlock()
	if replaced != nil {
		if pm := replaced.getMux(); pm != nil {
			_ = pm.Close()
		}
		r.cleanupSession(replaced)
	}

	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		_ = conn.Close()
		return
	}
	if len(r.sessions) >= maxActiveSessions {
		r.mu.Unlock()
		_ = WriteFrame(conn, Frame{
			Type:    FrameAuthResp,
			Payload: marshalJSON(AuthResponse{OK: false, Error: "relay active session limit reached"}),
		})
		_ = conn.Close()
		return
	}
	r.sessions[sess.id] = sess
	r.byDeviceID[sess.deviceID] = sess
	r.mu.Unlock()

	bindings := r.reconcileSessionTunnels(sess, authReq.Tunnels)
	authResp := AuthResponse{
		OK:         true,
		SessionID:  sess.id,
		BaseDomain: r.cfg.BaseDomain,
		HTTPPort:   r.httpPort,
		Bindings:   bindings,
	}
	if err := WriteFrame(conn, Frame{Type: FrameAuthResp, Payload: marshalJSON(authResp)}); err != nil {
		r.cleanupSession(sess)
		_ = conn.Close()
		return
	}

	mux := NewMuxSession(conn, true, nil, func(f Frame) {
		if f.Type == FrameSyncTunnels {
			var syncReq SyncTunnelsRequest
			if err := json.Unmarshal(f.Payload, &syncReq); err != nil {
				if m := sess.getMux(); m != nil {
					_ = m.WriteFrame(Frame{
						Type:     FrameSyncAck,
						StreamID: f.StreamID,
						Payload:  marshalJSON(SyncTunnelsResponse{OK: false, Error: "invalid sync payload"}),
					})
				}
				return
			}
			updated := r.reconcileSessionTunnels(sess, syncReq.Tunnels)
			if m := sess.getMux(); m != nil {
				_ = m.WriteFrame(Frame{
					Type:     FrameSyncAck,
					StreamID: f.StreamID,
					Payload:  marshalJSON(SyncTunnelsResponse{OK: true, Bindings: updated}),
				})
			}
		}
	})
	sess.mux.Store(mux)

	r.logf("[relay] client connected session=%s device=%s (%s) tunnels=%d", sess.id, sess.deviceName, sess.deviceID, len(bindings))
	<-mux.Done()
	r.cleanupSession(sess)
	r.logf("[relay] client disconnected session=%s device=%s", sess.id, sess.deviceID)
}

func (r *RelayServer) cleanupSession(sess *relayClientSession) {
	if sess == nil {
		return
	}
	var toClose []net.Listener

	r.mu.Lock()
	delete(r.sessions, sess.id)
	if cur, ok := r.byDeviceID[sess.deviceID]; ok && cur == sess {
		delete(r.byDeviceID, sess.deviceID)
	}
	sess.mu.Lock()
	for sub := range sess.httpSubs {
		if rt, ok := r.httpRoutes[sub]; ok && rt.session == sess {
			delete(r.httpRoutes, sub)
		}
	}
	sess.httpSubs = make(map[string]string)

	for id, rt := range sess.tcpRoutes {
		if cur, ok := r.tcpByPort[rt.port]; ok && cur == rt {
			delete(r.tcpByPort, rt.port)
		}
		if rt.ln != nil {
			toClose = append(toClose, rt.ln)
		}
		delete(sess.tcpRoutes, id)
	}
	sess.mu.Unlock()
	r.mu.Unlock()

	for _, ln := range toClose {
		_ = ln.Close()
	}
}

func (r *RelayServer) reconcileSessionTunnels(sess *relayClientSession, specs []TunnelSpec) []TunnelBinding {
	wantedHTTP := make(map[string]TunnelSpec)
	wantedTCP := make(map[string]TunnelSpec)
	for _, sp := range specs {
		proto := strings.ToLower(strings.TrimSpace(sp.Protocol))
		if proto == "http" {
			if sub, err := NormalizeSubdomain(sp.Subdomain); err == nil {
				sp.Subdomain = sub
				wantedHTTP[sub] = sp
			}
		} else if proto == "tcp" {
			wantedTCP[sp.ID] = sp
		}
	}

	var closeOld []net.Listener
	bindings := make([]TunnelBinding, 0, len(specs))

	r.mu.Lock()
	sess.mu.Lock()

	for sub := range sess.httpSubs {
		if _, keep := wantedHTTP[sub]; !keep {
			if rt, ok := r.httpRoutes[sub]; ok && rt.session == sess {
				delete(r.httpRoutes, sub)
			}
			delete(sess.httpSubs, sub)
		}
	}

	for tid, rt := range sess.tcpRoutes {
		sp, keep := wantedTCP[tid]
		if !keep || (sp.RemotePort > 0 && sp.RemotePort != rt.port) {
			if cur, ok := r.tcpByPort[rt.port]; ok && cur == rt {
				delete(r.tcpByPort, rt.port)
			}
			if rt.ln != nil {
				closeOld = append(closeOld, rt.ln)
			}
			delete(sess.tcpRoutes, tid)
		}
	}

	for _, sp := range specs {
		proto := strings.ToLower(strings.TrimSpace(sp.Protocol))
		if proto == "http" {
			if r.httpLn == nil {
				bindings = append(bindings, TunnelBinding{
					TunnelID:  sp.ID,
					Protocol:  "http",
					Status:    "error",
					Subdomain: sp.Subdomain,
					Error:     "relay HTTP 入口未启用",
				})
				continue
			}
			sub, err := NormalizeSubdomain(sp.Subdomain)
			if err != nil {
				bindings = append(bindings, TunnelBinding{
					TunnelID: sp.ID,
					Protocol: "http",
					Status:   "error",
					Error:    err.Error(),
				})
				continue
			}
			if existing, taken := r.httpRoutes[sub]; taken && existing.session != sess {
				bindings = append(bindings, TunnelBinding{
					TunnelID:  sp.ID,
					Protocol:  "http",
					Status:    "error",
					Subdomain: sub,
					Error:     fmt.Sprintf("子域名 %q 已被其他在线设备占用", sub),
				})
				continue
			}
			r.httpRoutes[sub] = &relayHTTPRoute{
				subdomain: sub,
				tunnelID:  sp.ID,
				session:   sess,
			}
			sess.httpSubs[sub] = sp.ID
			bindings = append(bindings, TunnelBinding{
				TunnelID:  sp.ID,
				Protocol:  "http",
				Status:    "active",
				Subdomain: sub,
				PublicURL: r.formatHTTPPublicURL(sub),
			})
			continue
		}

		if proto == "tcp" {
			if existing, ok := sess.tcpRoutes[sp.ID]; ok {
				bindings = append(bindings, TunnelBinding{
					TunnelID:   sp.ID,
					Protocol:   "tcp",
					Status:     "active",
					RemotePort: existing.port,
					PublicAddr: r.formatTCPPublicAddr(existing.port),
				})
				continue
			}
			reqPort := sp.RemotePort
			if reqPort > 0 && r.cfg.TCPPortMin > 0 && r.cfg.TCPPortMax >= r.cfg.TCPPortMin {
				if reqPort < r.cfg.TCPPortMin || reqPort > r.cfg.TCPPortMax {
					bindings = append(bindings, TunnelBinding{
						TunnelID:   sp.ID,
						Protocol:   "tcp",
						Status:     "error",
						RemotePort: reqPort,
						Error:      fmt.Sprintf("端口 %d 超出中继允许范围 (%d-%d)", reqPort, r.cfg.TCPPortMin, r.cfg.TCPPortMax),
					})
					continue
				}
			}
			if reqPort > 0 {
				if _, taken := r.tcpByPort[reqPort]; taken {
					bindings = append(bindings, TunnelBinding{
						TunnelID:   sp.ID,
						Protocol:   "tcp",
						Status:     "error",
						RemotePort: reqPort,
						Error:      fmt.Sprintf("TCP 端口 :%d 已被其他隧道占用", reqPort),
					})
					continue
				}
			}
			bindHost := ""
			if r.controlLn != nil {
				if h, _, err := net.SplitHostPort(r.controlLn.Addr().String()); err == nil && (h == "127.0.0.1" || h == "::1") {
					bindHost = h
				}
			}
			ln, err := net.Listen("tcp", net.JoinHostPort(bindHost, strconv.Itoa(reqPort)))
			if err != nil {
				bindings = append(bindings, TunnelBinding{
					TunnelID:   sp.ID,
					Protocol:   "tcp",
					Status:     "error",
					RemotePort: reqPort,
					Error:      fmt.Sprintf("监听远端端口失败: %v", err),
				})
				continue
			}
			actualPort := ln.Addr().(*net.TCPAddr).Port
			rt := &relayTCPRoute{
				tunnelID: sp.ID,
				port:     actualPort,
				ln:       ln,
				session:  sess,
			}
			sess.tcpRoutes[sp.ID] = rt
			r.tcpByPort[actualPort] = rt
			go r.acceptTCPRouteLoop(rt)
			bindings = append(bindings, TunnelBinding{
				TunnelID:   sp.ID,
				Protocol:   "tcp",
				Status:     "active",
				RemotePort: actualPort,
				PublicAddr: r.formatTCPPublicAddr(actualPort),
			})
			continue
		}

		bindings = append(bindings, TunnelBinding{
			TunnelID: sp.ID,
			Protocol: proto,
			Status:   "error",
			Error:    fmt.Sprintf("不支持的协议 %q", proto),
		})
	}

	sess.mu.Unlock()
	r.mu.Unlock()

	for _, ln := range closeOld {
		_ = ln.Close()
	}
	return bindings
}

func (r *RelayServer) formatHTTPPublicURL(subdomain string) string {
	host := subdomain
	if r.cfg.BaseDomain != "" {
		host = subdomain + "." + r.cfg.BaseDomain
	}
	if r.httpPort > 0 && r.httpPort != 80 {
		return fmt.Sprintf("http://%s:%d", host, r.httpPort)
	}
	return "http://" + host
}

func (r *RelayServer) formatTCPPublicAddr(port int) string {
	host := strings.TrimSpace(r.cfg.PublicHost)
	if host == "" {
		host = r.cfg.BaseDomain
	}
	if host == "" && r.controlLn != nil {
		if h, _, err := net.SplitHostPort(r.controlLn.Addr().String()); err == nil && h != "" && h != "::" && h != "0.0.0.0" {
			host = h
		}
	}
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func (r *RelayServer) acceptTCPRouteLoop(rt *relayTCPRoute) {
	for {
		conn, err := rt.ln.Accept()
		if err != nil {
			return
		}
		go r.bridgeTCPVisitor(conn, rt.session, OpenPayload{
			TunnelID:   rt.tunnelID,
			Protocol:   "tcp",
			RemoteAddr: conn.RemoteAddr().String(),
		})
	}
}

type countedConn struct {
	net.Conn
	onRead  func(int64)
	onWrite func(int64)
	onClose func()
	once    sync.Once
}

func (c *countedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 && c.onRead != nil {
		c.onRead(int64(n))
	}
	return n, err
}

func (c *countedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 && c.onWrite != nil {
		c.onWrite(int64(n))
	}
	return n, err
}

func (c *countedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() {
		if c.onClose != nil {
			c.onClose()
		}
	})
	return err
}

// serveHTTP handles virtual-host HTTP/SSE/WebSocket ingress cleanly per request (supports HTTP/1.1 Keep-Alive across vhosts).
func (r *RelayServer) serveHTTP(w http.ResponseWriter, req *http.Request) {
	sub := extractSubdomainFromHost(req.Host, r.cfg.BaseDomain)
	r.mu.Lock()
	route := r.httpRoutes[sub]
	r.mu.Unlock()

	if route == nil || route.session == nil {
		if req.URL.Path == "/_ferry_relay/healthz" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(marshalJSON(map[string]any{"ok": true, "stats": r.Stats()}))
			return
		}
		http.Error(w, fmt.Sprintf("Ferry Relay: tunnel not found for host %q", req.Host), http.StatusNotFound)
		return
	}

	mux := route.session.getMux()
	if mux == nil || mux.IsClosed() {
		http.Error(w, "Ferry Relay: tunnel session offline", http.StatusBadGateway)
		return
	}

	tunnelID := route.tunnelID
	remoteAddr := req.RemoteAddr
	origHost := req.Host

	tr := &http.Transport{
		DisableKeepAlives:     true,
		DisableCompression:    true,
		ForceAttemptHTTP2:     false,
		ResponseHeaderTimeout: 30 * time.Second,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if r.activeStreams.Load() >= maxGlobalRelayStreams {
				return nil, errors.New("relay global stream quota exceeded")
			}
			dialCtx, cancel := context.WithTimeout(ctx, relayOpenStreamTimeout)
			defer cancel()
			st, err := mux.OpenStream(dialCtx, OpenPayload{
				TunnelID:   tunnelID,
				Protocol:   "http",
				RemoteAddr: remoteAddr,
				Host:       origHost,
			})
			if err != nil {
				return nil, err
			}
			r.activeStreams.Add(1)
			return &countedConn{
				Conn:    st,
				onRead:  func(n int64) { r.bytesOut.Add(n) },
				onWrite: func(n int64) { r.bytesIn.Add(n) },
				onClose: func() { r.activeStreams.Add(-1) },
			}, nil
		},
	}
	defer tr.CloseIdleConnections()

	proxy := &httputil.ReverseProxy{
		Transport:     tr,
		FlushInterval: -1, // Instant chunk/SSE flushing with zero buffering!
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = origHost
			pr.Out.Host = origHost
			pr.SetXForwarded()
		},
		ErrorHandler: func(rw http.ResponseWriter, _ *http.Request, err error) {
			http.Error(rw, fmt.Sprintf("Ferry Relay 502 Bad Gateway: %v", err), http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, req)
}

func (r *RelayServer) bridgeTCPVisitor(visitor net.Conn, sess *relayClientSession, open OpenPayload) {
	defer visitor.Close()
	mux := sess.getMux()
	if mux == nil || mux.IsClosed() {
		return
	}
	if r.activeStreams.Load() >= maxGlobalRelayStreams {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), relayOpenStreamTimeout)
	stream, err := mux.OpenStream(ctx, open)
	cancel()
	if err != nil {
		return
	}
	defer stream.Close()

	r.activeStreams.Add(1)
	defer r.activeStreams.Add(-1)

	const halfCloseDrainGrace = 5 * time.Second
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		n, err := io.Copy(stream, visitor)
		r.bytesIn.Add(n)
		_ = stream.CloseWrite()
		if err != nil {
			_ = stream.SetReadDeadline(time.Now().Add(halfCloseDrainGrace))
		}
	}()
	go func() {
		defer wg.Done()
		n, err := io.Copy(visitor, stream)
		r.bytesOut.Add(n)
		if tc, ok := visitor.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		if err != nil {
			_ = visitor.SetReadDeadline(time.Now().Add(halfCloseDrainGrace))
		}
	}()
	wg.Wait()
}

// sniffHTTPHeaderBlock reads up to maxHTTPHeaderSniffBytes until "\r\n\r\n" without losing any byte.
func sniffHTTPHeaderBlock(br *bufio.Reader) (raw []byte, reqPath string, hostHeader string, err error) {
	var buf bytes.Buffer
	firstLine := true
	for buf.Len() < maxHTTPHeaderSniffBytes {
		line, rerr := br.ReadBytes('\n')
		if len(line) > 0 {
			buf.Write(line)
			trimmed := strings.TrimRight(string(line), "\r\n")
			if firstLine {
				firstLine = false
				parts := strings.Fields(trimmed)
				if len(parts) >= 2 {
					reqPath = parts[1]
				}
			} else if trimmed == "" {
				return buf.Bytes(), reqPath, hostHeader, nil
			} else if hostHeader == "" {
				if colon := strings.IndexByte(trimmed, ':'); colon > 0 {
					if strings.EqualFold(strings.TrimSpace(trimmed[:colon]), "Host") {
						hostHeader = strings.TrimSpace(trimmed[colon+1:])
					}
				}
			}
		}
		if rerr != nil {
			return buf.Bytes(), reqPath, hostHeader, rerr
		}
	}
	return buf.Bytes(), reqPath, hostHeader, errors.New("HTTP header exceeds 16 KiB limit")
}

func extractSubdomainFromHost(hostHeader, baseDomain string) string {
	h := strings.ToLower(strings.TrimSpace(hostHeader))
	if h == "" {
		return ""
	}
	if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		h = parsedHost
	} else {
		h = strings.Trim(h, "[]")
	}
	if baseDomain != "" {
		suffix := "." + baseDomain
		if strings.HasSuffix(h, suffix) {
			return strings.TrimSuffix(h, suffix)
		}
		return ""
	}
	if dot := strings.IndexByte(h, '.'); dot > 0 {
		return h[:dot]
	}
	return h
}
