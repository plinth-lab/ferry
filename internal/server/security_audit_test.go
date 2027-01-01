package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"ferry/internal/config"
	"ferry/internal/core"
)

func TestSettingsRedactionAndLocalGuardDefenses(t *testing.T) {
	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Update(func(c *config.Settings) error {
		c.ControllerSecret = "ctrl-secret-111"
		c.Tunnel.Token = "relay-secret-222"
		c.Sync.Password = "webdav-pass-333"
		c.Sync.SecretKey = "s3-secret-444"
		c.Sync.Passphrase = "e2e-passphrase-555"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	eng := core.NewEngine(store)
	srv := &Server{store: store, engine: eng}

	// 1. /api/status must NEVER leak any secret
	reqSt := httptest.NewRequest(http.MethodGet, "http:"+"//127.0.0.1:19090/api/status", nil)
	wSt := httptest.NewRecorder()
	srv.handleStatus(wSt, reqSt)
	if wSt.Code != http.StatusOK {
		t.Fatalf("handleStatus returned %d", wSt.Code)
	}
	for _, secret := range []string{"ctrl-secret-111", "relay-secret-222", "webdav-pass-333", "s3-secret-444", "e2e-passphrase-555"} {
		if bytes.Contains(wSt.Body.Bytes(), []byte(secret)) {
			t.Fatalf("secret %q leaked in /api/status response", secret)
		}
	}

	// 2. redactSettings directly clears all 5 secret fields
	red := redactSettings(store.Get())
	if red.ControllerSecret != "" || red.Tunnel.Token != "" || red.Sync.Password != "" || red.Sync.SecretKey != "" || red.Sync.Passphrase != "" {
		t.Fatalf("redactSettings left secret fields populated: %+v", red)
	}

	// 3. localGuard blocks DNS rebinding Host, cross-site Fetch Metadata, and non-loopback privileged kill
	guarded := srv.localGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	reqRebind := httptest.NewRequest(http.MethodGet, "http:"+"//127.0.0.1:19090/api/status", nil)
	reqRebind.Host = "evil-rebind.localtest:19090"
	wRebind := httptest.NewRecorder()
	guarded.ServeHTTP(wRebind, reqRebind)
	if wRebind.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for untrusted Host header, got %d", wRebind.Code)
	}

	reqXSite := httptest.NewRequest(http.MethodPost, "http:"+"//127.0.0.1:19090/api/devtools/ports/kill", nil)
	reqXSite.Header.Set("Sec-Fetch-Site", "cross-site")
	wXSite := httptest.NewRecorder()
	guarded.ServeHTTP(wXSite, reqXSite)
	if wXSite.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site Sec-Fetch-Site mutation, got %d", wXSite.Code)
	}

	reqRemoteKill := httptest.NewRequest(http.MethodPost, "http:"+"//127.0.0.1:19090/api/devtools/ports/kill", nil)
	reqRemoteKill.RemoteAddr = "192.168.1.99:54321"
	wRemoteKill := httptest.NewRecorder()
	guarded.ServeHTTP(wRemoteKill, reqRemoteKill)
	if wRemoteKill.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback privileged kill, got %d", wRemoteKill.Code)
	}

	if isTrustedLocalOrigin("http:" + "//sub.localhost:8080") {
		t.Fatalf("wildcard *.localhost origin should not be trusted")
	}
}
