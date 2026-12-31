package core

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"ferry/internal/config"

	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/component/profile/cachefile"
	"github.com/metacubex/mihomo/component/resolver"
	mconfig "github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/constant/features"
	"github.com/metacubex/mihomo/hub"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/hub/route"
	"github.com/metacubex/mihomo/tunnel"
	"gopkg.in/yaml.v3"
)

// Engine wraps the embedded Mihomo kernel lifecycle.
type Engine struct {
	mu           sync.Mutex
	store        *config.Store
	running      bool
	tunActive    bool
	tunFD            int
	tunLocalMitmPort int
	groupOrder []string
	nodePool        []NodeInfo
	autoRegionNames []string
	startedAt    time.Time
	lastReloadAt time.Time
	lastError    string
	activeName   string
}

// Status describes the current runtime state of the embedded kernel.
type Status struct {
	Running       bool     `json:"running"`
	CoreVersion   string   `json:"core_version"`
	BuildTags     []string `json:"build_tags,omitempty"`
	TunPrivileged bool     `json:"tun_privileged"`
	TunActive     bool     `json:"tun_active"`
	StartedAt     int64    `json:"started_at"`
	LastReloadAt  int64    `json:"last_reload_at"`
	ActiveProfile string   `json:"active_profile"`
	LastError     string   `json:"last_error,omitempty"`
}

// NewEngine creates an embedded Mihomo controller bound to store.
func NewEngine(store *config.Store) *Engine {
	return &Engine{store: store}
}

// SetTunFD attaches an externally owned TUN file descriptor (e.g. Android VpnService.Builder.establish().detachFd()).
func (e *Engine) SetTunFD(fd int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tunFD = fd
}

// SetTunLocalMitmPort routes TUN TCP traffic through an in-process local MITM proxy (e.g. 127.0.0.1:18888)
// using IN-TYPE,TUN rules while traffic returning from MITM via mixed-port uses normal proxy rules (zero loop).
func (e *Engine) SetTunLocalMitmPort(port int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tunLocalMitmPort = port
}

// BuildTags returns Mihomo compile-time feature tags (e.g. with_gvisor).
func BuildTags() []string {
	return features.Tags()
}

// MihomoVersion extracts the embedded mihomo module version from build info.
func MihomoVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range bi.Deps {
			if dep.Path == "github.com/metacubex/mihomo" && dep.Version != "" {
				return dep.Version
			}
		}
	}
	return C.Version
}

// Start initializes Mihomo's home directory and loads the active profile (or fallback config).
func (e *Engine) Start() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	route.SetEmbedMode(true)
	coreDir := e.store.CoreDir()
	C.SetHomeDir(coreDir)
	runtimePath := filepath.Join(coreDir, "runtime.yaml")
	C.SetConfig(runtimePath)

	if err := mconfig.Init(coreDir); err != nil {
		e.lastError = err.Error()
		return fmt.Errorf("init mihomo home dir: %w", err)
	}

	warn, err := e.applyLocked()
	if err != nil {
		e.lastError = err.Error()
		return err
	}

	now := time.Now()
	e.running = true
	e.startedAt = now
	e.lastReloadAt = now
	e.lastError = warn
	return nil
}

// Reload regenerates runtime.yaml from current settings & active profile and applies it in-process.
func (e *Engine) Reload() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	warn, err := e.applyLocked()
	if err != nil {
		e.lastError = err.Error()
		return err
	}
	e.running = true
	e.lastReloadAt = time.Now()
	e.lastError = warn
	return nil
}

// Stop gracefully shuts down the embedded Mihomo kernel.
func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.running {
		return
	}
	executor.Shutdown()
	e.running = false
	e.tunActive = false
}

// Status returns a snapshot of engine runtime status.
func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()

	st := Status{
		Running:       e.running,
		CoreVersion:   MihomoVersion(),
		BuildTags:     BuildTags(),
		TunPrivileged: HasTunPrivilege(),
		TunActive:     e.tunActive,
		ActiveProfile: e.activeName,
		LastError:     e.lastError,
	}
	if !e.startedAt.IsZero() {
		st.StartedAt = e.startedAt.Unix()
	}
	if !e.lastReloadAt.IsZero() {
		st.LastReloadAt = e.lastReloadAt.Unix()
	}
	return st
}

