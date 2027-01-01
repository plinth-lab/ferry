// Package ferrycore exposes the embedded Ferry + Mihomo proxy core for Android/iOS via gomobile bind.
package ferrycore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/component/dialer"
	"github.com/metacubex/mihomo/component/profile/cachefile"
	C "github.com/metacubex/mihomo/constant"
	LC "github.com/metacubex/mihomo/listener/config"
	"github.com/metacubex/mihomo/hub"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/listener"
	"github.com/metacubex/mihomo/tunnel"

	"ferry/internal/config"
	"ferry/internal/core"
	"ferry/internal/mitm"
	"ferry/internal/profile"
	cloudsync "ferry/internal/sync"
)

const defaultTestURL = "http://www.gstatic.com/generate_204"

// SocketProtector is implemented by Android VpnService to protect outbound sockets from looping back into TUN.
type SocketProtector interface {
	Protect(fd int32) bool
}

// groupProxiesAdapter matches Mihomo v1.19+ Selector/URLTest/Fallback/LoadBalance adapters.
type groupProxiesAdapter interface {
	Now() string
	Proxies() []C.Proxy
}

type groupAllAdapter interface {
	Now() string
	All() []string
}

var (
	mu          sync.Mutex
	store       *config.Store
	engine      *core.Engine
	profiles    *profile.Manager
	mitmMgr     *mitm.Manager
	syncMgr     *cloudsync.Manager
	protector   SocketProtector
	runningMode string // "", "standalone", "desktop_mitm", "desktop_proxy"
	activeTunFD  int
	lastError    string
	delayMu      sync.Mutex
	testedFailed = map[string]bool{}
)

// CoreVersion returns the embedded Mihomo core version and build tags.
func CoreVersion() string {
	tags := strings.Join(core.BuildTags(), ",")
	if tags == "" {
		tags = "default"
	}
	return fmt.Sprintf("Mihomo %s (%s)", core.MihomoVersion(), tags)
}

// Init initializes persistent storage, memory limits, and the Android VpnService socket hook.
func Init(dataDir string, sp SocketProtector) error {
	mu.Lock()
	defer mu.Unlock()

	if strings.TrimSpace(dataDir) == "" {
		return errors.New("dataDir is required")
	}

	if runtime.GOOS == "ios" {
		debug.SetMemoryLimit(42 << 20)
		debug.SetGCPercent(25)
	} else {
		debug.SetMemoryLimit(96 << 20)
		debug.SetGCPercent(40)
	}

	protector = sp
	if sp != nil {
		dialer.DefaultSocketHook = func(network, address string, conn syscall.RawConn) error {
			var protectErr error
			if err := conn.Control(func(fd uintptr) {
				if !sp.Protect(int32(fd)) {
					protectErr = fmt.Errorf("vpn protect fd %d failed", fd)
				}
			}); err != nil {
				return err
			}
			return protectErr
		}
	}

	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("mkdir dataDir: %w", err)
	}
	_ = os.Setenv("HOME", dataDir)
	initAndroidSystemDNS()

	st, err := config.OpenStore(dataDir)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	_, _ = st.Update(func(cfg *config.Settings) error {
		if cfg.RoutingPreset == "" || cfg.RoutingPreset == "profile" {
			cfg.RoutingPreset = "cn_bypass"
		}
		cfg.SysProxyEnabled = false
		cfg.AllowLAN = false
		cfg.UIAddr = "127.0.0.1:19090"
		cfg.ControllerAddr = "127.0.0.1:19091"
		return nil
	})

	store = st
	engine = core.NewEngine(st)
	profiles = profile.NewManager(st, engine)
	if mm, err := mitm.NewManager(st); err == nil {
		mitmMgr = mm
	}
	platformTag := runtime.GOOS
	if platformTag != "android" && platformTag != "ios" {
		platformTag = "mobile"
	}
	syncMgr = cloudsync.NewManager(st, engine, platformTag)
	initConnectManager(st, mitmMgr)
	if syncMgr != nil {
		syncMgr.SetOnApplied(func() {
			if cm, err := requireConnectMgr(); err == nil {
				cm.ReloadQuickState()
			}
		})
	}
	return nil
}

// StartStandaloneVPN starts the embedded Mihomo kernel attached directly to Android VpnService's TUN fd.
func StartStandaloneVPN(tunFD int32) error {
	mu.Lock()
	defer mu.Unlock()

	if engine == nil || store == nil {
		return errors.New("ferrycore not initialized")
	}
	if tunFD <= 0 {
		return errors.New("invalid tunFD")
	}

	// Ensure stale LastTunConf does not skip ReCreateTun if Android reuses the same FD number
	if mitmMgr != nil {
		mitmMgr.Stop()
	}
	engine.SetTunLocalMitmPort(0)
	listener.ReCreateTun(LC.Tun{Enable: false}, tunnel.Tunnel)
	engine.SetTunFD(int(tunFD))
	if err := engine.Start(); err != nil {
		lastError = err.Error()
		engine.SetTunFD(0)
		return err
	}
	if !listener.LastTunConf.Enable {
		lastError = "TUN 监听器未能启动（请确认核心包含 cmfa+with_gvisor 标签）"
		engine.SetTunFD(0)
		return errors.New(lastError)
	}
	activeTunFD = int(tunFD)
	runningMode = "standalone"
	lastError = ""
	return nil
}

