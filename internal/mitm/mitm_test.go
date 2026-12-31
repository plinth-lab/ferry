package mitm

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"ferry/internal/config"
)

func pickFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pickFreePort: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestCAAndLeafCertCompliance(t *testing.T) {
	ca, err := LoadOrCreateCA(t.TempDir())
	if err != nil {
		t.Fatalf("LoadOrCreateCA: %v", err)
	}
	leaf, err := ca.CertForHost("api.example.com:443")
	if err != nil {
		t.Fatalf("CertForHost: %v", err)
	}
	parsed, err := x509.ParseCertificate(leaf.Certificate[0])
	if err != nil {
		t.Fatalf("ParseCertificate: %v", err)
	}
	if len(parsed.DNSNames) != 1 || parsed.DNSNames[0] != "api.example.com" {
		t.Fatalf("expected SAN api.example.com, got %v", parsed.DNSNames)
	}
	if parsed.NotAfter.Sub(parsed.NotBefore) > 398*24*time.Hour {
		t.Fatalf("leaf validity exceeds Apple 398-day limit")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca.CertPEM()) {
		t.Fatalf("AppendCertsFromPEM failed")
	}
	if _, err := parsed.Verify(x509.VerifyOptions{DNSName: "api.example.com", Roots: pool}); err != nil {
		t.Fatalf("leaf verify against root CA failed: %v", err)
	}
}

