package core

import (
	"testing"

	"ferry/internal/config"

	"github.com/metacubex/mihomo/hub/executor"
	"gopkg.in/yaml.v3"
)

func TestBuildRuntimeYAML_TunDisabled(t *testing.T) {
	st := config.Settings{
		MixedPort:        17890,
		ControllerAddr:   "127.0.0.1:19091",
		ControllerSecret: "test-secret",
		Mode:             "rule",
		LogLevel:         "info",
		TunEnabled:       false,
	}

	out, err := BuildRuntimeYAML(minimalFallbackYAML(), st)
	if err != nil {
		t.Fatalf("BuildRuntimeYAML failed: %v", err)
	}

	var doc map[string]any
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal generated yaml: %v", err)
	}
	tunMap, ok := doc["tun"].(map[string]any)
	if !ok {
		t.Fatalf("expected tun map in output")
	}
	if enabled, _ := tunMap["enable"].(bool); enabled {
		t.Fatalf("expected tun.enable=false, got true")
	}
	if _, err := executor.ParseWithBytes(out); err != nil {
		t.Fatalf("mihomo ParseWithBytes failed with tun disabled: %v", err)
	}
}

func TestBuildRuntimeYAML_TunEnabledAndMihomoParse(t *testing.T) {
	for _, stack := range []string{"mixed", "gvisor", "system"} {
		t.Run("stack_"+stack, func(t *testing.T) {
			st := config.Settings{
				MixedPort:        17890,
				ControllerAddr:   "127.0.0.1:19091",
				ControllerSecret: "test-secret",
				Mode:             "rule",
				LogLevel:         "info",
				TunEnabled:       true,
				TunStack:         stack,
				TunStrictRoute:   false,
				TunExcludeRoutes: config.DefaultTunExcludeRoutes(),
			}

			out, err := BuildRuntimeYAML(minimalFallbackYAML(), st)
			if err != nil {
				t.Fatalf("BuildRuntimeYAML(%s) failed: %v", stack, err)
			}

			var doc map[string]any
			if err := yaml.Unmarshal(out, &doc); err != nil {
				t.Fatalf("unmarshal generated yaml: %v", err)
			}
			tunMap, ok := doc["tun"].(map[string]any)
			if !ok {
				t.Fatalf("expected tun map in output")
			}
			if enabled, _ := tunMap["enable"].(bool); !enabled {
				t.Fatalf("expected tun.enable=true")
			}
			if gotStack, _ := tunMap["stack"].(string); gotStack != stack {
				t.Fatalf("expected tun.stack=%s, got %s", stack, gotStack)
			}
			excludes, ok := tunMap["route-exclude-address"].([]any)
			if !ok || len(excludes) == 0 {
				t.Fatalf("expected route-exclude-address to be populated")
			}
			foundTailscale := false
			for _, item := range excludes {
				if s, _ := item.(string); s == "100.64.0.0/10" {
					foundTailscale = true
				}
			}
			if !foundTailscale {
				t.Fatalf("expected Tailscale CGNAT 100.64.0.0/10 in route-exclude-address, got %v", excludes)
			}

			dnsMap, ok := doc["dns"].(map[string]any)
			if !ok || dnsMap["enable"] != true {
				t.Fatalf("expected fake-ip DNS to be auto-injected when TUN enabled")
			}

			cfg, err := executor.ParseWithBytes(out)
			if err != nil {
				t.Fatalf("mihomo ParseWithBytes(%s) failed: %v", stack, err)
			}
			if !cfg.General.Tun.Enable {
				t.Fatalf("parsed mihomo config expected Tun.Enable=true")
			}
			if len(cfg.General.Tun.RouteExcludeAddress) == 0 {
				t.Fatalf("parsed mihomo config expected RouteExcludeAddress populated")
			}
		})
	}
}