// ValidateYAML checks whether raw Clash/Mihomo YAML can be parsed cleanly by the embedded kernel.
func (e *Engine) ValidateYAML(raw []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	C.SetHomeDir(e.store.CoreDir())
	st := e.store.Get()
	merged, err := BuildRuntimeYAML(raw, st)
	if err != nil {
		return err
	}
	if _, err := executor.ParseWithBytes(merged); err != nil {
		return fmt.Errorf("mihomo config check failed: %w", err)
	}
	return nil
}

func (e *Engine) applyLocked() (string, error) {
	st := e.store.Get()
	warning := ""

	if e.tunFD > 0 {
		st.TunEnabled = true
	} else if st.TunEnabled && !HasTunPrivilege() {
		st.TunEnabled = false
		warning = "TUN 已开启但当前进程缺少 root/管理员权限，已降级为普通代理模式"
	}

	enabledIDs := EffectiveEnabledProfileIDs(st)
	profileByID := make(map[string]config.ProfileMeta, len(st.Profiles))
	for _, p := range st.Profiles {
		profileByID[p.ID] = p
	}

	var inputs []ProfileInput
	var selected map[string]string
	activeName := "(内置直连默认配置)"

	for idx, id := range enabledIDs {
		p, ok := profileByID[id]
		if !ok {
			continue
		}
		data, err := os.ReadFile(e.store.ProfilePath(p.File))
		if err != nil {
			return "", fmt.Errorf("read profile %q: %w", p.Name, err)
		}
		var ovData []byte
		if idx == 0 && strings.TrimSpace(p.OverrideFile) != "" {
			if ov, err := os.ReadFile(e.store.OverridePath(p.OverrideFile)); err == nil {
				ovData = ov
			} else if !os.IsNotExist(err) {
				return "", fmt.Errorf("read profile override %q: %w", p.OverrideFile, err)
			}
		}
		inputs = append(inputs, ProfileInput{
			Meta:        p,
			Raw:         data,
			OverrideRaw: ovData,
		})
		if idx == 0 {
			selected = p.Selected
			activeName = p.Name
		}
	}

	if len(inputs) == 0 {
		inputs = []ProfileInput{{Raw: minimalFallbackYAML()}}
	} else if len(inputs) > 1 {
		activeName = fmt.Sprintf("%s (+%d 订阅)", activeName, len(inputs)-1)
	}

	merged, nodePool, autoRegions, err := BuildRuntimeYAMLMultiWithTunOptions(inputs, st, e.tunFD, e.tunLocalMitmPort)
	if err != nil {
		return "", err
	}

	runtimePath := filepath.Join(e.store.CoreDir(), "runtime.yaml")
	if err := os.WriteFile(runtimePath, merged, 0o600); err != nil {
		return "", fmt.Errorf("write runtime.yaml: %w", err)
	}

	opts := []hub.Option{
		hub.WithExternalController(st.ControllerAddr),
		hub.WithSecret(st.ControllerSecret),
	}
	if err := hub.Parse(merged, opts...); err != nil {
		return "", fmt.Errorf("apply mihomo config: %w", err)
	}

	applyInitialSelections(selected)
	e.activeName = activeName
	e.tunActive = st.TunEnabled
	e.groupOrder = extractGroupOrder(merged)
	e.nodePool = nodePool
	e.autoRegionNames = autoRegions
	return warning, nil
}

func applyInitialSelections(selected map[string]string) {
	if len(selected) == 0 {
		return
	}
	proxies := tunnel.Proxies()
	cache := cachefile.Cache()
	var existing map[string]string
	if cache != nil {
		existing = cache.SelectedMap()
	}
	for groupName, target := range selected {
		if target == "" {
			continue
		}
		if existing != nil && existing[groupName] != "" {
			continue
		}
		p, ok := proxies[groupName]
		if !ok {
			continue
		}
		if sel, ok := p.Adapter().(outboundgroup.SelectAble); ok {
			if err := sel.Set(target); err == nil && cache != nil {
				cache.SetSelected(groupName, target)
			}
		}
	}
}

func minimalFallbackYAML() []byte {
	return []byte(`mode: rule
allow-lan: false
log-level: warning
proxies: []
proxy-groups: []
rules:
  - MATCH,DIRECT
`)
}

// BuildRuntimeYAML takes a user/subscription YAML and safely overrides ports,
// controller bindings, and TUN/DNS blocks according to Ferry settings.
func BuildRuntimeYAML(raw []byte, st config.Settings) ([]byte, error) {
	return BuildRuntimeYAMLWithOverride(raw, nil, st)
}

