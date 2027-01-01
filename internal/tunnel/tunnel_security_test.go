package tunnel

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"ferry/internal/config"
)

func TestTunnelSecurityReplayTamperLoopbackAndDeadlines(t *testing.T) {
	now := time.Now()
	specs := []TunnelSpec{{ID: "t1", Protocol: "http", Subdomain: "api"}}
	req := AuthRequest{
		Version:   ProtocolVersion,
		DeviceID:  "dev-sec",
		Timestamp: now.Unix(),
		Nonce:     "nonce-fixed-01",
		Tunnels:   specs,
		Signature: SignAuth("tok-123", "dev-sec", now.Unix(), "nonce-fixed-01", specs...),
	}
	if err := VerifyAuth("tok-123", req, now); err != nil {
		t.Fatalf("valid signed request rejected: %v", err)
	}
	tampered := req
	tampered.Tunnels = []TunnelSpec{{ID: "t1", Protocol: "http", Subdomain: "evil"}}
	if err := VerifyAuth("tok-123", tampered, now); err == nil {
		t.Fatalf("expected tampered tunnel specs to fail HMAC verification")
	}

	relay, err := NewRelayServer(RelayConfig{
		ControlAddr: "127.0.0.1:0",
		HTTPAddr:    "127.0.0.1:0",
		BaseDomain:  "tunnel.local",
		Token:       "tok-123",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := relay.Start(); err != nil {
		t.Fatal(err)
	}
	defer relay.Stop()

	sendAuth := func() AuthResponse {
		c, derr := net.DialTimeout("tcp", relay.ControlAddr(), 3*time.Second)
		if derr != nil {
			t.Fatal(derr)
		}
		defer c.Close()
		_ = writeAll(c, []byte(ProtocolMagic))
		_ = WriteFrame(c, Frame{Type: FrameAuth, Payload: marshalJSON(req)})
		f, rerr := ReadFrame(c)
		if rerr != nil {
			t.Fatal(rerr)
		}
		var resp AuthResponse
		_ = json.Unmarshal(f.Payload, &resp)
		return resp
	}
	if r1 := sendAuth(); !r1.OK {
		t.Fatalf("first auth expected OK, got %+v", r1)
	}
	if r2 := sendAuth(); r2.OK || !strings.Contains(r2.Error, "replay") {
		t.Fatalf("replayed nonce should be blocked, got %+v", r2)
	}

	if _, err := ValidateTunnelRule(config.TunnelRule{
		Protocol:  "http",
		LocalAddr: "192.168.1.10:8080",
		Subdomain: "lan",
	}); err == nil {
		t.Fatalf("expected non-loopback target to be blocked by default")
	}
	if _, err := ValidateTunnelRule(config.TunnelRule{
		Protocol:         "http",
		LocalAddr:        "192.168.1.10:8080",
		Subdomain:        "lan",
		AllowNonLoopback: true,
	}); err != nil {
		t.Fatalf("expected explicit AllowNonLoopback to pass, got %v", err)
	}

	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()
	srvMux := NewMuxSession(c2, true, func(st *MuxStream, _ OpenPayload) {
		_ = st.SendOpenAck(true, "")
		<-st.sess.Done()
	}, nil)
	defer srvMux.Close()
	cliMux := NewMuxSession(c1, false, nil, nil)
	defer cliMux.Close()

	st, err := cliMux.OpenStream(context.Background(), OpenPayload{TunnelID: "t1", Protocol: "tcp"})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.SetReadDeadline(time.Now().Add(80 * time.Millisecond))
	buf := make([]byte, 16)
	_, rerr := st.Read(buf)
	if rerr != os.ErrDeadlineExceeded {
		t.Fatalf("expected os.ErrDeadlineExceeded, got %v", rerr)
	}

	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = store.Update(func(c *config.Settings) error {
		c.Tunnel = config.TunnelConfig{
			Enabled:    true,
			ServerAddr: relay.ControlAddr(),
			Token:      "tok-123",
		}
		return nil
	})
	mgr := NewManager(store)
	defer mgr.Stop()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			switch idx % 3 {
			case 0:
				_ = mgr.Sync()
			case 1:
				mgr.Reconnect()
			default:
				mgr.Stop()
			}
		}(i)
	}
	wg.Wait()
}
