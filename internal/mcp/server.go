package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"ferry/internal/config"
	"ferry/internal/core"
	"ferry/internal/mitm"
)

const protocolVersion = "2024-11-05"

// Server exposes Ferry proxy, routing, and MITM controls via Model Context Protocol (MCP).
type Server struct {
	store   *config.Store
	engine  *core.Engine
	mitm    *mitm.Manager
	version string
}

func NewServer(store *config.Store, engine *core.Engine, mitmMgr *mitm.Manager, version string) *Server {
	return &Server{
		store:   store,
		engine:  engine,
		mitm:    mitmMgr,
		version: version,
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ServeHTTP handles Streamable HTTP / JSON-RPC MCP requests at /mcp.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":             "ferry",
			"version":          s.version,
			"protocol_version": protocolVersion,
			"tools_count":      len(s.toolSpecs()),
			"endpoint":         "/mcp",
			"tools":            s.toolSpecs(),
		})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req rpcRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
		})
		return
	}

	resp, respond := s.HandleRequest(r.Context(), req)
	if !respond {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

// RunStdioBridge bridges stdin/stdout MCP JSON-RPC frames to a running local Ferry daemon's /mcp endpoint.
func RunStdioBridge(ctx context.Context, endpoint string, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	client := &http.Client{Timeout: 45 * time.Second}
	enc := json.NewEncoder(out)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var probe rpcRequest
		if err := json.Unmarshal([]byte(line), &probe); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: "invalid json: " + err.Error()},
			})
			continue
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(line))
		if err != nil {
			continue
		}
		httpReq.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(httpReq)
		if err != nil {
			if probe.ID != nil {
				_ = enc.Encode(rpcResponse{
					JSONRPC: "2.0",
					ID:      probe.ID,
					Error:   &rpcError{Code: -32000, Message: "无法连接本地 Ferry 守护进程 (" + endpoint + "): " + err.Error()},
				})
			}
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		trimmed := strings.TrimSpace(string(body))
		if trimmed != "" {
			_, _ = out.Write([]byte(trimmed + "\n"))
		}
	}
	return scanner.Err()
}

// HandleRequest processes a single JSON-RPC 2.0 MCP call.
func (s *Server) HandleRequest(ctx context.Context, req rpcRequest) (rpcResponse, bool) {
	if req.Method == "notifications/initialized" || req.Method == "notifications/cancelled" {
		return rpcResponse{}, false
	}

	resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		resp.Result = map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "ferry",
				"version": s.version,
			},
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": s.toolSpecs()}
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}
			return resp, true
		}
		res, err := s.callTool(ctx, params.Name, params.Arguments)
		if err != nil {
			resp.Result = map[string]any{
				"isError": true,
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
			}
			return resp, true
		}
		pretty, _ := json.MarshalIndent(res, "", "  ")
		resp.Result = map[string]any{
			"content": []map[string]any{{"type": "text", "text": string(pretty)}},
		}
	default:
		resp.Error = &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
	return resp, true
}