// BuildRuntimeYAMLWithOverride merges optional profile override YAML (proxies, proxy-groups, dns)
// onto the base profile before applying Ferry runtime settings and routing rules.
func BuildRuntimeYAMLWithOverride(raw, overrideRaw []byte, st config.Settings) ([]byte, error) {
	out, _, _, err := BuildRuntimeYAMLMulti([]ProfileInput{{Raw: raw, OverrideRaw: overrideRaw}}, st)
	return out, err
}

// BuildRuntimeYAMLMulti merges one or more enabled profiles, resolves CustomGroups,
// applies ServiceRoutes, routing presets, AdBlock, Hosts, DNS and TUN overrides.
func BuildRuntimeYAMLMulti(inputs []ProfileInput, st config.Settings) ([]byte, []NodeInfo, []string, error) {
	return BuildRuntimeYAMLMultiWithTunFD(inputs, st, 0)
}

func BuildRuntimeYAMLMultiWithTunFD(inputs []ProfileInput, st config.Settings, tunFD int) ([]byte, []NodeInfo, []string, error) {
	return BuildRuntimeYAMLMultiWithTunOptions(inputs, st, tunFD, 0)
}

func BuildRuntimeYAMLMultiWithTunOptions(inputs []ProfileInput, st config.Settings, tunFD int, tunLocalMitmPort int) ([]byte, []NodeInfo, []string, error) {
	doc, nodePool, autoRegions, err := mergeProfilesAndCustomGroups(inputs, st)
	if err != nil {
		return nil, nil, nil, err
	}

	for _, k := range []string{
		"port",
		"socks-port",
		"redir-port",
		"tproxy-port",
		"external-controller-unix",
		"external-controller-pipe",
		"external-controller-tls",
		"external-ui",
		"external-ui-url",
	} {
		delete(doc, k)
	}

	doc["mixed-port"] = st.MixedPort
	if st.SocksPort > 0 && st.SocksPort <= 65535 && st.SocksPort != st.MixedPort && st.SocksPort != st.ForceProxyPort {
		doc["socks-port"] = st.SocksPort
	}
	if st.HTTPPort > 0 && st.HTTPPort <= 65535 && st.HTTPPort != st.MixedPort && st.HTTPPort != st.ForceProxyPort && st.HTTPPort != st.SocksPort {
		doc["port"] = st.HTTPPort
	}
	doc["allow-lan"] = st.AllowLAN
	if st.AllowLAN {
		doc["bind-address"] = "*"
	} else {
		doc["bind-address"] = "127.0.0.1"
	}
	doc["mode"] = st.Mode
	doc["log-level"] = st.LogLevel
	doc["ipv6"] = st.IPv6
	doc["unified-delay"] = true
	doc["external-controller"] = st.ControllerAddr
	doc["secret"] = st.ControllerSecret

	if st.TunEnabled {
		stack := strings.ToLower(strings.TrimSpace(st.TunStack))
		if stack != "mixed" && stack != "gvisor" && stack != "system" {
			stack = config.DefaultTunStack
		}
		var tunCfg map[string]any
		if tunFD > 0 {
			tunCfg = map[string]any{
				"enable":                true,
				"stack":                 "gvisor",
				"mtu":                   9000,
				"inet4-address":         []string{"172.19.0.1/30"},
				"file-descriptor":       tunFD,
				"auto-route":            false,
				"auto-detect-interface": false,
				"strict-route":          false,
				"dns-hijack":            []string{"any:53", "tcp://any:53"},
			}
		} else {
			tunCfg = map[string]any{
				"enable":                true,
				"stack":                 stack,
				"auto-route":            true,
				"auto-detect-interface": true,
				"strict-route":          st.TunStrictRoute,
				"dns-hijack":            []string{"any:53", "tcp://any:53"},
			}
			if len(st.TunExcludeRoutes) > 0 {
				tunCfg["route-exclude-address"] = st.TunExcludeRoutes
			}
		}
		doc["tun"] = tunCfg
		ensureTunDNS(doc)
	} else {
		doc["tun"] = map[string]any{
			"enable": false,
		}
	}

	if st.HostsEnabled && len(st.Hosts) > 0 {
		hostsMap, _ := doc["hosts"].(map[string]any)
		if hostsMap == nil {
			hostsMap = map[string]any{}
		}
		for k, v := range st.Hosts {
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			if k != "" && v != "" {
				hostsMap[k] = v
			}
		}
		doc["hosts"] = hostsMap
		dnsMap, _ := doc["dns"].(map[string]any)
		if dnsMap == nil {
			dnsMap = map[string]any{"enable": true}
		}
		dnsMap["use-hosts"] = true
		doc["dns"] = dnsMap
	}

	profileCfg, _ := doc["profile"].(map[string]any)
	if profileCfg == nil {
		profileCfg = map[string]any{}
	}
	profileCfg["store-selected"] = true
	if _, exists := profileCfg["store-fake-ip"]; !exists {
		profileCfg["store-fake-ip"] = false
	}
	doc["profile"] = profileCfg

	doc["external-controller-cors"] = map[string]any{
		"allow-private-network": true,
		"allow-origins":         []string{"*"},
	}

	if st.GeoAutoUpdate {
		doc["geo-auto-update"] = true
		interval := st.GeoUpdateInterval
		if interval <= 0 {
			interval = config.DefaultGeoUpdateInterval
		}
		doc["geo-update-interval"] = interval
	} else {
		doc["geo-auto-update"] = false
	}

	applyRoutingPolicy(doc, st)

	if st.MitmEnabled && st.MitmBlockQUIC {
		injectQUICFallbackRules(doc, st)
	}

	if tunFD > 0 && tunLocalMitmPort > 0 {
		doc["mode"] = "rule"
		proxiesList, _ := doc["proxies"].([]any)
		proxiesList = append(proxiesList, map[string]any{
			"name":   "LOCAL_MITM",
			"type":   "http",
			"server": "127.0.0.1",
			"port":   tunLocalMitmPort,
		})
		doc["proxies"] = proxiesList
		prepend := []any{
			"AND,((IN-TYPE,TUN),(NETWORK,UDP),(DST-PORT,443)),REJECT",
			"AND,((IN-TYPE,TUN),(NETWORK,TCP)),LOCAL_MITM",
		}
		if existing, ok := doc["rules"].([]any); ok {
			doc["rules"] = append(prepend, existing...)
		} else {
			doc["rules"] = append(prepend, "MATCH,DIRECT")
		}
	}

	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("marshal runtime yaml: %w", err)
	}
	return out, nodePool, autoRegions, nil
}

