package core

import (
	"testing"

	"github.com/metacubex/mihomo/hub/executor"
	"gopkg.in/yaml.v3"

	"ferry/internal/config"
)

func TestBuildRuntimeYAMLMultiAndServices(t *testing.T) {
	primaryYAML := []byte(`mode: rule
proxies:
  - name: Tokyo-Reality
    type: direct
  - name: Tokyo-Hysteria2
    type: direct
proxy-groups:
  - name: PROXY
    type: select
    proxies:
      - Tokyo-Reality
      - Tokyo-Hysteria2
      - DIRECT
rules:
  - MATCH,PROXY
`)

	secondaryYAML := []byte(`mode: rule
proxies:
  - name: 🇭🇰 香港S01
    type: direct
  - name: 🇭🇰 香港S03 | IEPL
    type: direct
  - name: 🇯🇵 日本S01 | IEPL
    type: direct
  - name: 🇸🇬 新加坡S01
    type: direct
  - name: 🇦🇷 阿根廷S01
    type: direct
proxy-groups:
  - name: 🔰 选择节点
    type: select
    proxies:
      - 🇭🇰 香港S01
`)

	st := config.Settings{
		MixedPort:        17890,
		ForceProxyPort:   17891,
		ControllerAddr:   "127.0.0.1:19091",
		ControllerSecret: "test-secret",
		Mode:             "rule",
		LogLevel:         "info",
		RoutingPreset:    "profile",
		AutoRegionGroups: true,
		CustomRoutes: []config.RouteRule{
			// Single target pointing directly to auto-generated region group!
			{ID: "r1", Enabled: true, Type: "DOMAIN-SUFFIX", Value: "avday.app", Target: "IKUUU 🇭🇰 香港"},
			// Multi-target rule with fallback strategy (synthesizes hidden fallback group!)
			{
				ID:       "r2",
				Enabled:  true,
				Type:     "DOMAIN-SUFFIX",
				Value:    "tripo3d.ai",
				Targets:  []string{"Tokyo-Hysteria2", "IKUUU 🇯🇵 日本", "IKUUU 🇭🇰 香港"},
				Strategy: "fallback",
			},
			// Multi-target rule with select strategy (synthesizes visible select group!)
			{
				ID:       "r3",
				Enabled:  true,
				Type:     "DOMAIN-SUFFIX",
				Value:    "demo.example.com",
				Targets:  []string{"IKUUU 🇸🇬 新加坡", "IKUUU 🌍 其它地区"},
				Strategy: "select",
			},
		},
		ServiceRoutes: map[string]string{
			"apple":    "DIRECT",
			"telegram": "IKUUU 🇭🇰 香港",
		},
	}

	inputs := []ProfileInput{
		{Meta: config.ProfileMeta{ID: "p-vps", Name: "VPS"}, Raw: primaryYAML},
		{Meta: config.ProfileMeta{ID: "p-ikuuu", Name: "iKuuu_V2.yaml", Prefix: "IKUUU"}, Raw: secondaryYAML},
	}

	out, nodes, autoRegions, err := BuildRuntimeYAMLMulti(inputs, st)
	if err != nil {
		t.Fatalf("BuildRuntimeYAMLMulti failed: %v", err)
	}
	if len(nodes) != 7 {
		t.Fatalf("expected 7 merged nodes, got %d", len(nodes))
	}
	if len(autoRegions) != 4 {
		t.Fatalf("expected 4 auto region groups (HK/JP/SG/Other), got %v", autoRegions)
	}

	var doc map[string]any
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	groups := doc["proxy-groups"].([]any)
	foundHK, foundChain, foundSelect := false, false, false
	for _, gAny := range groups {
		gm := gAny.(map[string]any)
		switch gm["name"] {
		case "IKUUU 🇭🇰 香港":
			foundHK = true
			plist := gm["proxies"].([]any)
			if len(plist) != 3 || plist[0] != "IKUUU-🇭🇰 香港S01" || plist[1] != "IKUUU-🇭🇰 香港S03 | IEPL" {
				t.Fatalf("unexpected auto HK members: %v", plist)
			}
		case "规则链 · tripo3d.ai":
			foundChain = true
			if gm["type"] != "fallback" || gm["hidden"] != true {
				t.Fatalf("expected hidden fallback chain group, got %+v", gm)
			}
		case "规则 · demo.example.com":
			foundSelect = true
			if gm["type"] != "select" {
				t.Fatalf("expected select rule group, got %+v", gm)
			}
		}
	}
	if !foundHK || !foundChain || !foundSelect {
		t.Fatalf("missing expected groups: hk=%v chain=%v select=%v", foundHK, foundChain, foundSelect)
	}

	rules := doc["rules"].([]any)
	if rules[0] != "DOMAIN-SUFFIX,avday.app,IKUUU 🇭🇰 香港" ||
		rules[1] != "DOMAIN-SUFFIX,tripo3d.ai,规则链 · tripo3d.ai" ||
		rules[2] != "DOMAIN-SUFFIX,demo.example.com,规则 · demo.example.com" {
		t.Fatalf("unexpected rules: %v", rules)
	}

	// Verify real Mihomo engine parses auto regions + hidden fallback chain + select multi-target cleanly
	st.ServiceRoutes = nil
	out2, _, _, err := BuildRuntimeYAMLMulti(inputs, st)
	if err != nil {
		t.Fatalf("BuildRuntimeYAMLMulti without service routes failed: %v", err)
	}
	if _, err := executor.ParseWithBytes(out2); err != nil {
		t.Fatalf("mihomo ParseWithBytes failed: %v\n%s", err, string(out2))
	}
}
