package ferrycore

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestIOSBridgeInitLocalProxyAndState(t *testing.T) {
	dir := t.TempDir()
	SetMemoryLimitMB(32)
	if err := Init(dir, nil); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer func() { _ = StopLocalProxy() }()

	if plat := RuntimePlatform(); !strings.Contains(plat, "/") {
		t.Fatalf("unexpected RuntimePlatform: %q", plat)
	}
	if ver := CoreVersion(); !strings.Contains(ver, "Mihomo") {
		t.Fatalf("unexpected CoreVersion: %q", ver)
	}

	// Import a minimal local YAML profile so local proxy starts cleanly
	sampleYAML := `
proxies:
  - name: "TestDirect"
    type: direct
proxy-groups:
  - name: "PROXY"
    type: select
    proxies:
      - DIRECT
rules:
  - MATCH,DIRECT
`
	if err := SetRoutingPreset("profile"); err != nil {
		t.Fatalf("SetRoutingPreset failed: %v", err)
	}
	if _, err := ImportProfileYAML("iOS Smoke", sampleYAML); err != nil {
		t.Fatalf("ImportProfileYAML failed: %v", err)
	}

	port, err := StartLocalProxy()
	if err != nil {
		t.Fatalf("StartLocalProxy failed: %v", err)
	}
	if port <= 0 {
		t.Fatalf("expected positive mixed_port, got %d", port)
	}

	var st map[string]any
	if err := json.Unmarshal([]byte(StatusJSON()), &st); err != nil {
		t.Fatalf("StatusJSON invalid: %v", err)
	}
	if st["running_mode"] != "local_proxy" {
		t.Fatalf("expected running_mode=local_proxy, got %v", st["running_mode"])
	}

	// Verify CloudSync & QuickState JSON endpoints remain valid without panics
	var syncObj map[string]any
	if err := json.Unmarshal([]byte(CloudSyncStatusJSON()), &syncObj); err != nil {
		t.Fatalf("CloudSyncStatusJSON invalid: %v", err)
	}
	var quickObj map[string]any
	if err := json.Unmarshal([]byte(ConnectQuickStateJSON()), &quickObj); err != nil {
		t.Fatalf("ConnectQuickStateJSON invalid: %v", err)
	}

	if err := StopLocalProxy(); err != nil {
		t.Fatalf("StopLocalProxy failed: %v", err)
	}
	var stAfter map[string]any
	_ = json.Unmarshal([]byte(StatusJSON()), &stAfter)
	if stAfter["running_mode"] != "" {
		t.Fatalf("expected empty running_mode after stop, got %v", stAfter["running_mode"])
	}
}