func (s *Server) toolSpecs() []toolSpec {
	return []toolSpec{
		{
			Name:        "ferry_status",
			Description: "获取 Ferry 当前运行状态、代理端口、分流策略、广告拦截开关、MITM 抓包与节点组概况",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "ferry_list_proxies",
			Description: "列出当前 Mihomo 内核中的所有代理策略组、当前选中节点、候选列表与最近延迟",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"group": map[string]any{"type": "string", "description": "可选：只查看指定策略组名称"},
				},
			},
		},
		{
			Name:        "ferry_select_proxy",
			Description: "将指定策略组切换到某个目标节点（立即生效）",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"group", "node"},
				"properties": map[string]any{
					"group": map[string]any{"type": "string", "description": "策略组名称"},
					"node":  map[string]any{"type": "string", "description": "目标节点名称"},
				},
			},
		},
		{
			Name:        "ferry_test_delay",
			Description: "对指定策略组内全部节点执行真实延迟测速，并可选自动切换到最快可用节点",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"group"},
				"properties": map[string]any{
					"group":          map[string]any{"type": "string", "description": "策略组名称"},
					"select_fastest": map[string]any{"type": "boolean", "description": "测速完成后是否自动切到延迟最低的可用节点"},
					"timeout_ms":     map[string]any{"type": "integer", "description": "超时毫秒数（默认 4000）"},
				},
			},
		},
		{
			Name:        "ferry_match_host",
			Description: "查询某个域名或 IP 在当前 Ferry 实时规则链中的最终走向（proxy/direct/reject）、命中规则及是否会被 MITM 解密",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"host"},
				"properties": map[string]any{
					"host": map[string]any{"type": "string", "description": "域名或 IP"},
				},
			},
		},
		{
			Name:        "ferry_set_route",
			Description: "新增或覆盖一条自定义域名/IP分流规则（最高优先级，立即热重载生效）",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"value", "target"},
				"properties": map[string]any{
					"type":   map[string]any{"type": "string", "enum": []string{"DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD", "IP-CIDR"}, "description": "规则类型，默认 DOMAIN-SUFFIX"},
					"value":  map[string]any{"type": "string", "description": "域名、关键字或 CIDR"},
					"target": map[string]any{"type": "string", "description": "目标策略：DIRECT、PROXY、REJECT 或任意策略组名"},
					"note":   map[string]any{"type": "string", "description": "可选备注"},
				},
			},
		},
		{
			Name:        "ferry_delete_route",
			Description: "按规则 ID 或域名值删除一条自定义分流规则并热重载",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":    map[string]any{"type": "string", "description": "规则 ID"},
					"value": map[string]any{"type": "string", "description": "或按域名/值匹配删除"},
				},
			},
		},
		{
			Name:        "ferry_set_routing_config",
			Description: "切换全局分流策略（gfw_direct / cn_bypass / profile）或开关内置广告拦截（adblock_enabled）",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"routing_preset":  map[string]any{"type": "string", "enum": []string{"gfw_direct", "cn_bypass", "profile"}},
					"adblock_enabled": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "ferry_mitm_config",
			Description: "开关 MITM 抓包服务、局域网接入或全局 HTTPS 解密",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"enabled":     map[string]any{"type": "boolean"},
					"allow_lan":   map[string]any{"type": "boolean"},
					"decrypt_all": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "ferry_mitm_allow_host",
			Description: "将域名加入或移出 MITM HTTPS 解密白名单",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"host"},
				"properties": map[string]any{
					"host":   map[string]any{"type": "string", "description": "域名或通配符"},
					"remove": map[string]any{"type": "boolean", "description": "true 表示移出白名单，默认 false 为加入"},
				},
			},
		},
		{
			Name:        "ferry_list_flows",
			Description: "列出最近捕获的 MITM HTTP/HTTPS 请求摘要（支持关键字过滤）",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"filter": map[string]any{"type": "string", "description": "过滤域名、URL、方法或状态码"},
					"limit":  map[string]any{"type": "integer", "description": "最多返回条数（默认 30，最大 100）"},
				},
			},
		},
		{
			Name:        "ferry_get_flow",
			Description: "查看某条抓包记录的完整请求头、请求体、响应头与响应体详情",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"id"},
				"properties": map[string]any{
					"id": map[string]any{"type": "string", "description": "抓包记录 ID"},
				},
			},
		},
		{
			Name:        "ferry_set_mitm_rule",
			Description: "添加或更新一条 MITM Map Local Mock 或 Rewrite 改包规则",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "action", "url_pattern"},
				"properties": map[string]any{
					"id":           map[string]any{"type": "string"},
					"name":         map[string]any{"type": "string"},
					"action":       map[string]any{"type": "string", "enum": []string{"map_local", "rewrite"}},
					"url_pattern":  map[string]any{"type": "string"},
					"method":       map[string]any{"type": "string"},
					"mock_status":  map[string]any{"type": "integer"},
					"mock_body":    map[string]any{"type": "string"},
					"delay_ms":     map[string]any{"type": "integer"},
					"replace_find": map[string]any{"type": "string"},
					"replace_with": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "ferry_delete_mitm_rule",
			Description: "按规则 ID 删除一条 MITM 改包/Mock 规则",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"id"},
				"properties": map[string]any{
					"id": map[string]any{"type": "string"},
				},
			},
		},
	}
}