// StartUpstreamRelayVPN attaches Android VpnService's TUN fd to Mihomo and forwards traffic
// through an upstream HTTP proxy (for Desktop MITM capture :18888 or Desktop proxy :54121).
func StartUpstreamRelayVPN(tunFD int32, upstreamHost string, upstreamPort int32, modeTag string) error {
	mu.Lock()
	defer mu.Unlock()

	if store == nil || engine == nil {
		return errors.New("ferrycore not initialized")
	}
	if tunFD <= 0 {
		return errors.New("invalid tunFD")
	}
	upstreamHost = strings.TrimSpace(upstreamHost)
	if upstreamHost == "" || upstreamPort <= 0 || upstreamPort > 65535 {
		return errors.New("invalid upstream proxy host/port")
	}

	C.SetHomeDir(store.CoreDir())
	st := store.Get()

	relayYAML := fmt.Sprintf(`mixed-port: %d
allow-lan: false
mode: global
log-level: warning
ipv6: false
external-controller: %s
secret: %s
dns:
  enable: true
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  nameserver:
    - 223.5.5.5
    - 119.29.29.29
    - 1.1.1.1
tun:
  enable: true
  stack: gvisor
  mtu: 9000
  inet4-address:
    - 172.19.0.1/30
  file-descriptor: %d
  auto-route: false
  auto-detect-interface: false
  strict-route: false
  dns-hijack:
    - any:53
    - tcp://any:53
proxies:
  - name: DESKTOP_UPSTREAM
    type: http
    server: %s
    port: %d
rules:
  - IP-CIDR,%s/32,DIRECT,no-resolve
  - MATCH,DESKTOP_UPSTREAM
`, st.MixedPort, st.ControllerAddr, st.ControllerSecret, tunFD, upstreamHost, upstreamPort, upstreamHost)

	listener.ReCreateTun(LC.Tun{Enable: false}, tunnel.Tunnel)
	opts := []hub.Option{
		hub.WithExternalController(st.ControllerAddr),
		hub.WithSecret(st.ControllerSecret),
	}
	if err := hub.Parse([]byte(relayYAML), opts...); err != nil {
		lastError = err.Error()
		return fmt.Errorf("start relay vpn: %w", err)
	}
	if !listener.LastTunConf.Enable {
		lastError = "抓包中继 TUN 监听器未能启动"
		return errors.New(lastError)
	}
	if g, ok := tunnel.Proxies()["GLOBAL"]; ok {
		if sel, ok2 := g.Adapter().(outboundgroup.SelectAble); ok2 {
			_ = sel.Set("DESKTOP_UPSTREAM")
		}
	}

	activeTunFD = int(tunFD)
	if modeTag == "" {
		modeTag = "desktop_mitm"
	}
	runningMode = modeTag
	lastError = ""
	return nil
}

// StopVPN stops the running Mihomo engine and clears the attached TUN fd.
func StopVPN() error {
	mu.Lock()
	defer mu.Unlock()

	if mitmMgr != nil {
		mitmMgr.Stop()
	}
	if engine != nil {
		engine.SetTunLocalMitmPort(0)
		engine.SetTunFD(0)
		engine.Stop()
	}
	if runningMode != "" || activeTunFD > 0 {
		listener.ReCreateTun(LC.Tun{Enable: false}, tunnel.Tunnel)
		executor.Shutdown()
	}
	activeTunFD = 0
	runningMode = ""
	return nil
}

