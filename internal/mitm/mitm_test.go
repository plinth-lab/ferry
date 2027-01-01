package mitm

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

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
	mgr.SetUpstreamRootCAs(backend.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs)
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


func verifyFlowStoreInvariants(t *testing.T, fs *FlowStore) {
	t.Helper()
	fs.mu.RLock()
	defer fs.mu.RUnlock()
	if len(fs.records) > fs.maxSize {
		t.Fatalf("records count %d exceeds maxSize %d", len(fs.records), fs.maxSize)
	}
	if len(fs.records) != len(fs.byID) || len(fs.records) != len(fs.sizes) {
		t.Fatalf("index desync: records=%d byID=%d sizes=%d", len(fs.records), len(fs.byID), len(fs.sizes))
	}
	var recomputed int64
	for _, r := range fs.records {
		if r == nil {
			t.Fatalf("nil record in slice")
		}
		if fs.byID[r.ID] != r {
			t.Fatalf("byID mismatch for %s", r.ID)
		}
		est := estimateRecordBytes(r)
		if fs.sizes[r.ID] != est {
			t.Fatalf("size mismatch for %s: tracked=%d estimated=%d", r.ID, fs.sizes[r.ID], est)
		}
		recomputed += est
	}
	if recomputed != fs.totalBytes {
		t.Fatalf("totalBytes drift: tracked=%d recomputed=%d", fs.totalBytes, recomputed)
	}
	if fs.totalBytes > fs.maxBytes {
		t.Fatalf("totalBytes %d exceeds hard maxBytes %d", fs.totalBytes, fs.maxBytes)
	}
}

func TestFlowStoreHardByteLimitAndEviction(t *testing.T) {
	def := NewFlowStore(500)
	if def.MaxBytes() != 32*1024*1024 {
		t.Fatalf("expected default FlowStore limit 32 MiB, got %d", def.MaxBytes())
	}

	const budget int64 = 64 * 1024
	fs := NewFlowStoreWithLimit(500, budget)
	baseURL := "https:" + "//example.local"

	// Insert 20 records with ~8 KiB response bodies each (total ~160 KiB > 64 KiB budget).
	payload := strings.Repeat("A", 8*1024)
	for i := 1; i <= 20; i++ {
		id := fmt.Sprintf("f-%d", i)
		fs.Save(&FlowRecord{
			ID:       id,
			Seq:      int64(i),
			Method:   "GET",
			Host:     "example.local",
			URL:      fmt.Sprintf("%s/item/%d", baseURL, i),
			RespBody: payload,
			RespSize: int64(len(payload)),
		})
		verifyFlowStoreInvariants(t, fs)
	}

	if fs.TotalBytes() > budget {
		t.Fatalf("TotalBytes %d exceeded budget %d", fs.TotalBytes(), budget)
	}
	if fs.Count() >= 20 || fs.Count() < 5 {
		t.Fatalf("expected FIFO byte eviction to keep ~7 records, got %d", fs.Count())
	}
	if _, ok := fs.Get("f-1"); ok {
		t.Fatalf("expected oldest record f-1 to be evicted")
	}
	if _, ok := fs.Get("f-20"); !ok {
		t.Fatalf("expected newest record f-20 to be retained")
	}

	// Updating an existing record in-place with a much larger body must evict older entries and stay <= budget.
	bigUpdate := strings.Repeat("B", 36*1024)
	fs.Save(&FlowRecord{
		ID:       "f-20",
		Seq:      20,
		Method:   "GET",
		Host:     "example.local",
		URL:      baseURL + "/item/20",
		RespBody: bigUpdate,
		RespSize: int64(len(bigUpdate)),
	})
	verifyFlowStoreInvariants(t, fs)
	if got, ok := fs.Get("f-20"); !ok || len(got.RespBody) != len(bigUpdate) {
		t.Fatalf("expected updated f-20 to survive eviction with full 36 KiB body")
	}

	// Single record exceeding entire store budget must be trimmed at valid UTF-8 boundary and marked truncated.
	utf8Huge := strings.Repeat("中", 30*1024) // ~90 KiB > 64 KiB budget
	fs.Save(&FlowRecord{
		ID:       "f-huge",
		Seq:      21,
		Method:   "POST",
		Host:     "example.local",
		URL:      baseURL + "/huge",
		RespBody: utf8Huge,
		RespSize: int64(len(utf8Huge)),
	})
	verifyFlowStoreInvariants(t, fs)
	gotHuge, ok := fs.Get("f-huge")
	if !ok {
		t.Fatalf("expected f-huge to be saved within budget")
	}
	if !gotHuge.RespTruncated || !utf8.ValidString(gotHuge.RespBody) {
		t.Fatalf("expected f-huge to be valid UTF-8 and marked truncated")
	}

	// Dynamic SetMaxBytes shrink + Clear
	fs.SetMaxBytes(16 * 1024)
	verifyFlowStoreInvariants(t, fs)
	fs.Clear()
	verifyFlowStoreInvariants(t, fs)
	if fs.Count() != 0 || fs.TotalBytes() != 0 {
		t.Fatalf("expected empty store after Clear, got count=%d bytes=%d", fs.Count(), fs.TotalBytes())
	}
}