func TestBuildRuntimeYAML_PreservesExistingDNS(t *testing.T) {
	raw := []byte(`mode: rule
dns:
  enable: true
  enhanced-mode: redir-host
  nameserver:
    - 114.114.114.114
proxies: []
proxy-groups: []
rules:
  - MATCH,DIRECT
`)
	st := config.Settings{
		MixedPort:        17890,
		ControllerAddr:   "127.0.0.1:19091",
		ControllerSecret: "test-secret",
		Mode:             "rule",
		LogLevel:         "info",
		TunEnabled:       true,
		TunStack:         "mixed",
		TunExcludeRoutes: config.DefaultTunExcludeRoutes(),
	}

	out, err := BuildRuntimeYAML(raw, st)
	if err != nil {
		t.Fatalf("BuildRuntimeYAML failed: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	dnsMap := doc["dns"].(map[string]any)
	if dnsMap["enhanced-mode"] != "redir-host" {
		t.Fatalf("expected existing DNS config preserved, got %v", dnsMap["enhanced-mode"])
	}
}

func TestBuildRuntimeYAML_QUICFallbackRules(t *testing.T) {
	st := config.Settings{
		MixedPort:        17890,
		ControllerAddr:   "127.0.0.1:19091",
		ControllerSecret: "test-secret",
		Mode:             "rule",
		LogLevel:         "info",
		MitmEnabled:      true,
		MitmBlockQUIC:    true,
		MitmAllowlist:    []string{"*.example.com", "api.test.local"},
	}
	out, err := BuildRuntimeYAML(minimalFallbackYAML(), st)
	if err != nil {
		t.Fatalf("BuildRuntimeYAML failed: %v", err)
	}
	if _, err := executor.ParseWithBytes(out); err != nil {
		t.Fatalf("mihomo ParseWithBytes failed with QUIC fallback rules: %v\n%s", err, string(out))
	}
}

func TestBuildRuntimeYAML_CustomRoutesAndPresets(t *testing.T) {
	baseYAML := []byte(`mode: rule
proxies:
  - name: Tokyo-Test
    type: direct
proxy-groups:
  - name: PROXY
    type: select
    proxies:
      - Tokyo-Test
      - DIRECT
rules:
  - DOMAIN-SUFFIX,cn,DIRECT
  - MATCH,PROXY
`)

	st := config.Settings{
		MixedPort:         17890,
		ForceProxyPort:    17891,
		ControllerAddr:    "127.0.0.1:19091",
		ControllerSecret:  "test-secret",
		Mode:              "rule",
		LogLevel:          "info",
		RoutingPreset:     "profile",
		GeoAutoUpdate:     true,
		GeoUpdateInterval: 24,
		CustomRoutes: []config.RouteRule{
			{ID: "1", Enabled: true, Type: "DOMAIN-SUFFIX", Value: "internal.corp", Target: "DIRECT"},
			{ID: "2", Enabled: true, Type: "DOMAIN", Value: "special.example.com", Target: "PROXY"},
			{ID: "3", Enabled: true, Type: "IP-CIDR", Value: "10.88.0.0/16", Target: "DIRECT"},
			{ID: "4", Enabled: false, Type: "DOMAIN-SUFFIX", Value: "disabled.example.com", Target: "REJECT"},
		},
	}
	out, err := BuildRuntimeYAML(baseYAML, st)
	if err != nil {
		t.Fatalf("BuildRuntimeYAML profile+custom failed: %v", err)
	}
	if _, err := executor.ParseWithBytes(out); err != nil {
		t.Fatalf("mihomo ParseWithBytes failed for custom routes + force-proxy listener: %v\n%s", err, string(out))
	}
	var doc map[string]any
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	listeners, _ := doc["listeners"].([]any)
	if len(listeners) != 1 {
		t.Fatalf("expected 1 force-proxy listener, got %v", doc["listeners"])
	}
	if doc["geo-auto-update"] != true {
		t.Fatalf("expected geo-auto-update=true, got %v", doc["geo-auto-update"])
	}
	rules := doc["rules"].([]any)
	if len(rules) < 5 || rules[0] != "DOMAIN-SUFFIX,internal.corp,DIRECT" || rules[1] != "DOMAIN,special.example.com,PROXY" || rules[2] != "IP-CIDR,10.88.0.0/16,DIRECT,no-resolve" {
		t.Fatalf("unexpected custom rule ordering: %v", rules)
	}

	// Verify AdBlock injects GEOSITE,category-ads-all,REJECT right after custom overrides.
	st.AdBlockEnabled = true
	outAd, err := BuildRuntimeYAML(baseYAML, st)
	if err != nil {
		t.Fatalf("BuildRuntimeYAML adblock failed: %v", err)
	}
	var docAd map[string]any
	if err := yaml.Unmarshal(outAd, &docAd); err != nil {
		t.Fatalf("unmarshal adblock: %v", err)
	}
	adRules := docAd["rules"].([]any)
	if len(adRules) < 4 || adRules[3] != "GEOSITE,category-ads-all,REJECT" {
		t.Fatalf("expected adblock rule at index 3 after custom overrides, got %v", adRules)
	}
	st.AdBlockEnabled = false

	// Verify gfw_direct preset builds expected tail MATCH,DIRECT and GEOSITE rules.
	st.RoutingPreset = "gfw_direct"
	outGFW, err := BuildRuntimeYAML(baseYAML, st)
	if err != nil {
		t.Fatalf("BuildRuntimeYAML gfw_direct failed: %v", err)
	}
	var docGFW map[string]any
	if err := yaml.Unmarshal(outGFW, &docGFW); err != nil {
		t.Fatalf("unmarshal gfw_direct: %v", err)
	}
	gfwRules := docGFW["rules"].([]any)
	if gfwRules[len(gfwRules)-1] != "MATCH,DIRECT" {
		t.Fatalf("expected gfw_direct to end with MATCH,DIRECT, got %v", gfwRules[len(gfwRules)-1])
	}

	// Verify cn_bypass preset builds expected tail MATCH,PROXY.
	st.RoutingPreset = "cn_bypass"
	outCN, err := BuildRuntimeYAML(baseYAML, st)
	if err != nil {
		t.Fatalf("BuildRuntimeYAML cn_bypass failed: %v", err)
	}
	var docCN map[string]any
	if err := yaml.Unmarshal(outCN, &docCN); err != nil {
		t.Fatalf("unmarshal cn_bypass: %v", err)
	}
	cnRules := docCN["rules"].([]any)
	if cnRules[len(cnRules)-1] != "MATCH,PROXY" {
		t.Fatalf("expected cn_bypass to end with MATCH,PROXY, got %v", cnRules[len(cnRules)-1])
	}
}

func TestBuildRuntimeYAMLWithOverride(t *testing.T) {
	baseYAML := []byte(`mode: rule
dns:
  enable: true
  enhanced-mode: fake-ip
  nameserver:
    - 223.5.5.5
proxies:
  - name: Tokyo-Reality
    type: direct
proxy-groups:
  - name: PROXY
    type: select
    proxies:
      - Tokyo-Reality
      - DIRECT
rules:
  - MATCH,PROXY
`)
	overrideYAML := []byte(`prepend-proxies:
  - name: IKUUU-HK01
    type: direct
prepend-proxy-groups:
  - name: IKUUU HK
    type: select
    proxies:
      - IKUUU-HK01
      - DIRECT
dns:
  nameserver:
    - https://1.1.1.1/dns-query
    - https://8.8.8.8/dns-query
  nameserver-policy:
    "+.tripo3d.ai":
      - https://1.1.1.1/dns-query
`)
	st := config.Settings{
		MixedPort:        54121,
		ForceProxyPort:   54122,
		SocksPort:        1086,
		HTTPPort:         1087,
		ControllerAddr:   "127.0.0.1:19091",
		ControllerSecret: "test-secret",
		Mode:             "rule",
		LogLevel:         "info",
		RoutingPreset:    "profile",
		CustomRoutes: []config.RouteRule{
			{ID: "r1", Enabled: true, Type: "DOMAIN-SUFFIX", Value: "avday.app", Target: "IKUUU HK"},
			{ID: "r2", Enabled: true, Type: "IP-CIDR", Value: "52.193.143.155/32", Target: "DIRECT"},
		},
	}
	out, err := BuildRuntimeYAMLWithOverride(baseYAML, overrideYAML, st)
	if err != nil {
		t.Fatalf("BuildRuntimeYAMLWithOverride failed: %v", err)
	}
	if _, err := executor.ParseWithBytes(out); err != nil {
		t.Fatalf("mihomo ParseWithBytes failed: %v\n%s", err, string(out))
	}
	var doc map[string]any
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc["socks-port"] != 1086 || doc["port"] != 1087 {
		t.Fatalf("expected socks-port=1086 and port=1087, got socks=%v port=%v", doc["socks-port"], doc["port"])
	}
	rules := doc["rules"].([]any)
	if rules[0] != "DOMAIN-SUFFIX,avday.app,IKUUU HK" || rules[1] != "IP-CIDR,52.193.143.155/32,DIRECT,no-resolve" {
		t.Fatalf("unexpected rules: %v", rules)
	}
	dnsMap := doc["dns"].(map[string]any)
	pol := dnsMap["nameserver-policy"].(map[string]any)
	if _, ok := pol["+.tripo3d.ai"]; !ok {
		t.Fatalf("expected merged nameserver-policy for +.tripo3d.ai, got %v", pol)
	}
}