// StatusJSON returns a JSON snapshot of core status, settings, profiles, rules, groups, and service routes.
func StatusJSON() string {
	mu.Lock()
	st := store
	eng := engine
	rm := runningMode
	lerr := lastError
	mu.Unlock()

	out := map[string]any{
		"initialized":  st != nil,
		"core_version": CoreVersion(),
		"running_mode": rm,
		"running":      rm != "",
		"last_error":   lerr,
	}
	if st != nil {
		cfg := st.Get()
		out["mode"] = cfg.Mode
		out["routing_preset"] = cfg.RoutingPreset
		out["adblock_enabled"] = cfg.AdBlockEnabled
		out["auto_region_groups"] = cfg.AutoRegionGroups
		out["mixed_port"] = cfg.MixedPort
		out["profiles"] = cfg.Profiles
		out["active_profile_id"] = cfg.ActiveProfileID
		out["enabled_profile_ids"] = cfg.EnabledProfileIDs
		out["custom_routes"] = cfg.CustomRoutes
		out["custom_routes_count"] = len(cfg.CustomRoutes)
		out["custom_groups"] = cfg.CustomGroups
		out["service_routes"] = cfg.ServiceRoutes
	}
	if eng != nil {
		out["engine"] = eng.Status()
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}

func extractGroupMembers(p C.Proxy, proxies map[string]C.Proxy) (string, []C.Proxy, bool) {
	if gp, ok := p.Adapter().(groupProxiesAdapter); ok {
		return gp.Now(), gp.Proxies(), true
	}
	if ga, ok := p.Adapter().(groupAllAdapter); ok {
		all := ga.All()
		out := make([]C.Proxy, 0, len(all))
		for _, n := range all {
			if np, exists := proxies[n]; exists {
				out = append(out, np)
			}
		}
		return ga.Now(), out, true
	}
	if raw, err := p.MarshalJSON(); err == nil {
		var m struct {
			Now string   `json:"now"`
			All []string `json:"all"`
		}
		if json.Unmarshal(raw, &m) == nil && len(m.All) > 0 {
			out := make([]C.Proxy, 0, len(m.All))
			for _, n := range m.All {
				if np, exists := proxies[n]; exists {
					out = append(out, np)
				}
			}
			return m.Now, out, true
		}
	}
	return "", nil, false
}

// resolveRunningLeaf recursively follows nested proxy groups until reaching an actual outbound leaf.
func resolveRunningLeaf(start string, proxies map[string]C.Proxy) string {
	cur := start
	visited := make(map[string]bool, 8)
	for i := 0; i < 8; i++ {
		if cur == "" || visited[cur] {
			break
		}
		visited[cur] = true
		p, ok := proxies[cur]
		if !ok {
			break
		}
		nowName, _, isGroup := extractGroupMembers(p, proxies)
		if !isGroup || nowName == "" {
			break
		}
		cur = nowName
	}
	return cur
}

// GroupsJSON returns current Mihomo proxy groups + primary-first all_nodes + resolved main outbound.
// When VPN/engine is stopped, falls back cleanly to OfflinePreview() so nodes remain visible and selectable.
func GroupsJSON() string {
	mu.Lock()
	eng := engine
	st := store
	mode := runningMode
	mu.Unlock()

	type nodeItem struct {
		Name         string `json:"name"`
		Type         string `json:"type"`
		Delay        int    `json:"delay"`
		ProfileID    string `json:"profile_id,omitempty"`
		ProfileName  string `json:"profile_name,omitempty"`
		IsPrimarySub bool   `json:"is_primary_sub,omitempty"`
	}
	type groupItem struct {
		Name        string     `json:"name"`
		Type        string     `json:"type"`
		Now         string     `json:"now"`
		ResolvedNow string     `json:"resolved_now,omitempty"`
		Selectable  bool       `json:"selectable"`
		IsMain      bool       `json:"is_main,omitempty"`
		Nodes       []nodeItem `json:"nodes"`
	}

	proxies := tunnel.Proxies()
	var names []string
	if eng != nil && mode != "" {
		names = eng.ProxyGroups()
	}
	if len(names) == 0 && mode != "" {
		for k, p := range proxies {
			t := p.Type()
			if t == C.Selector || t == C.URLTest || t == C.Fallback || t == C.LoadBalance {
				if k != "GLOBAL" {
					names = append(names, k)
				}
			}
		}
		sort.Strings(names)
	}

	// Offline fallback: VPN not started yet -> parse enabled subscriptions directly
	if len(names) == 0 && eng != nil {
		prev := eng.OfflinePreview()
		raw, _ := json.Marshal(prev)
		return string(raw)
	}

	defaultGroup := ""
	if eng != nil {
		defaultGroup = eng.DefaultProxyGroup()
	}

	primaryProfileID := ""
	if st != nil {
		primaryProfileID = st.Get().ActiveProfileID
	}

	// Build primary-first ordered all_nodes from engine.NodePool()
	var pool []core.NodeInfo
	if eng != nil {
		pool = eng.NodePool()
	}
	poolMeta := make(map[string]core.NodeInfo, len(pool))
	allNodes := make([]nodeItem, 0, len(pool))
	delayMu.Lock()
	for _, n := range pool {
		poolMeta[n.Name] = n
		d := 0
		if np, ok := proxies[n.Name]; ok {
			rawDelay := np.LastDelayForTestUrl(defaultTestURL)
			if rawDelay > 0 && rawDelay < 65535 {
				d = int(rawDelay)
			} else if testedFailed[n.Name] {
				d = -1
			}
		}
		allNodes = append(allNodes, nodeItem{
			Name:         n.Name,
			Type:         n.Type,
			Delay:        d,
			ProfileID:    n.ProfileID,
			ProfileName:  n.ProfileName,
			IsPrimarySub: n.ProfileID == primaryProfileID,
		})
	}
	delayMu.Unlock()

	seen := make(map[string]bool, len(names))
	groups := make([]groupItem, 0, len(names))
	mainNow := ""
	mainResolved := ""

	for _, gn := range names {
		if seen[gn] || gn == "GLOBAL" {
			continue
		}
		seen[gn] = true
		p, ok := proxies[gn]
		if !ok {
			continue
		}
		nowName, members, ok := extractGroupMembers(p, proxies)
		if !ok {
			continue
		}
		_, selectable := p.Adapter().(outboundgroup.SelectAble)
		nodes := make([]nodeItem, 0, len(members))
		delayMu.Lock()
		for _, np := range members {
			rawDelay := np.LastDelayForTestUrl(defaultTestURL)
			d := 0
			if rawDelay > 0 && rawDelay < 65535 {
				d = int(rawDelay)
			} else if testedFailed[np.Name()] {
				d = -1
			}
			meta := poolMeta[np.Name()]
			nodes = append(nodes, nodeItem{
				Name:         np.Name(),
				Type:         np.Type().String(),
				Delay:        d,
				ProfileID:    meta.ProfileID,
				ProfileName:  meta.ProfileName,
				IsPrimarySub: meta.ProfileID != "" && meta.ProfileID == primaryProfileID,
			})
		}
		delayMu.Unlock()

		resNow := resolveRunningLeaf(nowName, proxies)
		isMain := gn == defaultGroup
		if isMain {
			mainNow = nowName
			mainResolved = resNow
		}
		groups = append(groups, groupItem{
			Name:        gn,
			Type:        p.Type().String(),
			Now:         nowName,
			ResolvedNow: resNow,
			Selectable:  selectable,
			IsMain:      isMain,
			Nodes:       nodes,
		})
	}

	if mainNow == "" && len(groups) > 0 {
		defaultGroup = groups[0].Name
		groups[0].IsMain = true
		mainNow = groups[0].Now
		mainResolved = groups[0].ResolvedNow
	}

	raw, _ := json.Marshal(map[string]any{
		"default_group": defaultGroup,
		"main_now":      mainNow,
		"main_resolved": mainResolved,
		"all_nodes":     allNodes,
		"groups":        groups,
	})
	return string(raw)
}

// SelectNode switches the active node inside a Selector group and persists it.
// Works both while VPN is running and offline (pre-selection persists into ActiveProfile.Selected).
// Passing groupName == "__ALL__" targets the default main outbound group.
func SelectNode(groupName, nodeName string) error {
	mu.Lock()
	eng := engine
	st := store
	mode := runningMode
	mu.Unlock()

	targetGroup := strings.TrimSpace(groupName)
	if targetGroup == "" || targetGroup == "__ALL__" {
		if eng != nil && mode != "" {
			targetGroup = eng.DefaultProxyGroup()
		} else if eng != nil {
			targetGroup = eng.OfflinePreview().DefaultGroup
		}
		if targetGroup == "" {
			targetGroup = "PROXY"
		}
	}

	// If engine is running, switch live in Mihomo immediately
	if mode != "" {
		proxies := tunnel.Proxies()
		p, ok := proxies[targetGroup]
		if !ok {
			return fmt.Errorf("未找到分组 %q", targetGroup)
		}
		sel, ok := p.Adapter().(outboundgroup.SelectAble)
		if !ok {
			return fmt.Errorf("分组 %q 为自动测速组，不支持手动选点", targetGroup)
		}
		if err := sel.Set(nodeName); err != nil {
			return err
		}
		if cache := cachefile.Cache(); cache != nil {
			cache.SetSelected(targetGroup, nodeName)
		}
	}

	// Always persist selection to ActiveProfile.Selected so it survives restarts & offline pre-selection
	if st != nil {
		_, _ = st.Update(func(cfg *config.Settings) error {
			for i := range cfg.Profiles {
				if cfg.Profiles[i].ID == cfg.ActiveProfileID {
					if cfg.Profiles[i].Selected == nil {
						cfg.Profiles[i].Selected = make(map[string]string)
					}
					cfg.Profiles[i].Selected[targetGroup] = nodeName
					break
				}
			}
			return nil
		})
	}
	return nil
}

// TestGroupDelay measures latency for all nodes in a group concurrently and returns JSON map[node]ms.
func TestGroupDelay(groupName string, timeoutMs int32) (string, error) {
	proxies := tunnel.Proxies()
	p, ok := proxies[groupName]
	if !ok {
		return "", fmt.Errorf("未找到分组 %q", groupName)
	}
	_, members, ok := extractGroupMembers(p, proxies)
	if !ok {
		return "", fmt.Errorf("%q 不是节点组", groupName)
	}
	if timeoutMs <= 0 {
		timeoutMs = 4500
	}

	results := make(map[string]uint16)
	var rmu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)

	for _, np := range members {
		wg.Add(1)
		sem <- struct{}{}
		go func(pr C.Proxy) {
			defer wg.Done()
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs)*time.Millisecond)
			defer cancel()
			d, err := pr.URLTest(ctx, defaultTestURL, nil)
			if err == nil && d > 0 && d < 65535 {
				rmu.Lock()
				results[pr.Name()] = d
				rmu.Unlock()
				delayMu.Lock()
				delete(testedFailed, pr.Name())
				delayMu.Unlock()
			} else {
				delayMu.Lock()
				testedFailed[pr.Name()] = true
				delayMu.Unlock()
			}
		}(np)
	}
	wg.Wait()
	raw, _ := json.Marshal(results)
	return string(raw), nil
}