func TestFlowStoreConcurrencyAndRace(t *testing.T) {
	fs := NewFlowStoreWithLimit(120, 256*1024)
	ch := fs.Subscribe()
	defer fs.Unsubscribe(ch)
	raceBase := "https:" + "//race.local"

	var wg sync.WaitGroup
	// 10 writer goroutines saving new and updated records concurrently
	for g := 0; g < 10; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			body := strings.Repeat(fmt.Sprintf("%d", worker), 4096)
			for i := 0; i < 40; i++ {
				id, seq := fs.NextID()
				fs.Save(&FlowRecord{
					ID:          id,
					Seq:         seq,
					Method:      "POST",
					Host:        "race.local",
					URL:         fmt.Sprintf("%s/%d/%d", raceBase, worker, i),
					ReqHeaders:  map[string]string{"X-Worker": fmt.Sprintf("%d", worker)},
					RespHeaders: map[string]string{"Content-Type": "text/plain"},
					ReqBody:     body[:512],
					RespBody:    body,
					ReqSize:     512,
					RespSize:    int64(len(body)),
				})
				if i%5 == 0 {
					// Simulate streaming completion update on same ID
					fs.Save(&FlowRecord{
						ID:       id,
						Seq:      seq,
						Method:   "POST",
						Host:     "race.local",
						URL:      fmt.Sprintf("%s/%d/%d", raceBase, worker, i),
						RespBody: body + body,
						RespSize: int64(len(body) * 2),
					})
				}
			}
		}(g)
	}
	// 4 reader + limit adjuster goroutines
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				_ = fs.List("race")
				_ = fs.AllRecords()
				_ = fs.Count()
				_ = fs.TotalBytes()
				if idx == 0 && i%10 == 0 {
					fs.SetMaxBytes(192*1024 + int64((i%3)*32*1024))
				}
				select {
				case <-ch:
				default:
				}
			}
		}(r)
	}
	wg.Wait()
	verifyFlowStoreInvariants(t, fs)
}

func makeDeterministicBytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte((i*31 + 17) & 0xff)
	}
	return b
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestMITM_LargeFileStreamingZeroTruncation(t *testing.T) {
	const binSize = 6 * 1024 * 1024    // 6 MiB binary download (> 4 MiB maxProcessBodyBytes)
	const txtSize = 5 * 1024 * 1024    // 5 MiB chunked text download matching a rewrite rule
	const uploadSize = 5 * 1024 * 1024 // 5 MiB binary upload
	const gzipPlainSize = 5 * 1024 * 1024

	binPayload := makeDeterministicBytes(binSize)
	binHash := sha256Hex(binPayload)

	txtPayload := bytes.Repeat([]byte("0123456789abcdef\n"), txtSize/17+1)[:txtSize]
	txtHash := sha256Hex(txtPayload)

	uploadPayload := makeDeterministicBytes(uploadSize)
	uploadHash := sha256Hex(uploadPayload)

	gzipPlain := bytes.Repeat([]byte("ferry-stream-line-payload-0123456789\n"), gzipPlainSize/37+1)[:gzipPlainSize]
	gzipPlainHash := sha256Hex(gzipPlain)
	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	_, _ = gzw.Write(gzipPlain)
	_ = gzw.Close()
	gzipWire := gzBuf.Bytes()

	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/large-bin":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(binPayload)))
			_, _ = w.Write(binPayload)
		case "/large-rewrite":
			// Deliberately chunked (unknown Content-Length) to exercise >4 MiB readUpTo overflow stitch!
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fl, _ := w.(http.Flusher)
			for off := 0; off < len(txtPayload); off += 64 * 1024 {
				end := off + 64*1024
				if end > len(txtPayload) {
					end = len(txtPayload)
				}
				_, _ = w.Write(txtPayload[off:end])
				if fl != nil {
					fl.Flush()
				}
			}
		case "/large-gzip":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(gzipWire)))
			_, _ = w.Write(gzipWire)
		case "/large-upload":
			h := sha256.New()
			n, err := io.Copy(h, r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = fmt.Fprintf(w, "%d:%s", n, hex.EncodeToString(h.Sum(nil)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()

	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Update(func(s *config.Settings) error {
		s.MitmEnabled = true
		s.MitmPort = pickFreePort(t)
		s.MitmAllowlist = []string{"127.0.0.1"}
		s.MitmRules = []config.MitmRule{
			{
				ID:          "r-large-rewrite",
				Name:        "Broad Text Rewrite",
				Enabled:     true,
				Action:      "rewrite",
				URLPattern:  "/large-",
				ReplaceFind: "NON_EXISTENT_TOKEN",
				ReplaceWith: "PATCHED",
			},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(store)
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetDirectUpstream(true)
	mgr.SetUpstreamRootCAs(backend.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs)
	if err := mgr.Sync(); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop()

	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(mgr.CA().CertPEM())
	client := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			Proxy:              http.ProxyURL(&url.URL{Scheme: "http", Host: mgr.Status().ListenAddr}),
			TLSClientConfig:    &tls.Config{RootCAs: pool},
			DisableCompression: true,
		},
	}

	// 1. 6 MiB binary download over HTTPS MITM
	resp, err := client.Get(backend.URL + "/large-bin")
	if err != nil {
		t.Fatalf("GET /large-bin failed: %v", err)
	}
	gotBin, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("ReadAll /large-bin: %v", err)
	}
	if len(gotBin) != binSize || sha256Hex(gotBin) != binHash {
		t.Fatalf("6 MiB binary download corrupted/truncated: len=%d want=%d", len(gotBin), binSize)
	}

	// 2. 5 MiB chunked text download hitting >4 MiB rewrite overflow stitch
	resp, err = client.Get(backend.URL + "/large-rewrite")
	if err != nil {
		t.Fatalf("GET /large-rewrite failed: %v", err)
	}
	gotTxt, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("ReadAll /large-rewrite: %v", err)
	}
	if len(gotTxt) != txtSize || sha256Hex(gotTxt) != txtHash {
		t.Fatalf("5 MiB chunked rewrite overflow corrupted/truncated: len=%d want=%d", len(gotTxt), txtSize)
	}

	// 3. 5 MiB decompressed gzip download under active rewrite rule (must NOT truncate at 4 MiB!)
	resp, err = client.Get(backend.URL + "/large-gzip")
	if err != nil {
		t.Fatalf("GET /large-gzip failed: %v", err)
	}
	gotGzipWire, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("ReadAll /large-gzip: %v", err)
	}
	if !strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		t.Fatalf("expected Content-Encoding: gzip preserved on >4 MiB gunzip overflow, got %q", resp.Header.Get("Content-Encoding"))
	}
	gzr, err := gzip.NewReader(bytes.NewReader(gotGzipWire))
	if err != nil {
		t.Fatalf("gzip.NewReader on /large-gzip: %v", err)
	}
	gotGzipPlain, err := io.ReadAll(gzr)
	_ = gzr.Close()
	if err != nil || len(gotGzipPlain) != gzipPlainSize || sha256Hex(gotGzipPlain) != gzipPlainHash {
		t.Fatalf("5 MiB gzip download corrupted/truncated: len=%d want=%d err=%v", len(gotGzipPlain), gzipPlainSize, err)
	}

	// 4. 5 MiB binary upload over HTTPS MITM
	resp, err = client.Post(backend.URL+"/large-upload", "application/octet-stream", bytes.NewReader(uploadPayload))
	if err != nil {
		t.Fatalf("POST /large-upload failed: %v", err)
	}
	gotUpResp, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	wantUpResp := fmt.Sprintf("%d:%s", uploadSize, uploadHash)
	if string(gotUpResp) != wantUpResp {
		t.Fatalf("5 MiB upload mismatch: got=%q want=%q", string(gotUpResp), wantUpResp)
	}

	// Verify FlowStore recorded exact int64 sizes while capping in-memory usage well below 32 MiB
	verifyFlowStoreInvariants(t, mgr.Flows())
	binFlows := mgr.Flows().List("/large-bin")
	if len(binFlows) == 0 {
		t.Fatalf("missing /large-bin flow record")
	}
	binRec, ok := mgr.Flows().Get(binFlows[0].ID)
	if !ok || binRec.RespSize != binSize || !binRec.RespTruncated {
		t.Fatalf("unexpected /large-bin record: size=%d trunc=%v", binRec.RespSize, binRec.RespTruncated)
	}
	upFlows := mgr.Flows().List("/large-upload")
	if len(upFlows) == 0 {
		t.Fatalf("missing /large-upload flow record")
	}
	upRec, ok := mgr.Flows().Get(upFlows[0].ID)
	if !ok || upRec.ReqSize != uploadSize || !upRec.ReqTruncated {
		t.Fatalf("unexpected /large-upload record: reqSize=%d reqTrunc=%v", upRec.ReqSize, upRec.ReqTruncated)
	}
	if st := mgr.Status(); st.FlowMaxBytes != DefaultMaxFlowStoreBytes || st.FlowBytes <= 0 || st.FlowBytes > DefaultMaxFlowStoreBytes {
		t.Fatalf("unexpected Status memory metrics: bytes=%d max=%d", st.FlowBytes, st.FlowMaxBytes)
	}
}