func (s *Server) callTool(ctx context.Context, name string, args map[string]any) (any, error) {
	if args == nil {
		args = map[string]any{}
	}
	strArg := func(k string) string {
		v, _ := args[k].(string)
		return strings.TrimSpace(v)
	}
	boolArg := func(k string) (bool, bool) {
		v, ok := args[k].(bool)
		return v, ok
	}
	intArg := func(k string, def int) int {
		if f, ok := args[k].(float64); ok {
			return int(f)
		}
		return def
	}

	switch name {
	case "ferry_status":
		st := s.store.Get()
		return map[string]any{
			"version":             s.version,
			"engine":              s.engine.Status(),
			"mitm":                s.mitm.Status(),
			"mixed_port":          st.MixedPort,
			"force_proxy_port":    st.ForceProxyPort,
			"mode":                st.Mode,
			"routing_preset":      st.RoutingPreset,
			"adblock_enabled":     st.AdBlockEnabled,
			"default_proxy_group": s.engine.DefaultProxyGroup(),
			"proxy_groups":        s.engine.ProxyGroups(),
			"custom_routes_count": len(st.CustomRoutes),
		}, nil

	case "ferry_list_proxies":
		all, err := s.mihomoGET(ctx, "/proxies")
		if err != nil {
			return nil, err
		}
		rawProxies, _ := all["proxies"].(map[string]any)
		wantGroup := strArg("group")
		groups := []map[string]any{}
		for gName, item := range rawProxies {
			if wantGroup != "" && gName != wantGroup {
				continue
			}
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			t, _ := m["type"].(string)
			if t != "Selector" && t != "URLTest" && t != "Fallback" && t != "LoadBalance" {
				continue
			}
			allNodes, _ := m["all"].([]any)
			nodes := make([]map[string]any, 0, len(allNodes))
			for _, nAny := range allNodes {
				nName, _ := nAny.(string)
				delay := 0
				if nm, ok := rawProxies[nName].(map[string]any); ok {
					if hist, ok := nm["history"].([]any); ok && len(hist) > 0 {
						if last, ok := hist[len(hist)-1].(map[string]any); ok {
							if d, ok := last["delay"].(float64); ok {
								delay = int(d)
							}
						}
					}
				}
				nodes = append(nodes, map[string]any{"name": nName, "delay_ms": delay})
			}
			groups = append(groups, map[string]any{
				"name":  gName,
				"type":  t,
				"now":   m["now"],
				"nodes": nodes,
			})
		}
		sort.Slice(groups, func(i, j int) bool { return fmt.Sprint(groups[i]["name"]) < fmt.Sprint(groups[j]["name"]) })
		return map[string]any{"groups": groups}, nil

	case "ferry_select_proxy":
		group := strArg("group")
		node := strArg("node")
		if group == "" || node == "" {
			return nil, fmt.Errorf("group and node are required")
		}
		if err := s.mihomoPUT(ctx, "/proxies/"+url.PathEscape(group), map[string]any{"name": node}); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "group": group, "now": node}, nil

	case "ferry_test_delay":
		group := strArg("group")
		if group == "" {
			return nil, fmt.Errorf("group is required")
		}
		timeoutMs := intArg("timeout_ms", 4000)
		if timeoutMs < 500 || timeoutMs > 15000 {
			timeoutMs = 4000
		}
		testURL := "http:" + "//www.gstatic.com/generate_204"
		path := fmt.Sprintf("/group/%s/delay?url=%s&timeout=%d", url.PathEscape(group), url.QueryEscape(testURL), timeoutMs)
		delays, err := s.mihomoGET(ctx, path)
		if err != nil {
			return nil, err
		}
		fastestName := ""
		fastestMs := 0
		for k, v := range delays {
			if k == "DIRECT" || k == "REJECT" {
				continue
			}
			if f, ok := v.(float64); ok && int(f) > 0 {
				if fastestMs == 0 || int(f) < fastestMs {
					fastestMs = int(f)
					fastestName = k
				}
			}
		}
		switched := false
		if selFast, ok := boolArg("select_fastest"); ok && selFast && fastestName != "" {
			if err := s.mihomoPUT(ctx, "/proxies/"+url.PathEscape(group), map[string]any{"name": fastestName}); err == nil {
				switched = true
			}
		}
		return map[string]any{
			"group":        group,
			"delays_ms":    delays,
			"fastest_node": fastestName,
			"fastest_ms":   fastestMs,
			"switched":     switched,
		}, nil

	case "ferry_match_host":
		host := strings.ToLower(strArg("host"))
		if host == "" {
			return nil, fmt.Errorf("host is required")
		}
		live := s.engine.MatchHost(host)
		st := s.store.Get()
		return map[string]any{
			"host":             host,
			"mode":             live.Mode,
			"effective_action": live.Action,
			"effective_target": live.Target,
			"effective_node":   live.Node,
			"effective_rule":   live.Rule,
			"routing_preset":   st.RoutingPreset,
			"adblock_enabled":  st.AdBlockEnabled,
		}, nil

	case "ferry_set_route":
		rtype := strings.ToUpper(strArg("type"))
		if rtype == "" {
			rtype = "DOMAIN-SUFFIX"
		}
		val := strings.ToLower(strings.TrimPrefix(strArg("value"), "*."))
		target := strArg("target")
		note := strArg("note")
		if note == "" {
			note = "MCP 添加"
		}
		if val == "" || target == "" {
			return nil, fmt.Errorf("value and target are required")
		}
		rule := config.RouteRule{
			ID:      fmt.Sprintf("rt-mcp-%d", time.Now().UnixNano()%1000000),
			Enabled: true,
			Type:    rtype,
			Value:   val,
			Target:  target,
			Note:    note,
		}
		prev := s.store.Get().CustomRoutes
		_, err := s.store.Update(func(cfg *config.Settings) error {
			for i := range cfg.CustomRoutes {
				if strings.EqualFold(cfg.CustomRoutes[i].Type, rule.Type) && strings.EqualFold(cfg.CustomRoutes[i].Value, rule.Value) {
					rule.ID = cfg.CustomRoutes[i].ID
					cfg.CustomRoutes[i] = rule
					return nil
				}
			}
			cfg.CustomRoutes = append([]config.RouteRule{rule}, cfg.CustomRoutes...)
			return nil
		})
		if err != nil {
			return nil, err
		}
		if err := s.engine.Reload(); err != nil {
			_, _ = s.store.Update(func(cfg *config.Settings) error { cfg.CustomRoutes = prev; return nil })
			return nil, err
		}
		return map[string]any{"ok": true, "rule": rule}, nil

	case "ferry_delete_route":
		id := strArg("id")
		val := strings.ToLower(strArg("value"))
		if id == "" && val == "" {
			return nil, fmt.Errorf("id or value is required")
		}
		removed := 0
		_, err := s.store.Update(func(cfg *config.Settings) error {
			next := make([]config.RouteRule, 0, len(cfg.CustomRoutes))
			for _, r := range cfg.CustomRoutes {
				if (id != "" && r.ID == id) || (val != "" && strings.EqualFold(r.Value, val)) {
					removed++
					continue
				}
				next = append(next, r)
			}
			cfg.CustomRoutes = next
			return nil
		})
		if err != nil {
			return nil, err
		}
		if removed > 0 {
			_ = s.engine.Reload()
		}
		return map[string]any{"ok": true, "removed": removed}, nil

	case "ferry_set_routing_config":
		preset := strArg("routing_preset")
		adblock, hasAd := boolArg("adblock_enabled")
		prev := s.store.Get()
		updated, err := s.store.Update(func(cfg *config.Settings) error {
			if preset != "" {
				if preset != "gfw_direct" && preset != "cn_bypass" && preset != "profile" {
					return fmt.Errorf("invalid routing_preset: %s", preset)
				}
				cfg.RoutingPreset = preset
			}
			if hasAd {
				cfg.AdBlockEnabled = adblock
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if err := s.engine.Reload(); err != nil {
			_, _ = s.store.Update(func(cfg *config.Settings) error {
				cfg.RoutingPreset = prev.RoutingPreset
				cfg.AdBlockEnabled = prev.AdBlockEnabled
				return nil
			})
			return nil, err
		}
		return map[string]any{"ok": true, "routing_preset": updated.RoutingPreset, "adblock_enabled": updated.AdBlockEnabled}, nil

	case "ferry_mitm_config":
		en, hasEn := boolArg("enabled")
		lan, hasLan := boolArg("allow_lan")
		decAll, hasDec := boolArg("decrypt_all")
		_, err := s.store.Update(func(cfg *config.Settings) error {
			if hasEn {
				cfg.MitmEnabled = en
			}
			if hasLan {
				cfg.MitmAllowLAN = lan
			}
			if hasDec {
				cfg.MitmDecryptAll = decAll
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if err := s.mitm.Sync(); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "mitm": s.mitm.Status()}, nil

	case "ferry_mitm_allow_host":
		host := strings.ToLower(strArg("host"))
		if host == "" {
			return nil, fmt.Errorf("host is required")
		}
		remove, _ := boolArg("remove")
		_, err := s.store.Update(func(cfg *config.Settings) error {
			if remove {
				next := make([]string, 0, len(cfg.MitmAllowlist))
				for _, h := range cfg.MitmAllowlist {
					if !strings.EqualFold(strings.TrimSpace(h), host) {
						next = append(next, h)
					}
				}
				cfg.MitmAllowlist = next
				return nil
			}
			for _, h := range cfg.MitmAllowlist {
				if strings.EqualFold(strings.TrimSpace(h), host) {
					return nil
				}
			}
			cfg.MitmAllowlist = append(cfg.MitmAllowlist, host)
			return nil
		})
		if err != nil {
			return nil, err
		}
		if s.store.Get().MitmBlockQUIC {
			_ = s.engine.Reload()
		}
		return map[string]any{"ok": true, "allowlist": s.store.Get().MitmAllowlist}, nil

	case "ferry_list_flows":
		filter := strArg("filter")
		limit := intArg("limit", 30)
		if limit <= 0 || limit > 100 {
			limit = 30
		}
		items := s.mitm.Flows().List(filter)
		if len(items) > limit {
			items = items[:limit]
		}
		return map[string]any{"count": len(items), "flows": items}, nil

	case "ferry_get_flow":
		id := strArg("id")
		rec, ok := s.mitm.Flows().Get(id)
		if !ok {
			return nil, fmt.Errorf("flow %q not found", id)
		}
		return rec, nil

	case "ferry_set_mitm_rule":
		rule := config.MitmRule{
			ID:          strArg("id"),
			Name:        strArg("name"),
			Enabled:     true,
			Action:      strings.ToLower(strArg("action")),
			Method:      strings.ToUpper(strArg("method")),
			URLPattern:  strArg("url_pattern"),
			MockStatus:  intArg("mock_status", 200),
			MockBody:    strArg("mock_body"),
			DelayMs:     intArg("delay_ms", 0),
			ReplaceFind: strArg("replace_find"),
			ReplaceWith: strArg("replace_with"),
		}
		if rule.Name == "" || rule.URLPattern == "" || (rule.Action != "map_local" && rule.Action != "rewrite") {
			return nil, fmt.Errorf("name, url_pattern and valid action (map_local|rewrite) are required")
		}
		if rule.ID == "" {
			rule.ID = fmt.Sprintf("mr-mcp-%d", time.Now().UnixNano()%1000000)
		}
		_, err := s.store.Update(func(cfg *config.Settings) error {
			for i := range cfg.MitmRules {
				if cfg.MitmRules[i].ID == rule.ID {
					cfg.MitmRules[i] = rule
					return nil
				}
			}
			cfg.MitmRules = append(cfg.MitmRules, rule)
			return nil
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "rule": rule}, nil

	case "ferry_delete_mitm_rule":
		id := strArg("id")
		if id == "" {
			return nil, fmt.Errorf("id is required")
		}
		_, err := s.store.Update(func(cfg *config.Settings) error {
			next := make([]config.MitmRule, 0, len(cfg.MitmRules))
			for _, r := range cfg.MitmRules {
				if r.ID != id {
					next = append(next, r)
				}
			}
			cfg.MitmRules = next
			return nil
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil

	default:
		return nil, fmt.Errorf("unknown tool: %s", name)
	}
}

func (s *Server) mihomoGET(ctx context.Context, path string) (map[string]any, error) {
	st := s.store.Get()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http:"+"//"+st.ControllerAddr+path, nil)
	if err != nil {
		return nil, err
	}
	if st.ControllerSecret != "" {
		req.Header.Set("Authorization", "Bearer "+st.ControllerSecret)
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("mihomo HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) mihomoPUT(ctx context.Context, path string, payload map[string]any) error {
	st := s.store.Get()
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "http:"+"//"+st.ControllerAddr+path, strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if st.ControllerSecret != "" {
		req.Header.Set("Authorization", "Bearer "+st.ControllerSecret)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("mihomo HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}