func reloadIfStandaloneLocked() error {
	if (runningMode == "standalone" || runningMode == "local_mitm") && engine != nil {
		return engine.Reload()
	}
	return nil
}

// SetMode changes Mihomo routing mode ("rule", "global", "direct").
func SetMode(mode string) error {
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		return errors.New("ferrycore not initialized")
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "rule" && mode != "global" && mode != "direct" {
		return fmt.Errorf("invalid mode %q", mode)
	}
	if _, err := store.Update(func(cfg *config.Settings) error {
		cfg.Mode = mode
		return nil
	}); err != nil {
		return err
	}
	switch mode {
	case "rule":
		tunnel.SetMode(tunnel.Rule)
	case "global":
		tunnel.SetMode(tunnel.Global)
	case "direct":
		tunnel.SetMode(tunnel.Direct)
	}
	return nil
}

// SetRoutingPreset switches routing preset ("cn_bypass", "gfw_direct", "profile") and reloads if standalone VPN is active.
func SetRoutingPreset(preset string) error {
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		return errors.New("ferrycore not initialized")
	}
	if _, err := store.Update(func(cfg *config.Settings) error {
		cfg.RoutingPreset = preset
		return nil
	}); err != nil {
		return err
	}
	return reloadIfStandaloneLocked()
}

// SetAdBlock toggles built-in ad-blocking and reloads if standalone VPN is active.
func SetAdBlock(enabled bool) error {
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		return errors.New("ferrycore not initialized")
	}
	if _, err := store.Update(func(cfg *config.Settings) error {
		cfg.AdBlockEnabled = enabled
		return nil
	}); err != nil {
		return err
	}
	return reloadIfStandaloneLocked()
}

// SetAutoRegionGroups toggles automatic country/region proxy grouping across enabled subscriptions.
func SetAutoRegionGroups(enabled bool) error {
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		return errors.New("ferrycore not initialized")
	}
	if _, err := store.Update(func(cfg *config.Settings) error {
		cfg.AutoRegionGroups = enabled
		return nil
	}); err != nil {
		return err
	}
	return reloadIfStandaloneLocked()
}

// AddRemoteSubscription fetches a remote Clash/Mihomo subscription URL and saves it locally.
func AddRemoteSubscription(name, rawURL string) (string, error) {
	mu.Lock()
	pm := profiles
	mu.Unlock()
	if pm == nil {
		return "", errors.New("ferrycore not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	meta, err := pm.AddRemote(ctx, strings.TrimSpace(name), strings.TrimSpace(rawURL), true)
	if err != nil {
		return "", err
	}
	mu.Lock()
	_ = reloadIfStandaloneLocked()
	mu.Unlock()
	raw, _ := json.Marshal(meta)
	return string(raw), nil
}

// ImportProfileYAML imports a raw Clash/Mihomo YAML profile into local store.
func ImportProfileYAML(name, yamlContent string) (string, error) {
	mu.Lock()
	pm := profiles
	mu.Unlock()
	if pm == nil {
		return "", errors.New("ferrycore not initialized")
	}
	meta, err := pm.AddLocal(strings.TrimSpace(name), []byte(yamlContent), true)
	if err != nil {
		return "", err
	}
	mu.Lock()
	_ = reloadIfStandaloneLocked()
	mu.Unlock()
	raw, _ := json.Marshal(meta)
	return string(raw), nil
}

// ToggleProfileEnabled enables or disables a subscription in multi-subscription merging.
func ToggleProfileEnabled(id string, enabled bool) error {
	mu.Lock()
	pm := profiles
	mu.Unlock()
	if pm == nil {
		return errors.New("ferrycore not initialized")
	}
	if _, _, err := pm.ToggleEnabled(strings.TrimSpace(id), enabled); err != nil {
		return err
	}
	mu.Lock()
	err := reloadIfStandaloneLocked()
	mu.Unlock()
	return err
}

// UpdateRemoteProfile refreshes a remote subscription from its upstream URL.
func UpdateRemoteProfile(id string) (string, error) {
	mu.Lock()
	pm := profiles
	mu.Unlock()
	if pm == nil {
		return "", errors.New("ferrycore not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	meta, err := pm.UpdateRemote(ctx, strings.TrimSpace(id))
	if err != nil {
		return "", err
	}
	mu.Lock()
	_ = reloadIfStandaloneLocked()
	mu.Unlock()
	raw, _ := json.Marshal(meta)
	return string(raw), nil
}

// DeleteProfile deletes a subscription profile from local store.
func DeleteProfile(id string) error {
	mu.Lock()
	pm := profiles
	mu.Unlock()
	if pm == nil {
		return errors.New("ferrycore not initialized")
	}
	if err := pm.Delete(strings.TrimSpace(id)); err != nil {
		return err
	}
	mu.Lock()
	err := reloadIfStandaloneLocked()
	mu.Unlock()
	return err
}

// UpsertCustomGroup adds or updates a custom regex/node proxy group.
func UpsertCustomGroup(groupJSON string) error {
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		return errors.New("ferrycore not initialized")
	}
	var g config.CustomGroup
	if err := json.Unmarshal([]byte(groupJSON), &g); err != nil {
		return fmt.Errorf("解析自定义组失败: %w", err)
	}
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" {
		return errors.New("组名称不能为空")
	}
	if g.Type != "select" && g.Type != "url-test" {
		g.Type = "select"
	}
	if strings.TrimSpace(g.ID) == "" {
		g.ID = fmt.Sprintf("cg-m-%d", time.Now().UnixMilli())
	}
	if _, err := store.Update(func(cfg *config.Settings) error {
		for i := range cfg.CustomGroups {
			if cfg.CustomGroups[i].ID == g.ID || strings.EqualFold(cfg.CustomGroups[i].Name, g.Name) {
				g.ID = cfg.CustomGroups[i].ID
				cfg.CustomGroups[i] = g
				return nil
			}
		}
		cfg.CustomGroups = append(cfg.CustomGroups, g)
		return nil
	}); err != nil {
		return err
	}
	return reloadIfStandaloneLocked()
}

// DeleteCustomGroup removes a custom group by ID.
func DeleteCustomGroup(id string) error {
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		return errors.New("ferrycore not initialized")
	}
	id = strings.TrimSpace(id)
	if _, err := store.Update(func(cfg *config.Settings) error {
		next := make([]config.CustomGroup, 0, len(cfg.CustomGroups))
		for _, g := range cfg.CustomGroups {
			if g.ID != id {
				next = append(next, g)
			}
		}
		cfg.CustomGroups = next
		return nil
	}); err != nil {
		return err
	}
	return reloadIfStandaloneLocked()
}

// UpsertRouteRule adds or updates a custom domain/IP routing rule.
func UpsertRouteRule(ruleJSON string) error {
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		return errors.New("ferrycore not initialized")
	}
	var r config.RouteRule
	if err := json.Unmarshal([]byte(ruleJSON), &r); err != nil {
		return fmt.Errorf("解析规则失败: %w", err)
	}
	r.Type = strings.ToUpper(strings.TrimSpace(r.Type))
	r.Value = strings.TrimSpace(r.Value)
	r.Target = strings.TrimSpace(r.Target)
	if r.Value == "" {
		return errors.New("匹配值（域名或 IP）不能为空")
	}
	if r.Type == "" {
		r.Type = "DOMAIN-SUFFIX"
	}
	if r.Target == "" {
		r.Target = "PROXY"
	}
	if strings.TrimSpace(r.ID) == "" {
		r.ID = fmt.Sprintf("rt-m-%d", time.Now().UnixMilli())
	}
	if _, err := store.Update(func(cfg *config.Settings) error {
		for i := range cfg.CustomRoutes {
			if cfg.CustomRoutes[i].ID == r.ID {
				cfg.CustomRoutes[i] = r
				return nil
			}
		}
		cfg.CustomRoutes = append([]config.RouteRule{r}, cfg.CustomRoutes...)
		return nil
	}); err != nil {
		return err
	}
	return reloadIfStandaloneLocked()
}