// GeoFileInfo describes a Geo database file inside CoreDir.
type GeoFileInfo struct {
	Name      string `json:"name"`
	Exists    bool   `json:"exists"`
	Size      int64  `json:"size"`
	UpdatedAt int64  `json:"updated_at"`
}

// GeoFilesInfo returns metadata about local Geo database files.
func (e *Engine) GeoFilesInfo() []GeoFileInfo {
	names := []string{"geosite.dat", "geoip.dat", "Country.mmdb", "ASN.mmdb"}
	out := make([]GeoFileInfo, 0, len(names))
	for _, name := range names {
		info := GeoFileInfo{Name: name}
		if fi, err := os.Stat(filepath.Join(e.store.CoreDir(), name)); err == nil {
			info.Exists = true
			info.Size = fi.Size()
			info.UpdatedAt = fi.ModTime().Unix()
		}
		out = append(out, info)
	}
	return out
}

// ProxyGroups returns available proxy group names from the running Mihomo kernel.
func extractGroupOrder(raw []byte) []string {
	var doc struct {
		ProxyGroups []struct {
			Name   string `yaml:"name"`
			Hidden bool   `yaml:"hidden"`
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	out := make([]string, 0, len(doc.ProxyGroups))
	for _, g := range doc.ProxyGroups {
		if g.Hidden {
			continue
		}
		if n := strings.TrimSpace(g.Name); n != "" && n != "GLOBAL" {
			out = append(out, n)
		}
	}
	return out
}

// NodePool returns a snapshot of all concrete nodes merged across enabled subscriptions.
// AutoRegionGroupNames returns names of proxy groups automatically synthesized by region.
func (e *Engine) AutoRegionGroupNames() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]string, len(e.autoRegionNames))
	copy(out, e.autoRegionNames)
	return out
}

func (e *Engine) NodePool() []NodeInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]NodeInfo, len(e.nodePool))
	copy(out, e.nodePool)
	return out
}

