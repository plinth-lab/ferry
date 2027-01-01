package tunnel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"ferry/internal/config"
)

func TestAuthSignVerifyAndValidation(t *testing.T) {
	now := time.Now()
	req := AuthRequest{
		Version:   ProtocolVersion,
		DeviceID:  "dev-test-1",
		Timestamp: now.Unix(),
		Nonce:     "abcd1234",
		Signature: SignAuth("secret-token", "dev-test-1", now.Unix(), "abcd1234"),
	}
	if err := VerifyAuth("secret-token", req, now); err != nil {
		t.Fatalf("VerifyAuth valid failed: %v", err)
	}
	if err := VerifyAuth("wrong-token", req, now); err == nil {
		t.Fatalf("expected VerifyAuth to reject wrong token")
	}
	expired := req
	expired.Timestamp = now.Add(-10 * time.Minute).Unix()
	expired.Signature = SignAuth("secret-token", expired.DeviceID, expired.Timestamp, expired.Nonce)
	if err := VerifyAuth("secret-token", expired, now); err == nil {
		t.Fatalf("expected VerifyAuth to reject expired timestamp")
	}

	r, err := ValidateTunnelRule(config.TunnelRule{
		Protocol:  "http",
		LocalAddr: "3000",
		Subdomain: "My-App",
	})
	if err != nil || r.LocalAddr != "127.0.0.1:3000" || r.Subdomain != "my-app" {
		t.Fatalf("unexpected normalized HTTP rule: %+v err=%v", r, err)
	}
	if _, err := ValidateTunnelRule(config.TunnelRule{Protocol: "http", LocalAddr: "3000", Subdomain: "-bad"}); err == nil {
		t.Fatalf("expected invalid subdomain error")
	}
	if _, err := ValidateTunnelRule(config.TunnelRule{Protocol: "tcp", LocalAddr: "bad-addr", RemotePort: 9000}); err == nil {
		t.Fatalf("expected invalid local_addr error")
	}
}