// ToggleRouteRule enables or disables an existing custom route rule by ID.
func ToggleRouteRule(id string, enabled bool) error {
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		return errors.New("ferrycore not initialized")
	}
	id = strings.TrimSpace(id)
	if _, err := store.Update(func(cfg *config.Settings) error {
		for i := range cfg.CustomRoutes {
			if cfg.CustomRoutes[i].ID == id {
				cfg.CustomRoutes[i].Enabled = enabled
				break
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return reloadIfStandaloneLocked()
}

// DeleteRouteRule removes a custom route rule by ID.
func DeleteRouteRule(id string) error {
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		return errors.New("ferrycore not initialized")
	}
	id = strings.TrimSpace(id)
	if _, err := store.Update(func(cfg *config.Settings) error {
		next := make([]config.RouteRule, 0, len(cfg.CustomRoutes))
		for _, r := range cfg.CustomRoutes {
			if r.ID != id {
				next = append(next, r)
			}
		}
		cfg.CustomRoutes = next
		return nil
	}); err != nil {
		return err
	}
	return reloadIfStandaloneLocked()
}

// ServicePresetsJSON returns built-in popular service presets and current route targets.
func ServicePresetsJSON() string {
	mu.Lock()
	st := store
	mu.Unlock()
	routes := map[string]string{}
	if st != nil {
		if m := st.Get().ServiceRoutes; m != nil {
			routes = m
		}
	}
	raw, _ := json.Marshal(map[string]any{
		"presets":        core.BuiltinServicePresets(),
		"service_routes": routes,
	})
	return string(raw)
}

// SetServiceRoute binds a built-in service preset (e.g. "openai", "github") to a target group, or "" to reset.
func SetServiceRoute(serviceID, target string) error {
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		return errors.New("ferrycore not initialized")
	}
	serviceID = strings.TrimSpace(serviceID)
	target = strings.TrimSpace(target)
	if serviceID == "" {
		return errors.New("serviceID is required")
	}
	if _, err := store.Update(func(cfg *config.Settings) error {
		if cfg.ServiceRoutes == nil {
			cfg.ServiceRoutes = make(map[string]string)
		}
		if target == "" || target == "DEFAULT" {
			delete(cfg.ServiceRoutes, serviceID)
		} else {
			cfg.ServiceRoutes[serviceID] = target
		}
		return nil
	}); err != nil {
		return err
	}
	return reloadIfStandaloneLocked()
}

type desktopSyncBundle struct {
	HostName         string               `json:"host_name"`
	Mode             string               `json:"mode"`
	RoutingPreset    string               `json:"routing_preset"`
	AdBlockEnabled   bool                 `json:"adblock_enabled"`
	AutoRegionGroups bool                 `json:"auto_region_groups"`
	CustomRoutes     []config.RouteRule   `json:"custom_routes"`
	CustomGroups     []config.CustomGroup `json:"custom_groups"`
	ServiceRoutes    map[string]string    `json:"service_routes"`
	HostsEnabled     bool                 `json:"hosts_enabled"`
	Hosts            map[string]string    `json:"hosts"`
	Profiles         []struct {
		ID       string            `json:"id"`
		Name     string            `json:"name"`
		URL      string            `json:"url"`
		Enabled  bool              `json:"enabled"`
		YAML     string            `json:"yaml"`
		Selected map[string]string `json:"selected"`
	} `json:"profiles"`
}

// PreviewDesktopSyncBundle inspects an incoming sync bundle against local phone state so UI can warn before overwriting.
func PreviewDesktopSyncBundle(bundleJSON string) (string, error) {
	mu.Lock()
	st := store
	mu.Unlock()
	if st == nil {
		return "", errors.New("ferrycore not initialized")
	}
	var b desktopSyncBundle
	if err := json.Unmarshal([]byte(bundleJSON), &b); err != nil {
		return "", fmt.Errorf("解析同步包失败: %w", err)
	}
	cfg := st.Get()

	remoteProfIDs := make(map[string]bool)
	remoteProfURLs := make(map[string]bool)
	for _, p := range b.Profiles {
		if strings.TrimSpace(p.ID) != "" {
			remoteProfIDs[p.ID] = true
		}
		if u := strings.TrimSpace(p.URL); u != "" {
			remoteProfURLs[u] = true
		}
	}
	localOnlyProfs := 0
	for _, lp := range cfg.Profiles {
		if !remoteProfIDs[lp.ID] && (lp.URL == "" || !remoteProfURLs[strings.TrimSpace(lp.URL)]) {
			localOnlyProfs++
		}
	}

	remoteRuleKeys := make(map[string]bool)
	for _, r := range b.CustomRoutes {
		remoteRuleKeys[r.ID] = true
		remoteRuleKeys[strings.ToUpper(r.Type)+"|"+strings.ToLower(strings.TrimSpace(r.Value))] = true
	}
	localOnlyRules := 0
	for _, lr := range cfg.CustomRoutes {
		k := strings.ToUpper(lr.Type) + "|" + strings.ToLower(strings.TrimSpace(lr.Value))
		if !remoteRuleKeys[lr.ID] && !remoteRuleKeys[k] {
			localOnlyRules++
		}
	}

	remoteGroupNames := make(map[string]bool)
	for _, g := range b.CustomGroups {
		remoteGroupNames[g.ID] = true
		remoteGroupNames[strings.ToLower(strings.TrimSpace(g.Name))] = true
	}
	localOnlyGroups := 0
	for _, lg := range cfg.CustomGroups {
		if !remoteGroupNames[lg.ID] && !remoteGroupNames[strings.ToLower(strings.TrimSpace(lg.Name))] {
			localOnlyGroups++
		}
	}

	out, _ := json.Marshal(map[string]any{
		"host_name":         b.HostName,
		"remote_profiles":   len(b.Profiles),
		"remote_rules":      len(b.CustomRoutes),
		"remote_groups":     len(b.CustomGroups),
		"remote_services":   len(b.ServiceRoutes),
		"local_profiles":    len(cfg.Profiles),
		"local_rules":       len(cfg.CustomRoutes),
		"local_groups":      len(cfg.CustomGroups),
		"local_only_profs":  localOnlyProfs,
		"local_only_rules":  localOnlyRules,
		"local_only_groups": localOnlyGroups,
	})
	return string(out), nil
}

// ApplyDesktopSyncBundle applies desktop's /m/api/sync-bundle using strategy "merge" (default, preserves phone-only items) or "overwrite".
func ApplyDesktopSyncBundle(bundleJSON, strategy string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	if store == nil {
		return "", errors.New("ferrycore not initialized")
	}
	strategy = strings.ToLower(strings.TrimSpace(strategy))
	if strategy != "overwrite" {
		strategy = "merge"
	}

	var bundle desktopSyncBundle
	if err := json.Unmarshal([]byte(bundleJSON), &bundle); err != nil {
		return "", fmt.Errorf("解析同步配置包失败: %w", err)
	}

	now := time.Now().Unix()
	var incomingMetas []config.ProfileMeta
	incomingEnabled := make(map[string]bool)

	for _, p := range bundle.Profiles {
		if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.YAML) == "" {
			continue
		}
		fileName := p.ID + ".yaml"
		if err := os.WriteFile(store.ProfilePath(fileName), []byte(p.YAML), 0o600); err != nil {
			return "", fmt.Errorf("写入订阅 %s 失败: %w", p.Name, err)
		}
		ptype := "local"
		if strings.TrimSpace(p.URL) != "" {
			ptype = "remote"
		}
		incomingMetas = append(incomingMetas, config.ProfileMeta{
			ID:        p.ID,
			Name:      p.Name,
			Type:      ptype,
			URL:       p.URL,
			File:      fileName,
			UpdatedAt: now,
			Selected:  p.Selected,
		})
		if p.Enabled {
			incomingEnabled[p.ID] = true
		}
	}

	_, err := store.Update(func(cfg *config.Settings) error {
		if bundle.Mode != "" {
			cfg.Mode = bundle.Mode
		}
		if bundle.RoutingPreset != "" {
			cfg.RoutingPreset = bundle.RoutingPreset
		}
		cfg.AdBlockEnabled = bundle.AdBlockEnabled
		cfg.AutoRegionGroups = bundle.AutoRegionGroups
		cfg.HostsEnabled = bundle.HostsEnabled

		if strategy == "overwrite" {
			cfg.CustomRoutes = bundle.CustomRoutes
			cfg.CustomGroups = bundle.CustomGroups
			cfg.ServiceRoutes = bundle.ServiceRoutes
			cfg.Hosts = bundle.Hosts
			if len(incomingMetas) > 0 {
				cfg.Profiles = incomingMetas
				var eIDs []string
				for _, m := range incomingMetas {
					if incomingEnabled[m.ID] {
						eIDs = append(eIDs, m.ID)
					}
				}
				if len(eIDs) == 0 {
					eIDs = []string{incomingMetas[0].ID}
				}
				cfg.ActiveProfileID = eIDs[0]
				cfg.EnabledProfileIDs = eIDs
			}
			return nil
		}

		// SMART MERGE: preserve phone-only profiles, rules, custom groups, service routes & hosts
		if len(incomingMetas) > 0 {
			existingEnabled := make(map[string]bool)
			for _, id := range cfg.EnabledProfileIDs {
				existingEnabled[id] = true
			}
			if cfg.ActiveProfileID != "" {
				existingEnabled[cfg.ActiveProfileID] = true
			}

			mergedProfiles := append([]config.ProfileMeta(nil), cfg.Profiles...)
			for _, inc := range incomingMetas {
				matched := -1
				for i, lp := range mergedProfiles {
					if lp.ID == inc.ID || (inc.URL != "" && strings.TrimSpace(lp.URL) == strings.TrimSpace(inc.URL)) {
						matched = i
						break
					}
				}
				if matched >= 0 {
					oldID := mergedProfiles[matched].ID
					if len(inc.Selected) == 0 && len(mergedProfiles[matched].Selected) > 0 {
						inc.Selected = mergedProfiles[matched].Selected
					}
					mergedProfiles[matched] = inc
					if incomingEnabled[inc.ID] || existingEnabled[oldID] {
						existingEnabled[inc.ID] = true
					}
				} else {
					mergedProfiles = append(mergedProfiles, inc)
					if incomingEnabled[inc.ID] {
						existingEnabled[inc.ID] = true
					}
				}
			}
			cfg.Profiles = mergedProfiles
			var nextEnabled []string
			for _, p := range mergedProfiles {
				if existingEnabled[p.ID] {
					nextEnabled = append(nextEnabled, p.ID)
				}
			}
			if len(nextEnabled) == 0 && len(mergedProfiles) > 0 {
				nextEnabled = []string{mergedProfiles[0].ID}
			}
			cfg.EnabledProfileIDs = nextEnabled
			if len(nextEnabled) > 0 {
				cfg.ActiveProfileID = nextEnabled[0]
			}
		}

		mergedRoutes := append([]config.RouteRule(nil), cfg.CustomRoutes...)
		for _, ir := range bundle.CustomRoutes {
			iKey := strings.ToUpper(ir.Type) + "|" + strings.ToLower(strings.TrimSpace(ir.Value))
			matched := -1
			for i, lr := range mergedRoutes {
				lKey := strings.ToUpper(lr.Type) + "|" + strings.ToLower(strings.TrimSpace(lr.Value))
				if lr.ID == ir.ID || lKey == iKey {
					matched = i
					break
				}
			}
			if matched >= 0 {
				mergedRoutes[matched] = ir
			} else {
				mergedRoutes = append(mergedRoutes, ir)
			}
		}
		cfg.CustomRoutes = mergedRoutes

		mergedGroups := append([]config.CustomGroup(nil), cfg.CustomGroups...)
		for _, ig := range bundle.CustomGroups {
			matched := -1
			for i, lg := range mergedGroups {
				if lg.ID == ig.ID || strings.EqualFold(strings.TrimSpace(lg.Name), strings.TrimSpace(ig.Name)) {
					matched = i
					break
				}
			}
			if matched >= 0 {
				mergedGroups[matched] = ig
			} else {
				mergedGroups = append(mergedGroups, ig)
			}
		}
		cfg.CustomGroups = mergedGroups

		if cfg.ServiceRoutes == nil {
			cfg.ServiceRoutes = make(map[string]string)
		}
		for k, v := range bundle.ServiceRoutes {
			cfg.ServiceRoutes[k] = v
		}
		if cfg.Hosts == nil && len(bundle.Hosts) > 0 {
			cfg.Hosts = make(map[string]string)
		}
		for k, v := range bundle.Hosts {
			cfg.Hosts[k] = v
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	if err := reloadIfStandaloneLocked(); err != nil {
		return "", fmt.Errorf("同步已保存但热重载失败: %w", err)
	}
	modeLabel := "智能合并"
	if strategy == "overwrite" {
		modeLabel = "完全覆盖"
	}
	return fmt.Sprintf("已%s：%d 份订阅 · %d 条规则 · %d 个自定义组（来自 %s）",
		modeLabel, len(incomingMetas), len(bundle.CustomRoutes), len(bundle.CustomGroups), bundle.HostName), nil
}


// --- Primary Subscription & Metadata Editing ---

// SetActiveProfile sets the primary subscription (index 0 in multi-sub merging) and reloads if active.
func SetActiveProfile(id string) error {
	mu.Lock()
	pm := profiles
	mu.Unlock()
	if pm == nil {
		return errors.New("ferrycore not initialized")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("profile id is required")
	}
	// Ensure it is enabled and set as ActiveProfileID
	if _, _, err := pm.ToggleEnabled(id, true); err != nil {
		return err
	}
	mu.Lock()
	st := store
	mu.Unlock()
	if st != nil {
		if _, err := st.Update(func(cfg *config.Settings) error {
			cfg.ActiveProfileID = id
			return nil
		}); err != nil {
			return err
		}
	}
	mu.Lock()
	err := reloadIfStandaloneLocked()
	mu.Unlock()
	return err
}

// UpdateProfileMeta edits a subscription's name, node prefix, and (for remote profiles) URL.
func UpdateProfileMeta(id, name, prefix, rawURL string) (string, error) {
	mu.Lock()
	pm := profiles
	mu.Unlock()
	if pm == nil {
		return "", errors.New("ferrycore not initialized")
	}
	meta, err := pm.UpdateMeta(strings.TrimSpace(id), name, prefix, rawURL)
	if err != nil {
		return "", err
	}
	mu.Lock()
	_ = reloadIfStandaloneLocked()
	mu.Unlock()
	raw, _ := json.Marshal(meta)
	return string(raw), nil
}

// --- Local On-Device MITM Self-Capture ---

// StartLocalMitmVPN starts an in-process MITM capture proxy on 127.0.0.1:18888 chained cleanly with Mihomo TUN
// (TUN TCP -> LOCAL_MITM -> 127.0.0.1:17890 Mihomo proxy routing; zero loop).
func StartLocalMitmVPN(tunFD int32, decryptMode string) error {
	mu.Lock()
	defer mu.Unlock()

	if engine == nil || store == nil {
		return errors.New("ferrycore not initialized")
	}
	if tunFD <= 0 {
		return errors.New("invalid tunFD")
	}
	if mitmMgr == nil {
		mm, err := mitm.NewManager(store)
		if err != nil {
			return fmt.Errorf("初始化本机抓包引擎失败: %w", err)
		}
		mitmMgr = mm
	}

	mode := strings.ToLower(strings.TrimSpace(decryptMode))
	if mode != "allowlist" && mode != "smart" && mode != "all" {
		mode = "smart"
	}

	_, err := store.Update(func(cfg *config.Settings) error {
		cfg.MitmEnabled = true
		cfg.MitmAllowLAN = false
		if cfg.MitmPort <= 0 {
			cfg.MitmPort = config.DefaultMitmPort
		}
		cfg.MitmDecryptMode = mode
		cfg.MitmDecryptAll = (mode == "all")
		cfg.MitmBlockQUIC = true
		return nil
	})
	if err != nil {
		return err
	}

	if err := mitmMgr.Sync(); err != nil {
		lastError = err.Error()
		return fmt.Errorf("启动本机抓包代理失败: %w", err)
	}

	st := store.Get()
	listener.ReCreateTun(LC.Tun{Enable: false}, tunnel.Tunnel)
	engine.SetTunLocalMitmPort(st.MitmPort)
	engine.SetTunFD(int(tunFD))
	if err := engine.Start(); err != nil {
		lastError = err.Error()
		mitmMgr.Stop()
		engine.SetTunLocalMitmPort(0)
		engine.SetTunFD(0)
		return err
	}
	if !listener.LastTunConf.Enable {
		lastError = "本机自抓包 TUN 监听器未能启动"
		mitmMgr.Stop()
		engine.SetTunLocalMitmPort(0)
		engine.SetTunFD(0)
		return errors.New(lastError)
	}

	activeTunFD = int(tunFD)
	runningMode = "local_mitm"
	lastError = ""
	return nil
}

// LocalMitmStatusJSON returns current on-device MITM engine status (running, flow count, CA fingerprint, decrypt mode).
func LocalMitmStatusJSON() string {
	mu.Lock()
	mm := mitmMgr
	mu.Unlock()
	if mm == nil {
		return `{"running":false,"flow_count":0}`
	}
	raw, _ := json.Marshal(mm.Status())
	return string(raw)
}

// LocalMitmFlowsJSON returns captured flow summaries filtered by keyword.
func LocalMitmFlowsJSON(filter string) string {
	mu.Lock()
	mm := mitmMgr
	mu.Unlock()
	if mm == nil {
		return `{"flows":[]}`
	}
	list := mm.Flows().List(filter)
	raw, _ := json.Marshal(map[string]any{"flows": list})
	return string(raw)
}

// LocalMitmFlowDetailJSON returns full headers and request/response bodies for a single flow ID.
func LocalMitmFlowDetailJSON(id string) (string, error) {
	mu.Lock()
	mm := mitmMgr
	mu.Unlock()
	if mm == nil {
		return "", errors.New("本机抓包引擎未初始化")
	}
	rec, ok := mm.Flows().Get(strings.TrimSpace(id))
	if !ok {
		return "", errors.New("未找到该条抓包记录")
	}
	raw, _ := json.Marshal(rec)
	return string(raw), nil
}

// LocalMitmClearFlows clears the in-memory capture ring buffer.
func LocalMitmClearFlows() {
	mu.Lock()
	mm := mitmMgr
	mu.Unlock()
	if mm != nil {
		mm.Flows().Clear()
	}
}

// LocalMitmSetDecryptMode switches on-device HTTPS decryption mode ("smart", "all", "allowlist").
func LocalMitmSetDecryptMode(mode string) error {
	mu.Lock()
	st := store
	mu.Unlock()
	if st == nil {
		return errors.New("ferrycore not initialized")
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "smart" && mode != "all" && mode != "allowlist" {
		return fmt.Errorf("invalid decrypt mode %q", mode)
	}
	_, err := st.Update(func(cfg *config.Settings) error {
		cfg.MitmDecryptMode = mode
		cfg.MitmDecryptAll = (mode == "all")
		return nil
	})
	return err
}

// LocalMitmCACertPEM returns the PEM-encoded Root CA certificate for installation on Android.
func LocalMitmCACertPEM() string {
	mu.Lock()
	mm := mitmMgr
	mu.Unlock()
	if mm == nil || mm.CA() == nil {
		return ""
	}
	return string(mm.CA().CertPEM())
}

// LocalMitmImportCA replaces the on-device Root CA with an imported cert/key pair (e.g. shared from Desktop Ferry).
func LocalMitmImportCA(certPEM, keyPEM string) error {
	mu.Lock()
	mm := mitmMgr
	mu.Unlock()
	if mm == nil || mm.CA() == nil {
		return errors.New("本机抓包引擎未初始化")
	}
	return mm.CA().ImportPEM([]byte(certPEM), []byte(keyPEM))
}

// --- Dual-Mode E2EE Cloud Sync (Unified + Isolated, WebDAV + S3/R2) ---

func CloudSyncStatusJSON() string {
	mu.Lock()
	sm := syncMgr
	mu.Unlock()
	if sm == nil {
		return `{}`
	}
	raw, _ := json.Marshal(sm.Status())
	return string(raw)
}

func CloudSyncUpdateConfig(cfgJSON string) (string, error) {
	mu.Lock()
	sm := syncMgr
	mu.Unlock()
	if sm == nil {
		return "", errors.New("ferrycore not initialized")
	}
	var cfg config.SyncConfig
	if err := json.Unmarshal([]byte(cfgJSON), &cfg); err != nil {
		return "", fmt.Errorf("解析云同步配置失败: %w", err)
	}
	saved, err := sm.UpdateConfig(cfg)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(saved)
	return string(raw), nil
}

func CloudSyncTest() error {
	mu.Lock()
	sm := syncMgr
	mu.Unlock()
	if sm == nil {
		return errors.New("ferrycore not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return sm.TestConnection(ctx)
}

func CloudSyncNow() (string, error) {
	mu.Lock()
	sm := syncMgr
	mu.Unlock()
	if sm == nil {
		return "", errors.New("ferrycore not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	return sm.SyncNow(ctx)
}

func CloudSyncSourcesJSON() (string, error) {
	mu.Lock()
	sm := syncMgr
	mu.Unlock()
	if sm == nil {
		return "", errors.New("ferrycore not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	srcs, err := sm.ListSources(ctx)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(map[string]any{"sources": srcs})
	return string(raw), nil
}

func CloudSyncPreviewPull(sourceID string) (string, error) {
	mu.Lock()
	sm := syncMgr
	mu.Unlock()
	if sm == nil {
		return "", errors.New("ferrycore not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	prev, err := sm.PreviewPull(ctx, sourceID)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(prev)
	return string(raw), nil
}

func CloudSyncPullApply(sourceID, strategy string) (string, error) {
	mu.Lock()
	sm := syncMgr
	mu.Unlock()
	if sm == nil {
		return "", errors.New("ferrycore not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	return sm.PullApply(ctx, sourceID, strategy)
}

func CloudSyncRestoreBackup(name string) error {
	mu.Lock()
	sm := syncMgr
	mu.Unlock()
	if sm == nil {
		return errors.New("ferrycore not initialized")
	}
	return sm.RestoreBackup(name)
}