func (e *Engine) ProxyGroups() []string {
	proxies := tunnel.Proxies()
	valid := make(map[string]bool)
	for name, p := range proxies {
		if name == "GLOBAL" || strings.HasPrefix(name, "规则链 · ") {
			continue
		}
		t := p.Type().String()
		if t == "Selector" || t == "URLTest" || t == "Fallback" || t == "LoadBalance" {
			valid[name] = true
		}
	}

	e.mu.Lock()
	order := append([]string(nil), e.groupOrder...)
	e.mu.Unlock()

	groups := make([]string, 0, len(valid))
	seen := make(map[string]bool, len(valid))
	for _, name := range order {
		if valid[name] && !seen[name] {
			seen[name] = true
			groups = append(groups, name)
		}
	}
	var rest []string
	for name := range valid {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	// Alphabetical fallback for any runtime-only group not listed in YAML
	for i := 0; i < len(rest); i++ {
		for j := i + 1; j < len(rest); j++ {
			if rest[i] > rest[j] {
				rest[i], rest[j] = rest[j], rest[i]
			}
		}
	}
	return append(groups, rest...)
}

// DefaultProxyGroup returns the active default outbound group name.
func (e *Engine) DefaultProxyGroup() string {
	st := e.store.Get()
	groups := e.ProxyGroups()
	if st.RoutingProxyGroup != "" {
		for _, g := range groups {
			if g == st.RoutingProxyGroup {
				return g
			}
		}
	}
	for _, g := range groups {
		if g == "PROXY" {
			return g
		}
	}
	if len(groups) > 0 {
		return groups[0]
	}
	return "DIRECT"
}

// HostMatchResult describes how the running Mihomo kernel actually routes a given hostname/IP.
type HostMatchResult struct {
	Mode   string `json:"mode"`   // "rule", "global", "direct"
	Action string `json:"action"` // "proxy", "direct", "reject"
	Target string `json:"target"` // matched rule adapter name, e.g. "PROXY", "DIRECT", "REJECT"
	Node   string `json:"node"`   // unwrapped leaf outbound node, e.g. "Tokyo-Reality", "DIRECT"
	Rule   string `json:"rule"`   // e.g. "GeoSite(gfw)", "DomainSuffix(example.com)", "Match"
}

// MatchHost evaluates the live Mihomo rule chain for host without opening an outbound connection.
func (e *Engine) MatchHost(host string) HostMatchResult {
	mode := tunnel.Mode().String()
	proxies := tunnel.Proxies()
	res := HostMatchResult{
		Mode:   mode,
		Action: "direct",
		Target: "DIRECT",
		Node:   "DIRECT",
		Rule:   "",
	}

	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return res
	}

	classify := func(adapter C.Proxy, ruleLabel string) HostMatchResult {
		if adapter == nil {
			res.Rule = ruleLabel
			return res
		}
		target := adapter.Name()
		leaf := adapter
		meta := &C.Metadata{NetWork: C.TCP, Host: host, DstPort: 443}
		for cur := adapter; cur != nil; cur = cur.Unwrap(meta, false) {
			leaf = cur
		}
		node := leaf.Name()
		action := "proxy"
		switch leaf.Type() {
		case C.Direct:
			action = "direct"
		case C.Reject, C.RejectDrop:
			action = "reject"
		default:
			if strings.EqualFold(node, "DIRECT") || strings.EqualFold(target, "DIRECT") {
				action = "direct"
			} else if strings.EqualFold(node, "REJECT") || strings.EqualFold(target, "REJECT") {
				action = "reject"
			}
		}
		return HostMatchResult{
			Mode:   mode,
			Action: action,
			Target: target,
			Node:   node,
			Rule:   ruleLabel,
		}
	}

	switch mode {
	case "direct":
		return HostMatchResult{Mode: mode, Action: "direct", Target: "DIRECT", Node: "DIRECT", Rule: "Mode(direct)"}
	case "global":
		return classify(proxies["GLOBAL"], "Mode(global)")
	}

	meta := &C.Metadata{
		NetWork: C.TCP,
		DstPort: 443,
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		meta.DstIP = addr.Unmap()
	} else {
		meta.Host = host
	}

	resolved := meta.DstIP.IsValid()
	helper := C.RuleMatchHelper{
		ResolveIP: func() {
			if resolved || meta.Host == "" {
				return
			}
			resolved = true
			ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
			defer cancel()
			if ip, err := resolver.ResolveIP(ctx, meta.Host); err == nil && ip.IsValid() {
				meta.DstIP = ip.Unmap()
			}
		},
	}

	for _, rule := range tunnel.Rules() {
		matched, ada := rule.Match(meta, helper)
		if !matched {
			continue
		}
		adapter, ok := proxies[ada]
		if !ok {
			continue
		}
		if adapter.Type() == C.Pass {
			continue
		}
		label := rule.RuleType().String()
		if payload := rule.Payload(); payload != "" {
			label = fmt.Sprintf("%s(%s)", label, payload)
		}
		return classify(adapter, label)
	}

	return classify(proxies["DIRECT"], "Fallback")
}

