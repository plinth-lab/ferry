package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"ferry/internal/config"
	"ferry/internal/tunnel"
)

func TestTunnelHTTPAPIAndTokenMasking(t *testing.T) {
	relay, err := tunnel.NewRelayServer(tunnel.RelayConfig{
		ControlAddr: "127.0.0.1:0",
		HTTPAddr:    "127.0.0.1:0",
		BaseDomain:  "dev.local",
		Token:       "TopSecretRelay#99",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := relay.Start(); err != nil {
		t.Fatal(err)
	}
	defer relay.Stop()

	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tm := tunnel.NewManager(store)
	defer tm.Stop()
	srv := &Server{store: store, tunnel: tm}

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var rbody *bytes.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			rbody = bytes.NewReader(raw)
		} else {
			rbody = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, rbody)
		w := httptest.NewRecorder()
		switch {
		case path == "/api/tunnel/status":
			srv.handleTunnelStatus(w, req)
		case path == "/api/tunnel/config":
			srv.handleTunnelConfig(w, req)
		case path == "/api/tunnel/test":
			srv.handleTunnelTest(w, req)
		case path == "/api/tunnel/rules":
			srv.handleTunnelRules(w, req)
		case len(path) > len("/api/tunnel/rules/"):
			srv.handleTunnelRuleAction(w, req)
		}
		return w
	}

	// 1. Save relay config (disabled initially) and verify token is stored but NEVER returned
	wCfg := doJSON(http.MethodPost, "/api/tunnel/config", map[string]any{
		"enabled":     false,
		"server_addr": relay.ControlAddr(),
		"token":       "TopSecretRelay#99",
		"base_domain": "dev.local",
	})
	if wCfg.Code != http.StatusOK {
		t.Fatalf("save tunnel config failed: %d %s", wCfg.Code, wCfg.Body.String())
	}
	if bytes.Contains(wCfg.Body.Bytes(), []byte("TopSecretRelay#99")) {
		t.Fatalf("raw tunnel token leaked in config API response!")
	}

	// 2. Updating config with empty token preserves existing token
	wCfg2 := doJSON(http.MethodPost, "/api/tunnel/config", map[string]any{
		"base_domain": "custom.local",
		"token":       "",
	})
	if wCfg2.Code != http.StatusOK || store.Get().Tunnel.Token != "TopSecretRelay#99" {
		t.Fatalf("expected empty token update to preserve stored token")
	}

	// 3. TestConnection uses stored token seamlessly
	wProbe := doJSON(http.MethodPost, "/api/tunnel/test", map[string]any{})
	if wProbe.Code != http.StatusOK {
		t.Fatalf("tunnel test failed: %d %s", wProbe.Code, wProbe.Body.String())
	}

	// 4. Create HTTP tunnel rule & reject duplicate subdomain
	wRule := doJSON(http.MethodPost, "/api/tunnel/rules", map[string]any{
		"name":       "Web Dev",
		"enabled":    true,
		"protocol":   "http",
		"local_addr": "5173",
		"subdomain":  "web",
	})
	if wRule.Code != http.StatusOK {
		t.Fatalf("create rule failed: %d %s", wRule.Code, wRule.Body.String())
	}
	var created struct {
		Rule config.TunnelRule `json:"rule"`
	}
	_ = json.Unmarshal(wRule.Body.Bytes(), &created)
	if created.Rule.LocalAddr != "127.0.0.1:5173" || created.Rule.ID == "" {
		t.Fatalf("unexpected created rule: %+v", created.Rule)
	}

	wDup := doJSON(http.MethodPost, "/api/tunnel/rules", map[string]any{
		"name":       "Dup Web",
		"enabled":    true,
		"protocol":   "http",
		"local_addr": "3000",
		"subdomain":  "web",
	})
	if wDup.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on duplicate subdomain, got %d", wDup.Code)
	}

	// 5. Toggle and delete rule
	wTog := doJSON(http.MethodPost, "/api/tunnel/rules/"+created.Rule.ID+"/toggle", map[string]any{"enabled": false})
	if wTog.Code != http.StatusOK || store.Get().Tunnel.Rules[0].Enabled {
		t.Fatalf("toggle failed: %d %s", wTog.Code, wTog.Body.String())
	}
	wDel := doJSON(http.MethodDelete, "/api/tunnel/rules/"+created.Rule.ID, nil)
	if wDel.Code != http.StatusOK || len(store.Get().Tunnel.Rules) != 0 {
		t.Fatalf("delete failed: %d %s", wDel.Code, wDel.Body.String())
	}
}