func TestMITM_SSEStreamingRealTimeAndZeroTruncation(t *testing.T) {
	runSSECase := func(t *testing.T, useHTTPS bool) {
		t.Helper()
		firstChunkAck := make(chan struct{})
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			fl, ok := w.(http.Flusher)
			if !ok {
				http.Error(w, "no flusher", 500)
				return
			}
			_, _ = io.WriteString(w, "data: chunk-1\n\n")
			fl.Flush()

			// Block until client actually receives chunk-1 through MITM proxy!
			// If MITM buffered the response, this would deadlock and fail immediately.
			select {
			case <-firstChunkAck:
			case <-time.After(4 * time.Second):
				return
			}
			_, _ = io.WriteString(w, "data: chunk-2\n\n")
			fl.Flush()
			_, _ = io.WriteString(w, "data: chunk-3-done\n\n")
			fl.Flush()
		})

		var srv *httptest.Server
		if useHTTPS {
			srv = httptest.NewTLSServer(handler)
		} else {
			srv = httptest.NewServer(handler)
		}
		defer srv.Close()

		store, err := config.OpenStore(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		_, _ = store.Update(func(s *config.Settings) error {
			s.MitmEnabled = true
			s.MitmPort = pickFreePort(t)
			s.MitmAllowlist = []string{"127.0.0.1"}
			// Add a matching rewrite rule to verify SSE ALWAYS bypasses body buffering
			s.MitmRules = []config.MitmRule{
				{
					ID:             "r-sse-hdr",
					Name:           "SSE Header Tag",
					Enabled:        true,
					Action:         "rewrite",
					URLPattern:     "/events",
					SetRespHeaders: map[string]string{"X-Ferry-SSE": "live"},
					ReplaceFind:    "should-not-buffer-sse",
					ReplaceWith:    "noop",
				},
			}
			return nil
		})
		mgr, err := NewManager(store)
		if err != nil {
			t.Fatal(err)
		}
		mgr.SetDirectUpstream(true)
		if useHTTPS {
			mgr.SetUpstreamRootCAs(srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs)
		}
		if err := mgr.Sync(); err != nil {
			t.Fatal(err)
		}
		defer mgr.Stop()

		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM(mgr.CA().CertPEM())
		client := &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				Proxy:           http.ProxyURL(&url.URL{Scheme: "http", Host: mgr.Status().ListenAddr}),
				TLSClientConfig: &tls.Config{RootCAs: pool},
			},
		}

		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/events", nil)
		req.Header.Set("Accept", "text/event-stream")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("SSE request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.Header.Get("X-Ferry-SSE") != "live" {
			t.Fatalf("expected header rewrite preserved on SSE, got %q", resp.Header.Get("X-Ferry-SSE"))
		}

		br := bufio.NewReader(resp.Body)
		line1, err := br.ReadString('\n')
		if err != nil || strings.TrimSpace(line1) != "data: chunk-1" {
			t.Fatalf("did not receive real-time chunk-1: line=%q err=%v", line1, err)
		}
		// Consume blank SSE separator line, then signal backend to release remaining chunks
		_, _ = br.ReadString('\n')
		close(firstChunkAck)

		rest, err := io.ReadAll(br)
		if err != nil {
			t.Fatalf("ReadAll remaining SSE chunks: %v", err)
		}
		full := line1 + "\n" + string(rest)
		if !strings.Contains(full, "data: chunk-2") || !strings.Contains(full, "data: chunk-3-done") {
			t.Fatalf("SSE stream truncated: %q", full)
		}

		// Verify FlowStore captured exact final SSE body & size
		flows := mgr.Flows().List("/events")
		if len(flows) == 0 {
			t.Fatalf("expected /events flow in FlowStore")
		}
		detail, ok := mgr.Flows().Get(flows[0].ID)
		if !ok {
			t.Fatalf("missing /events flow detail")
		}
		if detail.RespSize != int64(len(full)) || !strings.Contains(detail.RespBody, "chunk-3-done") {
			t.Fatalf("unexpected captured SSE flow: size=%d want=%d body=%q", detail.RespSize, len(full), detail.RespBody)
		}
	}

	t.Run("HTTPS_MITM_SSE", func(t *testing.T) { runSSECase(t, true) })
	t.Run("HTTP_Proxy_SSE", func(t *testing.T) { runSSECase(t, false) })
}