func resolveDocProxyTargets(doc map[string]any, preferred string) (defaultGroup string, validTargets map[string]bool) {
	validTargets = map[string]bool{
		"DIRECT":     true,
		"REJECT":     true,
		"COMPATIBLE": true,
		"PASS":       true,
	}
	var firstSelect, firstGroup string
	hasProxy := false

	if groups, ok := doc["proxy-groups"].([]any); ok {
		for _, item := range groups {
			gm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _ := gm["name"].(string)
			gtype, _ := gm["type"].(string)
			if name == "" {
				continue
			}
			validTargets[name] = true
			if name == "PROXY" {
				hasProxy = true
			}
			if firstGroup == "" && name != "GLOBAL" {
				firstGroup = name
			}
			if firstSelect == "" && strings.EqualFold(gtype, "select") && name != "GLOBAL" {
				firstSelect = name
			}
		}
	}
	if proxies, ok := doc["proxies"].([]any); ok {
		for _, item := range proxies {
			pm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if name, _ := pm["name"].(string); name != "" {
				validTargets[name] = true
			}
		}
	}

	switch {
	case preferred != "" && validTargets[preferred]:
		defaultGroup = preferred
	case hasProxy:
		defaultGroup = "PROXY"
	case firstSelect != "":
		defaultGroup = firstSelect
	case firstGroup != "":
		defaultGroup = firstGroup
	default:
		defaultGroup = "DIRECT"
	}
	return defaultGroup, validTargets
}

