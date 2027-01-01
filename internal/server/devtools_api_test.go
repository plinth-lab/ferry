package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"ferry/internal/config"
)

func TestDevToolsHostsAndPortsAPI(t *testing.T) {
	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{store: store}

	doJSON := func(method, path string, body any, remoteAddr string) *httptest.ResponseRecorder {
		t.Helper()
		var rbody *bytes.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			rbody = bytes.NewReader(raw)
		} else {
			rbody = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, rbody)
		if remoteAddr != "" {
			req.RemoteAddr = remoteAddr
		}
		w := httptest.NewRecorder()
		switch {
		case path == "/api/devtools/hosts":
			srv.handleDevToolsHosts(w, req)
		case path == "/api/devtools/hosts/toggle":
			srv.handleDevToolsHostsToggle(w, req)
		case path == "/api/devtools/hosts/profiles":
			srv.handleDevToolsHostsProfiles(w, req)
		case len(path) > len("/api/devtools/hosts/profiles/"):
			srv.handleDevToolsHostsProfileAction(w, req)
		case path == "/api/devtools/ports":
			srv.handleDevToolsPorts(w, req)
		case path == "/api/devtools/ports/sentinel":
			srv.handleDevToolsSentinelPorts(w, req)
		case path == "/api/devtools/ports/kill":
			srv.handleDevToolsPortKill(w, req)
		}
		return w
	}

	// 1. Create two Hosts environments: Dev & Staging
	w1 := doJSON(http.MethodPost, "/api/devtools/hosts/profiles", map[string]any{
		"name":     "本地联调",
		"color":    "blue",
		"enabled":  true,
		"raw_text": "127.0.0.1 api.app.local\n127.0.0.1 auth.app.local",
	}, "")
	if w1.Code != http.StatusOK {
		t.Fatalf("create dev profile failed: %d %s", w1.Code, w1.Body.String())
	}
	var resp1 struct {
		Profile        config.HostsProfile `json:"profile"`
		EffectiveHosts map[string]string   `json:"effective_hosts"`
	}
	_ = json.Unmarshal(w1.Body.Bytes(), &resp1)
	if resp1.Profile.ID == "" || resp1.EffectiveHosts["api.app.local"] != "127.0.0.1" {
		t.Fatalf("unexpected dev profile response: %+v", resp1)
	}

	w2 := doJSON(http.MethodPost, "/api/devtools/hosts/profiles", map[string]any{
		"name":     "测试服",
		"color":    "orange",
		"enabled":  false,
		"raw_text": "10.0.1.20 api.app.local",
	}, "")
	if w2.Code != http.StatusOK {
		t.Fatalf("create staging profile failed: %d %s", w2.Code, w2.Body.String())
	}
	var resp2 struct {
		Profile config.HostsProfile `json:"profile"`
	}
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)

	// 2. One-click exclusive switch to Staging -> Dev auto-disabled, api.app.local now resolves to 10.0.1.20
	w3 := doJSON(http.MethodPost, "/api/devtools/hosts/profiles/"+resp2.Profile.ID+"/activate", map[string]any{
		"exclusive": true,
	}, "")
	if w3.Code != http.StatusOK {
		t.Fatalf("exclusive activate failed: %d %s", w3.Code, w3.Body.String())
	}
	var resp3 struct {
		Profiles       []config.HostsProfile `json:"profiles"`
		EffectiveHosts map[string]string     `json:"effective_hosts"`
	}
	_ = json.Unmarshal(w3.Body.Bytes(), &resp3)
	if resp3.EffectiveHosts["api.app.local"] != "10.0.1.20" || len(resp3.EffectiveHosts) != 1 {
		t.Fatalf("exclusive switch failed: %+v", resp3.EffectiveHosts)
	}
	if store.Get().Hosts["api.app.local"] != "10.0.1.20" {
		t.Fatalf("legacy Settings.Hosts not synced after exclusive switch")
	}

	// 3. Reject invalid hosts syntax cleanly (HTTP 400)
	wBad := doJSON(http.MethodPost, "/api/devtools/hosts/profiles", map[string]any{
		"name":     "非法环境",
		"raw_text": "999.999.999.999 bad.local",
	}, "")
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid IP, got %d", wBad.Code)
	}

	// 4. Sentinel ports add/remove & scan
	wSent := doJSON(http.MethodPost, "/api/devtools/ports/sentinel", map[string]any{"add": 3000}, "")
	if wSent.Code != http.StatusOK {
		t.Fatalf("add sentinel port failed: %d %s", wSent.Code, wSent.Body.String())
	}
	if len(store.Get().SentinelPorts) != 1 || store.Get().SentinelPorts[0] != 3000 {
		t.Fatalf("expected SentinelPorts=[3000], got %+v", store.Get().SentinelPorts)
	}

	// 5. Non-loopback kill request must be rejected with 403 Forbidden
	wKillRemote := doJSON(http.MethodPost, "/api/devtools/ports/kill", map[string]any{"pid": 12345, "port": 3000}, "192.168.31.88:55123")
	if wKillRemote.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback kill, got %d %s", wKillRemote.Code, wKillRemote.Body.String())
	}
}