func TestMITM_UpstreamTLSVerificationRejectsUntrustedByDefault(t *testing.T) {
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "secret")
	}))
	defer backend.Close()

	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = store.Update(func(c *config.Settings) error {
		c.MitmEnabled = true
		c.MitmPort = pickFreePort(t)
		c.MitmDecryptMode = "all"
		c.MitmInsecureUpstream = false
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

	caPool := x509.NewCertPool()
	caPool.AppendCertsFromPEM(mgr.CA().CertPEM())
	proxyURL, _ := url.Parse("http:" + "//" + mgr.Status().ListenAddr)
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy:           http.ProxyURL(proxyURL),
			TLSClientConfig: &tls.Config{RootCAs: caPool},
		},
	}

	resp, err := client.Get(backend.URL + "/check")
	if err == nil {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Fatalf("expected untrusted upstream TLS server to fail verification, got 200 OK")
		}
	}
}

func TestMITM_PrematureUpstreamDisconnectAbortsWithoutFakeSuccess(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 2048)
				_, _ = conn.Read(buf)
				_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 4096\r\n\r\npartial-data-only")
			}(c)
		}
	}()

	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = store.Update(func(c *config.Settings) error {
		c.MitmEnabled = true
		c.MitmPort = pickFreePort(t)
		c.MitmRules = []config.MitmRule{
			{
				ID:          "rw-1",
				Name:        "Body Rewrite",
				Enabled:     true,
				Action:      "rewrite",
				URLPattern:  "127.0.0.1",
				ReplaceFind: "foo",
				ReplaceWith: "bar",
			},
		}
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

	proxyURL, _ := url.Parse("http:" + "//" + mgr.Status().ListenAddr)
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
	}
	resp, err := client.Get("http:" + "//" + ln.Addr().String() + "/truncated")
	if err == nil {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK && string(body) == "partial-data-only" {
			t.Fatalf("MITM silently forwarded truncated upstream body as 200 OK!")
		}
	}
}

func TestMITM_ReplayRejectsTruncatedAndBinaryBody(t *testing.T) {
	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(store)
	if err != nil {
		t.Fatal(err)
	}
	mgr.flows.Save(&FlowRecord{
		ID:           "f-trunc",
		Method:       "POST",
		URL:          "http:" + "//127.0.0.1:1/upload",
		Decrypted:    true,
		ReqBody:      "truncated-prefix",
		ReqTruncated: true,
	})
	mgr.flows.Save(&FlowRecord{
		ID:        "f-bin",
		Method:    "POST",
		URL:       "http:" + "//127.0.0.1:1/bin",
		Decrypted: true,
		ReqBody:   "<binary payload: 4096 bytes>",
	})
	if _, err := mgr.Replay(context.Background(), "f-trunc"); err == nil {
		t.Fatalf("expected Replay to reject truncated request body")
	}
	if _, err := mgr.Replay(context.Background(), "f-bin"); err == nil {
		t.Fatalf("expected Replay to reject binary placeholder body")
	}
}