func applyRoutingPolicy(doc map[string]any, st config.Settings) {
	defaultGroup, validTargets := resolveDocProxyTargets(doc, st.RoutingProxyGroup)

	// Dedicated loopback listener that forces all traffic through defaultGroup (for Chrome "全部走代理" mode
	// without switching global Mihomo mode or affecting other apps).
	if st.ForceProxyPort > 0 && st.ForceProxyPort != st.MixedPort {
		var listeners []any
		if existing, ok := doc["listeners"].([]any); ok {
			for _, item := range existing {
				if lm, ok := item.(map[string]any); ok {
					if name, _ := lm["name"].(string); name == "lp-force-proxy" {
						continue
					}
				}
				listeners = append(listeners, item)
			}
		}
		listeners = append(listeners, map[string]any{
			"name":   "lp-force-proxy",
			"type":   "mixed",
			"port":   st.ForceProxyPort,
			"listen": "127.0.0.1",
			"udp":    true,
			"proxy":  defaultGroup,
		})
		doc["listeners"] = listeners
	}

	resolveTarget := func(raw string) string {
		t := strings.TrimSpace(raw)
		if t == "" || strings.EqualFold(t, "PROXY") {
			if validTargets["PROXY"] {
				return "PROXY"
			}
			return defaultGroup
		}
		if validTargets[t] {
			return t
		}
		return ""
	}

	var synthesizedGroups []any
	usedSynthNames := make(map[string]bool)

	var customLines []any
	for _, r := range st.CustomRoutes {
		if !r.Enabled {
			continue
		}
		rtype := strings.ToUpper(strings.TrimSpace(r.Type))
		val := strings.TrimSpace(r.Value)
		if val == "" || strings.ContainsAny(val, ",\r\n") {
			continue
		}

		// Resolve single or multiple targets in priority order
		rawList := r.Targets
		if len(rawList) == 0 && strings.TrimSpace(r.Target) != "" {
			rawList = []string{r.Target}
		}
		var resolved []string
		seenT := make(map[string]bool)
		for _, item := range rawList {
			rt := resolveTarget(item)
			if rt != "" && !seenT[rt] {
				seenT[rt] = true
				resolved = append(resolved, rt)
			}
		}
		if len(resolved) == 0 {
			resolved = []string{defaultGroup}
		}

		target := resolved[0]
		if len(resolved) >= 2 {
			strat := strings.ToLower(strings.TrimSpace(r.Strategy))
			if strat != "url-test" && strat != "select" {
				strat = "fallback"
			}
			prefix := "规则链 · "
			if strat == "select" {
				prefix = "规则 · "
			}
			gName := prefix + val
			if usedSynthNames[gName] || validTargets[gName] {
				gName = fmt.Sprintf("%s%s (%s)", prefix, val, r.ID)
			}
			usedSynthNames[gName] = true
			validTargets[gName] = true

			members := make([]any, 0, len(resolved))
			for _, m := range resolved {
				members = append(members, m)
			}
			gMap := map[string]any{
				"name":    gName,
				"type":    strat,
				"proxies": members,
			}
			if strat == "fallback" || strat == "url-test" {
				gMap["url"] = "http:" + "//www.gstatic.com/generate_204"
				gMap["interval"] = 300
				gMap["tolerance"] = 50
				gMap["hidden"] = true
			}
			synthesizedGroups = append(synthesizedGroups, gMap)
			target = gName
		}

		switch rtype {
		case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "GEOSITE":
			customLines = append(customLines, fmt.Sprintf("%s,%s,%s", rtype, val, target))
		case "IP-CIDR", "IP-CIDR6", "GEOIP":
			customLines = append(customLines, fmt.Sprintf("%s,%s,%s,no-resolve", rtype, val, target))
		}
	}
	if len(synthesizedGroups) > 0 {
		existingG, _ := doc["proxy-groups"].([]any)
		doc["proxy-groups"] = append(existingG, synthesizedGroups...)
	}

	var adBlockLines []any
	if st.AdBlockEnabled {
		adBlockLines = append(adBlockLines, "GEOSITE,category-ads-all,REJECT")
	}

	var baseRules []any
	switch st.RoutingPreset {
	case "gfw_direct":
		baseRules = []any{
			"GEOSITE,private,DIRECT",
			"GEOIP,LAN,DIRECT,no-resolve",
			"GEOSITE,cn,DIRECT",
			fmt.Sprintf("GEOSITE,gfw,%s", defaultGroup),
			fmt.Sprintf("GEOSITE,google,%s", defaultGroup),
			fmt.Sprintf("GEOSITE,github,%s", defaultGroup),
			fmt.Sprintf("GEOSITE,openai,%s", defaultGroup),
			fmt.Sprintf("GEOSITE,anthropic,%s", defaultGroup),
			fmt.Sprintf("GEOSITE,telegram,%s", defaultGroup),
			fmt.Sprintf("GEOIP,telegram,%s,no-resolve", defaultGroup),
			"MATCH,DIRECT",
		}
	case "cn_bypass":
		baseRules = []any{
			"GEOSITE,private,DIRECT",
			"GEOIP,LAN,DIRECT,no-resolve",
			"GEOSITE,cn,DIRECT",
			"GEOIP,CN,DIRECT",
			fmt.Sprintf("MATCH,%s", defaultGroup),
		}
	default: // "profile"
		if existing, ok := doc["rules"].([]any); ok && len(existing) > 0 {
			baseRules = existing
		} else {
			baseRules = []any{"MATCH,DIRECT"}
		}
	}

	serviceLines := expandServiceRules(st.ServiceRoutes, validTargets)

	if len(customLines) > 0 || len(adBlockLines) > 0 || len(serviceLines) > 0 || st.RoutingPreset != "profile" {
		combined := make([]any, 0, len(customLines)+len(adBlockLines)+len(serviceLines)+len(baseRules))
		combined = append(combined, customLines...)
		combined = append(combined, adBlockLines...)
		combined = append(combined, serviceLines...)
		combined = append(combined, baseRules...)
		doc["rules"] = combined
	}
}

func applyProfileOverride(doc, ov map[string]any) {
	if prep, ok := ov["prepend-proxies"].([]any); ok && len(prep) > 0 {
		existing, _ := doc["proxies"].([]any)
		doc["proxies"] = mergeNamedItems(prep, existing)
	}
	if app, ok := ov["append-proxies"].([]any); ok && len(app) > 0 {
		existing, _ := doc["proxies"].([]any)
		doc["proxies"] = mergeNamedItems(existing, app)
	}
	if prep, ok := ov["prepend-proxy-groups"].([]any); ok && len(prep) > 0 {
		existing, _ := doc["proxy-groups"].([]any)
		doc["proxy-groups"] = mergeNamedItems(prep, existing)
	}
	if app, ok := ov["append-proxy-groups"].([]any); ok && len(app) > 0 {
		existing, _ := doc["proxy-groups"].([]any)
		doc["proxy-groups"] = mergeNamedItems(existing, app)
	}
	if dnsOv, ok := ov["dns"].(map[string]any); ok && len(dnsOv) > 0 {
		baseDNS, _ := doc["dns"].(map[string]any)
		if baseDNS == nil {
			baseDNS = map[string]any{}
		}
		doc["dns"] = deepMergeMap(baseDNS, dnsOv)
	}
}