func TestMuxConcurrentMultiplexedStreamsAndFlowControl(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	// Server-side echo handler on each opened stream
	srvMux := NewMuxSession(c2, true, func(st *MuxStream, payload OpenPayload) {
		defer st.Close()
		_ = st.SendOpenAck(true, "")
		_, _ = io.Copy(st, st)
		_ = st.CloseWrite()
	}, nil)
	defer srvMux.Close()

	cliMux := NewMuxSession(c1, false, nil, nil)
	defer cliMux.Close()

	// Verify Ping RTT works
	if rtt, err := cliMux.Ping(context.Background()); err != nil || rtt < 0 {
		t.Fatalf("Ping failed: rtt=%v err=%v", rtt, err)
	}

	// Stress 12 concurrent streams each sending 400 KiB (> 256 KiB initial window) to verify credit updates
	const numStreams = 12
	const payloadSize = 400 * 1024
	var wg sync.WaitGroup
	errCh := make(chan error, numStreams)

	for i := 0; i < numStreams; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			st, err := cliMux.OpenStream(ctx, OpenPayload{TunnelID: fmt.Sprintf("t-%d", idx), Protocol: "tcp"})
			if err != nil {
				errCh <- fmt.Errorf("stream %d open: %w", idx, err)
				return
			}
			defer st.Close()

			src := bytes.Repeat([]byte{byte('a' + (idx % 26)), byte('0' + (idx % 10))}, payloadSize/2)
			wantHash := sha256.Sum256(src)

			writeDone := make(chan error, 1)
			go func() {
				_, werr := st.Write(src)
				_ = st.CloseWrite()
				writeDone <- werr
			}()

			got, rerr := io.ReadAll(st)
			werr := <-writeDone
			if werr != nil || rerr != nil {
				errCh <- fmt.Errorf("stream %d io err: write=%v read=%v", idx, werr, rerr)
				return
			}
			if len(got) != len(src) || sha256.Sum256(got) != wantHash {
				errCh <- fmt.Errorf("stream %d data mismatch: len=%d want=%d", idx, len(got), len(src))
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", desc)
}

func TestRelayAndClientEndToEndHTTP_TCP_DynamicSync_AndReconnect(t *testing.T) {
	const token = "FerryRelaySecret#2027"

	// 1. Local backend HTTP service (verifies Host header rewrite & large streaming body)
	localHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/large" {
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(bytes.Repeat([]byte("FERRY-TUNNEL-DATA-"), 20000)) // ~360 KiB
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = fmt.Fprintf(w, "host=%s path=%s", r.Host, r.URL.RequestURI())
	}))
	defer localHTTP.Close()
	localHTTPAddr := strings.TrimPrefix(localHTTP.URL, "http://")

	// 2. Local backend TCP echo server
	tcpBackend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcpBackend.Close()
	go func() {
		for {
			conn, err := tcpBackend.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(conn)
		}
	}()
	localTCPAddr := tcpBackend.Addr().String()

	// 3. Start embedded ferry-relay server on loopback
	relay, err := NewRelayServer(RelayConfig{
		ControlAddr: "127.0.0.1:0",
		HTTPAddr:    "127.0.0.1:0",
		PublicHost:  "127.0.0.1",
		BaseDomain:  "tunnel.local",
		Token:       token,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := relay.Start(); err != nil {
		t.Fatal(err)
	}
	defer relay.Stop()

	controlAddr := relay.ControlAddr()
	httpIngressAddr := relay.HTTPAddr()

	// 4. Configure Ferry client store with HTTP + TCP rules
	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Update(func(s *config.Settings) error {
		s.Tunnel = config.TunnelConfig{
			Enabled:    true,
			ServerAddr: controlAddr,
			Token:      token,
			BaseDomain: "tunnel.local",
			Rules: []config.TunnelRule{
				{
					ID:         "tun-http",
					Name:       "Local API",
					Enabled:    true,
					Protocol:   "http",
					LocalAddr:  localHTTPAddr,
					Subdomain:  "api",
					HostHeader: "internal.dev:8080",
				},
				{
					ID:         "tun-tcp",
					Name:       "Local Echo",
					Enabled:    true,
					Protocol:   "tcp",
					LocalAddr:  localTCPAddr,
					RemotePort: 0, // auto-assign
				},
			},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(store)
	defer mgr.Stop()

	// TestConnection with wrong token must fail cleanly
	if _, err := mgr.TestConnection(context.Background(), config.TunnelConfig{
		ServerAddr: controlAddr,
		Token:      "bad-token",
	}); err == nil {
		t.Fatalf("expected TestConnection with wrong token to fail")
	}
	// TestConnection with right token must succeed
	probe, err := mgr.TestConnection(context.Background(), config.TunnelConfig{
		ServerAddr: controlAddr,
		Token:      token,
	})
	if err != nil || !probe.OK || probe.BaseDomain != "tunnel.local" {
		t.Fatalf("TestConnection valid failed: probe=%+v err=%v", probe, err)
	}

	// Start client supervisor
	if err := mgr.Sync(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 5*time.Second, func() bool {
		st := mgr.Status()
		return st.State == "connected" && len(st.Rules) == 2 && st.Rules[0].Status == "active" && st.Rules[1].Status == "active" && st.Rules[1].AssignedPort > 0
	}, "client connected with active HTTP and TCP bindings")

	// 5. Exercise HTTP tunnel end-to-end (Host routing + HostHeader rewrite + 360 KiB stream)
	httpClient := &http.Client{Timeout: 8 * time.Second}
	req, _ := http.NewRequest(http.MethodGet, "http://"+httpIngressAddr+"/hello?x=1", nil)
	req.Host = "api.tunnel.local"
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("HTTP tunnel GET failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "host=internal.dev:8080 path=/hello?x=1" {
		t.Fatalf("HTTP tunnel response mismatch: status=%d body=%q", resp.StatusCode, string(body))
	}

	// Large HTTP response over mux (>256 KiB window)
	reqLarge, _ := http.NewRequest(http.MethodGet, "http://"+httpIngressAddr+"/large", nil)
	reqLarge.Host = "api.tunnel.local"
	respL, err := httpClient.Do(reqLarge)
	if err != nil {
		t.Fatalf("HTTP tunnel /large failed: %v", err)
	}
	largeBytes, _ := io.ReadAll(respL.Body)
	respL.Body.Close()
	wantLarge := bytes.Repeat([]byte("FERRY-TUNNEL-DATA-"), 20000)
	if len(largeBytes) != len(wantLarge) || !bytes.Equal(largeBytes, wantLarge) {
		t.Fatalf("HTTP tunnel /large corrupted: len=%d want=%d", len(largeBytes), len(wantLarge))
	}

	// Unknown subdomain returns clean 404
	req404, _ := http.NewRequest(http.MethodGet, "http://"+httpIngressAddr+"/", nil)
	req404.Host = "missing.tunnel.local"
	resp404, err := httpClient.Do(req404)
	if err != nil {
		t.Fatalf("HTTP 404 check failed: %v", err)
	}
	_ = resp404.Body.Close()
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown subdomain, got %d", resp404.StatusCode)
	}

	// 6. Exercise TCP tunnel end-to-end
	assignedTCPPort := mgr.Status().Rules[1].AssignedPort
	tcpConn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", assignedTCPPort), 3*time.Second)
	if err != nil {
		t.Fatalf("dial TCP tunnel :%d failed: %v", assignedTCPPort, err)
	}
	msg := bytes.Repeat([]byte("tcp-echo-payload-1234567890"), 12000) // ~324 KiB
	wantHex := hex.EncodeToString(sha256.New().Sum(msg))
	_ = wantHex
	go func() {
		_, _ = tcpConn.Write(msg)
		if tc, ok := tcpConn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	echoed, err := io.ReadAll(tcpConn)
	_ = tcpConn.Close()
	if err != nil || !bytes.Equal(echoed, msg) {
		t.Fatalf("TCP tunnel echo mismatch: len=%d want=%d err=%v", len(echoed), len(msg), err)
	}

	// 7. Dynamic hot-add of a second HTTP tunnel over the live mux session without disconnect
	origSessionID := mgr.Status().SessionID
	_, err = store.Update(func(s *config.Settings) error {
		s.Tunnel.Rules = append(s.Tunnel.Rules, config.TunnelRule{
			ID:        "tun-http-2",
			Name:      "Admin",
			Enabled:   true,
			Protocol:  "http",
			LocalAddr: localHTTPAddr,
			Subdomain: "admin",
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = mgr.Sync()
	waitUntil(t, 4*time.Second, func() bool {
		st := mgr.Status()
		return len(st.Rules) == 3 && st.Rules[2].Status == "active"
	}, "dynamic third tunnel activated")
	if mgr.Status().SessionID != origSessionID {
		t.Fatalf("expected dynamic sync to reuse active session %s, got %s", origSessionID, mgr.Status().SessionID)
	}

	reqAdmin, _ := http.NewRequest(http.MethodGet, "http://"+httpIngressAddr+"/admin-ok", nil)
	reqAdmin.Host = "admin.tunnel.local"
	respAdmin, err := httpClient.Do(reqAdmin)
	if err != nil || respAdmin.StatusCode != 200 {
		t.Fatalf("dynamic admin HTTP tunnel failed: resp=%v err=%v", respAdmin, err)
	}
	_ = respAdmin.Body.Close()

	// 8. Automatic reconnect recovery after ferry-relay restarts on the same control address
	_ = relay.Stop()
	waitUntil(t, 4*time.Second, func() bool {
		return mgr.Status().State == "reconnecting"
	}, "client detects relay drop and enters reconnecting")

	relay2, err := NewRelayServer(RelayConfig{
		ControlAddr: controlAddr,
		HTTPAddr:    httpIngressAddr,
		PublicHost:  "127.0.0.1",
		BaseDomain:  "tunnel.local",
		Token:       token,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := relay2.Start(); err != nil {
		t.Fatal(err)
	}
	defer relay2.Stop()

	mgr.Reconnect()
	waitUntil(t, 5*time.Second, func() bool {
		st := mgr.Status()
		return st.State == "connected" && st.SessionID != "" && st.SessionID != origSessionID && st.Rules[0].Status == "active"
	}, "client auto-reconnected to restarted relay")

	reqAfter, _ := http.NewRequest(http.MethodGet, "http://"+httpIngressAddr+"/after-reconnect", nil)
	reqAfter.Host = "api.tunnel.local"
	respAfter, err := httpClient.Do(reqAfter)
	if err != nil || respAfter.StatusCode != 200 {
		t.Fatalf("HTTP tunnel after reconnect failed: resp=%v err=%v", respAfter, err)
	}
	_ = respAfter.Body.Close()

	finalSt := mgr.Status()
	if finalSt.TotalConns < 4 || finalSt.BytesOut == 0 {
		t.Fatalf("expected non-zero tunnel stats, got %+v", finalSt)
	}
}
