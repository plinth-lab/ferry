package ferrycore

import (
	"encoding/json"
	"strings"
	"testing"

	"ferry/internal/config"
)

func TestIOSBridgeInitLocalProxyAndState(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, nil); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	SetMemoryLimitMB(32)
	defer func() { _ = StopLocalProxy() }()

	if plat := RuntimePlatform(); !strings.Contains(plat, "/") {
		t.Fatalf("unexpected RuntimePlatform: %q", plat)
	}
	if ver := CoreVersion(); !strings.Contains(ver, "Mihomo") {
		t.Fatalf("unexpected CoreVersion: %q", ver)
	}

	if err := SetRoutingPreset("profile"); err != nil {
		t.Fatalf("SetRoutingPreset failed: %v", err)
	}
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
	if _, err := ImportProfileYAML("iOS Smoke", sampleYAML); err != nil {
		t.Fatalf("ImportProfileYAML failed: %v", err)
	}

	// Verify offline GroupsJSON matches exact Swift contract (default_group + groups[].nodes[])
	var offGroups map[string]any
	if err := json.Unmarshal([]byte(GroupsJSON()), &offGroups); err != nil {
		t.Fatalf("offline GroupsJSON invalid: %v", err)
	}
	if _, ok := offGroups["default_group"]; !ok {
		t.Fatalf("offline GroupsJSON missing default_group: %+v", offGroups)
	}
	if grps, ok := offGroups["groups"].([]any); !ok || len(grps) == 0 {
		t.Fatalf("offline GroupsJSON missing groups: %+v", offGroups)
	}

	// Verify cross-process ReloadSettings picks up external store changes
	extStore, err := config.OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore secondary failed: %v", err)
	}
	if _, err := extStore.Update(func(c *config.Settings) error {
		c.AdBlockEnabled = true
		c.Mode = "global"
		return nil
	}); err != nil {
		t.Fatalf("secondary Update failed: %v", err)
	}
	if err := ReloadSettings(); err != nil {
		t.Fatalf("ReloadSettings failed: %v", err)
	}
	var stReload map[string]any
	if err := json.Unmarshal([]byte(StatusJSON()), &stReload); err != nil {
		t.Fatalf("StatusJSON invalid: %v", err)
	}
	if stReload["mode"] != "global" || stReload["adblock_enabled"] != true {
		t.Fatalf("ReloadSettings did not refresh mode/adblock: %+v", stReload)
	}
	if profiles, ok := stReload["profiles"].([]any); !ok || len(profiles) == 0 {
		t.Fatalf("StatusJSON missing top-level profiles: %+v", stReload)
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

	var runGroups map[string]any
	if err := json.Unmarshal([]byte(GroupsJSON()), &runGroups); err != nil {
		t.Fatalf("running GroupsJSON invalid: %v", err)
	}
	if _, ok := runGroups["default_group"]; !ok {
		t.Fatalf("running GroupsJSON missing default_group: %+v", runGroups)
	}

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