func mergeNamedItems(first, second []any) []any {
	out := make([]any, 0, len(first)+len(second))
	seen := make(map[string]bool, len(first)+len(second))
	add := func(items []any) {
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				if name, _ := m["name"].(string); name != "" {
					if seen[name] {
						continue
					}
					seen[name] = true
				}
			}
			out = append(out, item)
		}
	}
	add(first)
	add(second)
	return out
}

func deepMergeMap(base, override map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(override))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range override {
		if om, ok := v.(map[string]any); ok {
			if bm, ok2 := out[k].(map[string]any); ok2 {
				out[k] = deepMergeMap(bm, om)
				continue
			}
		}
		out[k] = v
	}
	return out
}

func injectQUICFallbackRules(doc map[string]any, st config.Settings) {
	var prepend []any
	if st.MitmDecryptAll || st.MitmDecryptMode == "all" || st.MitmDecryptMode == "smart" {
		prepend = append(prepend, "AND,((NETWORK,UDP),(DST-PORT,443)),REJECT")
	} else {
		seen := make(map[string]bool)
		for _, raw := range st.MitmAllowlist {
			pat := strings.ToLower(strings.TrimSpace(raw))
			if pat == "" {
				continue
			}
			if pat == "*" {
				prepend = []any{"AND,((NETWORK,UDP),(DST-PORT,443)),REJECT"}
				break
			}
			if strings.HasPrefix(pat, "*.") {
				suffix := strings.TrimPrefix(pat, "*.")
				if suffix != "" && !strings.Contains(suffix, "*") && !seen["suffix:"+suffix] {
					seen["suffix:"+suffix] = true
					prepend = append(prepend, fmt.Sprintf("AND,((NETWORK,UDP),(DST-PORT,443),(DOMAIN-SUFFIX,%s)),REJECT", suffix))
				}
			} else if !strings.Contains(pat, "*") && !seen["domain:"+pat] {
				seen["domain:"+pat] = true
				prepend = append(prepend, fmt.Sprintf("AND,((NETWORK,UDP),(DST-PORT,443),(DOMAIN,%s)),REJECT", pat))
			}
		}
	}
	if len(prepend) == 0 {
		return
	}
	if existing, ok := doc["rules"].([]any); ok {
		doc["rules"] = append(prepend, existing...)
	} else {
		doc["rules"] = append(prepend, "MATCH,DIRECT")
	}
}

func ensureTunDNS(doc map[string]any) {
	mustFilter := []string{
		"*.lan",
		"*.local",
		"*.localhost",
		"*.arpa",
		"*.ts.net",
		"*.tailscale.com",
		"time.*.com",
		"ntp.*.com",
		"localhost.ptlogin2.qq.com",
	}
	// Ensure *.localhost resolves to 127.0.0.1 even for non-Chromium tools (curl/Python/Safari) under TUN DNS
	hostsMap, _ := doc["hosts"].(map[string]any)
	if hostsMap == nil {
		hostsMap = map[string]any{}
	}
	if _, exists := hostsMap["+.localhost"]; !exists {
		hostsMap["+.localhost"] = "127.0.0.1"
	}
	doc["hosts"] = hostsMap

	dnsCfg, _ := doc["dns"].(map[string]any)
	if dnsCfg != nil {
		if enabled, ok := dnsCfg["enable"].(bool); ok && enabled {
			existing := toStringSlice(dnsCfg["fake-ip-filter"])
			seen := make(map[string]bool, len(existing))
			for _, item := range existing {
				seen[strings.ToLower(item)] = true
			}
			for _, item := range mustFilter {
				if !seen[strings.ToLower(item)] {
					existing = append(existing, item)
					seen[strings.ToLower(item)] = true
				}
			}
			dnsCfg["fake-ip-filter"] = existing
			dnsCfg["use-hosts"] = true
			dnsCfg["use-system-hosts"] = true
			doc["dns"] = dnsCfg
			return
		}
	}
	doc["dns"] = map[string]any{
		"enable":         true,
		"enhanced-mode":  "fake-ip",
		"use-hosts":        true,
		"use-system-hosts": true,
		"fake-ip-range":  "198.18.0.1/16",
		"fake-ip-filter": mustFilter,
		"default-nameserver": []string{
			"223.6.6.6",
			"119.29.29.29",
			"8.8.8.8",
		},
		"nameserver": []string{
			"223.5.5.5",
			"119.29.29.29",
			"8.8.8.8",
		},
	}
}

func toStringSlice(v any) []string {
	switch arr := v.(type) {
	case []string:
		return append([]string(nil), arr...)
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if str, ok := item.(string); ok && strings.TrimSpace(str) != "" {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}