func TestMITM_HTTPS_Mock_Rewrite_And_Breakpoint(t *testing.T) {
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Backend-Saw", r.Header.Get("X-Injected"))
		_, _ = io.WriteString(w, `{"status":"orig","msg":"hello"}`)
	}))
	defer backend.Close()

	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	_, err = store.Update(func(s *config.Settings) error {
		s.MitmEnabled = true
		s.MitmPort = pickFreePort(t)
		s.MitmAllowlist = []string{"127.0.0.1"}
		s.MitmRules = []config.MitmRule{
			{
				ID:         "r-mock",
				Name:       "Mock API",
				Enabled:    true,
				Action:     "map_local",
				URLPattern: "/mock-api",
				MockStatus: 201,
				MockBody:   `{"mocked":true}`,
			},
			{
				ID:             "r-rewrite",
				Name:           "Rewrite API",
				Enabled:        true,
				Action:         "rewrite",
				URLPattern:     "/rewrite-api",
				SetReqHeaders:  map[string]string{"X-Injected": "yes-from-rule"},
				SetRespHeaders: map[string]string{"X-Rewritten": "1"},
				ReplaceFind:    `"hello"`,
				ReplaceWith:    `"patched"`,
			},
			{
				ID:         "r-bp",
				Name:       "Breakpoint API",
				Enabled:    true,
				Action:     "breakpoint",
				Phase:      "response",
				URLPattern: "/bp-api",
			},
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Update settings: %v", err)
	}

	mgr, err := NewManager(store)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	mgr.SetDirectUpstream(true)
	if err := mgr.Sync(); err != nil {
		t.Fatalf("mgr.Sync: %v", err)
	}
	defer mgr.Stop()

	proxyAddr := mgr.Status().ListenAddr
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(mgr.CA().CertPEM())
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy:           http.ProxyURL(&url.URL{Scheme: "http", Host: proxyAddr}),
			TLSClientConfig: &tls.Config{RootCAs: pool},
		},
	}

	// 1. Test Map Local Mock over HTTPS MITM
	resp, err := client.Get(backend.URL + "/mock-api")
	if err != nil {
		t.Fatalf("mock GET failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 201 || string(body) != `{"mocked":true}` {
		t.Fatalf("unexpected mock response: %d %s", resp.StatusCode, string(body))
	}

	// 2. Test Rewrite over HTTPS MITM
	resp, err = client.Get(backend.URL + "/rewrite-api")
	if err != nil {
		t.Fatalf("rewrite GET failed: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.Header.Get("X-Backend-Saw") != "yes-from-rule" || resp.Header.Get("X-Rewritten") != "1" || !strings.Contains(string(body), `"patched"`) {
		t.Fatalf("rewrite mismatch: hdr=%v body=%s", resp.Header, string(body))
	}

	// 3. Test live Breakpoint pause & response edit
	doneCh := make(chan string, 1)
	go func() {
		r, err := client.Get(backend.URL + "/bp-api")
		if err != nil {
			doneCh <- "ERR:" + err.Error()
			return
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		doneCh <- string(b)
	}()

	var bpID string
	for i := 0; i < 40; i++ {
		bps := mgr.Breakpoints().List()
		if len(bps) > 0 {
			bpID = bps[0].ID
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if bpID == "" {
		t.Fatalf("breakpoint did not trigger")
	}
	edited := `{"status":"bp-edited"}`
	if err := mgr.Breakpoints().Resolve(bpID, BreakpointDecision{Action: "resume", StatusCode: 200, Body: &edited}); err != nil {
		t.Fatalf("Resolve breakpoint: %v", err)
	}
	gotBP := <-doneCh
	if gotBP != edited {
		t.Fatalf("expected breakpoint edited body %s, got %s", edited, gotBP)
	}

	if mgr.Flows().Count() < 3 {
		t.Fatalf("expected >= 3 captured flows, got %d", mgr.Flows().Count())
	}
}


func TestSmartDecryptPolicyAndOverrides(t *testing.T) {
	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	mgr, err := NewManager(store)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	st := store.Get()
	st.MitmDecryptMode = "smart"
	st.MitmAllowlist = []string{}
	st.MitmDenylist = []string{}

	if !mgr.shouldDecryptHost("api.tripo3d.ai:443", st) {
		t.Fatalf("expected api.tripo3d.ai to decrypt in smart mode")
	}
	if !mgr.shouldDecryptHost("api.bilibili.com:443", st) {
		t.Fatalf("expected api.bilibili.com to decrypt in smart mode")
	}

	for _, bypassed := range []string{"gateway.icloud.com:443", "mp.weixin.qq.com:443", "pay.alipay.com:443", "daily-cloudcode-pa.googleapis.com:443"} {
		if mgr.shouldDecryptHost(bypassed, st) {
			t.Fatalf("expected %s to be auto-bypassed in smart mode", bypassed)
		}
	}

	// Explicit allowlist overrides built-in smart bypass
	st.MitmAllowlist = []string{"mp.weixin.qq.com"}
	if !mgr.shouldDecryptHost("mp.weixin.qq.com:443", st) {
		t.Fatalf("expected explicit allowlist to override smart bypass")
	}

	// Explicit denylist skips decryption even for normal domains
	st.MitmDenylist = []string{"api.bilibili.com"}
	if mgr.shouldDecryptHost("api.bilibili.com:443", st) {
		t.Fatalf("expected explicit denylist to disable decryption")
	}
}

func TestClosePassthroughMatchingEvictsActiveTunnels(t *testing.T) {
	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	mgr, err := NewManager(store)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	c1, s1 := net.Pipe()
	u1, us1 := net.Pipe()
	defer s1.Close()
	defer us1.Close()

	c2, s2 := net.Pipe()
	u2, us2 := net.Pipe()
	defer c2.Close()
	defer s2.Close()
	defer u2.Close()
	defer us2.Close()

	t1 := &activeTunnel{host: "api.bilibili.com", clientConn: c1, upstreamConn: u1}
	t2 := &activeTunnel{host: "other.example.com", clientConn: c2, upstreamConn: u2}
	mgr.registerTunnel(t1)
	mgr.registerTunnel(t2)

	if got := mgr.activeTunnelCount(); got != 2 {
		t.Fatalf("expected 2 active tunnels, got %d", got)
	}

	closed := mgr.ClosePassthroughMatching("*.bilibili.com")
	if closed != 1 {
		t.Fatalf("expected 1 tunnel closed for *.bilibili.com, got %d", closed)
	}

	_ = s1.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	buf := make([]byte, 8)
	if _, err := s1.Read(buf); err == nil {
		t.Fatalf("expected closed error on evicted tunnel peer")
	}
	_ = s2.SetReadDeadline(time.Now().Add(40 * time.Millisecond))
	if _, err := s2.Read(buf); err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("expected non-matching tunnel to stay open (timeout), got %v", err)
	}
}


func TestCONNECTTunnelProtocolSniffing(t *testing.T) {
	// 1. Plaintext HTTP JSON backend (simulating LAN server / port 80 accessed via Mihomo TUN -> CONNECT)
	httpBackend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Sniff-Test", "ok")
		_, _ = io.WriteString(w, `{"service":"Ferry","ok":true,"path":"`+r.URL.RequestURI()+`"}`)
	}))
	defer httpBackend.Close()
	httpTarget := strings.TrimPrefix(httpBackend.URL, "http://")

	// 2. Raw non-HTTP TCP echo backend (e.g. custom binary/text socket protocol)
	tcpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcpLn.Close()
	go func() {
		conn, err := tcpLn.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 64)
		n, err := conn.Read(buf)
		if err == nil && n > 0 {
			_, _ = conn.Write([]byte("PONG:" + string(buf[:n])))
		}
	}()

	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = store.Update(func(s *config.Settings) error {
		s.MitmEnabled = true
		s.MitmPort = pickFreePort(t)
		s.MitmDecryptMode = "smart"
		return nil
	})
	mgr, err := NewManager(store)
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetDirectUpstream(true)
	if err := mgr.Sync(); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop()
	proxyAddr := mgr.Status().ListenAddr

	// Case A: Send plaintext HTTP GET inside a CONNECT tunnel
	conn, err := net.DialTimeout("tcp", proxyAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer conn.Close()
	_, _ = fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", httpTarget, httpTarget)
	br := bufio.NewReader(conn)
	cResp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil || cResp.StatusCode != 200 {
		t.Fatalf("CONNECT handshake failed: resp=%v err=%v", cResp, err)
	}
	_, _ = fmt.Fprintf(conn, "GET /ping?from=tun HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", httpTarget)
	hResp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("read plain HTTP over CONNECT: %v", err)
	}
	body, _ := io.ReadAll(hResp.Body)
	hResp.Body.Close()
	if hResp.StatusCode != 200 || hResp.Header.Get("X-Sniff-Test") != "ok" || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("unexpected plain HTTP response: status=%d hdr=%v body=%s", hResp.StatusCode, hResp.Header, string(body))
	}

	// Verify captured FlowRecord has plaintext scheme=http, status=200, and JSON body
	flows := mgr.Flows().List("/ping")
	if len(flows) == 0 {
		t.Fatalf("expected captured /ping flow in FlowStore")
	}
	detail, ok := mgr.Flows().Get(flows[0].ID)
	if !ok {
		t.Fatalf("flow detail missing")
	}
	if detail.Scheme != "http" || detail.Method != "GET" || detail.StatusCode != 200 || !strings.Contains(detail.RespBody, `"service":"Ferry"`) {
		t.Fatalf("unexpected captured flow detail: %+v", detail)
	}

	// Case B: Send raw non-HTTP TCP payload inside a CONNECT tunnel -> must passthrough cleanly
	tcpConn, err := net.DialTimeout("tcp", proxyAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial proxy for tcp: %v", err)
	}
	defer tcpConn.Close()
	tcpTarget := tcpLn.Addr().String()
	_, _ = fmt.Fprintf(tcpConn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", tcpTarget, tcpTarget)
	br2 := bufio.NewReader(tcpConn)
	cResp2, err := http.ReadResponse(br2, &http.Request{Method: http.MethodConnect})
	if err != nil || cResp2.StatusCode != 200 {
		t.Fatalf("CONNECT tcp failed: %v %v", cResp2, err)
	}
	_, _ = tcpConn.Write([]byte("HELLO_TCP"))
	_ = tcpConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	reply := make([]byte, 32)
	n, err := br2.Read(reply)
	if err != nil || string(reply[:n]) != "PONG:HELLO_TCP" {
		t.Fatalf("raw TCP passthrough mismatch: got %q err=%v", string(reply[:n]), err)
	}
}
