package server

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ferry/internal/config"
	"ferry/internal/core"
)

func (s *Server) handleRouting(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st := s.store.Get()
	writeJSON(w, http.StatusOK, map[string]any{
		"routing_preset":      st.RoutingPreset,
		"routing_proxy_group": st.RoutingProxyGroup,
		"adblock_enabled":     st.AdBlockEnabled,
		"force_proxy_port":    st.ForceProxyPort,
		"default_proxy_group": s.engine.DefaultProxyGroup(),
		"proxy_groups":        s.engine.ProxyGroups(),
		"geo_auto_update":     st.GeoAutoUpdate,
		"geo_update_interval": st.GeoUpdateInterval,
		"geo_files":           s.engine.GeoFilesInfo(),
		"rules":               st.CustomRoutes,
		"service_catalog":     core.BuiltinServicePresets(),
		"service_routes":      st.ServiceRoutes,
		"geosite_count":       s.geoSiteTotal(),
	})
}

func (s *Server) handleRoutingConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		RoutingPreset     *string `json:"routing_preset"`
		RoutingProxyGroup *string `json:"routing_proxy_group"`
		AdBlockEnabled    *bool   `json:"adblock_enabled"`
		GeoAutoUpdate     *bool   `json:"geo_auto_update"`
		GeoUpdateInterval *int    `json:"geo_update_interval"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	prev := s.store.Get()
	updated, err := s.store.Update(func(cfg *config.Settings) error {
		if req.RoutingPreset != nil {
			p := strings.TrimSpace(*req.RoutingPreset)
			if p != "profile" && p != "gfw_direct" && p != "cn_bypass" {
				return fmt.Errorf("invalid routing_preset: %s", p)
			}
			cfg.RoutingPreset = p
		}
		if req.RoutingProxyGroup != nil {
			cfg.RoutingProxyGroup = strings.TrimSpace(*req.RoutingProxyGroup)
		}
		if req.AdBlockEnabled != nil {
			cfg.AdBlockEnabled = *req.AdBlockEnabled
		}
		if req.GeoAutoUpdate != nil {
			cfg.GeoAutoUpdate = *req.GeoAutoUpdate
		}
		if req.GeoUpdateInterval != nil {
			if *req.GeoUpdateInterval < 1 || *req.GeoUpdateInterval > 720 {
				return fmt.Errorf("geo_update_interval must be between 1 and 720 hours")
			}
			cfg.GeoUpdateInterval = *req.GeoUpdateInterval
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := s.engine.Reload(); err != nil {
		// Roll back settings if Mihomo rejects the new preset (e.g. missing geosite.dat).
		_, _ = s.store.Update(func(cfg *config.Settings) error {
			cfg.RoutingPreset = prev.RoutingPreset
			cfg.RoutingProxyGroup = prev.RoutingProxyGroup
			cfg.AdBlockEnabled = prev.AdBlockEnabled
			cfg.GeoAutoUpdate = prev.GeoAutoUpdate
			cfg.GeoUpdateInterval = prev.GeoUpdateInterval
			return nil
		})
		writeError(w, http.StatusInternalServerError, "应用分流策略失败（请确认已存在或可下载 geosite.dat）: "+err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                  true,
		"routing_preset":      updated.RoutingPreset,
		"routing_proxy_group": updated.RoutingProxyGroup,
		"adblock_enabled":     updated.AdBlockEnabled,
		"force_proxy_port":    updated.ForceProxyPort,
		"default_proxy_group": s.engine.DefaultProxyGroup(),
		"geo_auto_update":     updated.GeoAutoUpdate,
		"geo_update_interval": updated.GeoUpdateInterval,
	})
}

func (s *Server) handleRoutingRules(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"rules": s.store.Get().CustomRoutes})
	case http.MethodPost:
		var rule config.RouteRule
		if err := decodeJSON(r, &rule); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := normalizeAndValidateRouteRule(&rule); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		prev := s.store.Get().CustomRoutes
		updated, err := s.store.Update(func(cfg *config.Settings) error {
			for i := range cfg.CustomRoutes {
				if cfg.CustomRoutes[i].ID == rule.ID ||
					(strings.EqualFold(cfg.CustomRoutes[i].Type, rule.Type) && strings.EqualFold(cfg.CustomRoutes[i].Value, rule.Value)) {
					rule.ID = cfg.CustomRoutes[i].ID
					cfg.CustomRoutes[i] = rule
					return nil
				}
			}
			// Prepend newly added custom rule so latest explicit override wins first.
			cfg.CustomRoutes = append([]config.RouteRule{rule}, cfg.CustomRoutes...)
			return nil
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := s.engine.Reload(); err != nil {
			_, _ = s.store.Update(func(cfg *config.Settings) error {
				cfg.CustomRoutes = prev
				return nil
			})
			writeError(w, http.StatusBadRequest, "规则未能通过内核校验: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rule": rule, "rules": updated.CustomRoutes})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleRoutingRulesBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Rules []config.RouteRule `json:"rules"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.Rules) == 0 {
		writeError(w, http.StatusBadRequest, "rules list is empty")
		return
	}
	for i := range req.Rules {
		if err := normalizeAndValidateRouteRule(&req.Rules[i]); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("rule #%d: %v", i+1, err))
			return
		}
	}
	prev := s.store.Get().CustomRoutes
	updated, err := s.store.Update(func(cfg *config.Settings) error {
		// Prepend new rules while overriding matching Type+Value in-place.
		for i := len(req.Rules) - 1; i >= 0; i-- {
			nr := req.Rules[i]
			merged := false
			for j := range cfg.CustomRoutes {
				if cfg.CustomRoutes[j].ID == nr.ID ||
					(strings.EqualFold(cfg.CustomRoutes[j].Type, nr.Type) && strings.EqualFold(cfg.CustomRoutes[j].Value, nr.Value)) {
					nr.ID = cfg.CustomRoutes[j].ID
					cfg.CustomRoutes[j] = nr
					merged = true
					break
				}
			}
			if !merged {
				cfg.CustomRoutes = append([]config.RouteRule{nr}, cfg.CustomRoutes...)
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.engine.Reload(); err != nil {
		_, _ = s.store.Update(func(cfg *config.Settings) error {
			cfg.CustomRoutes = prev
			return nil
		})
		writeError(w, http.StatusBadRequest, "批量规则未能通过内核校验: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(req.Rules), "rules": updated.CustomRoutes})
}

func (s *Server) handleRoutingRulesImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Replace bool               `json:"replace"`
		Rules   []config.RouteRule `json:"rules"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	for i := range req.Rules {
		if err := normalizeAndValidateRouteRule(&req.Rules[i]); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("rule #%d: %v", i+1, err))
			return
		}
	}
	prev := s.store.Get().CustomRoutes
	updated, err := s.store.Update(func(cfg *config.Settings) error {
		if req.Replace {
			cfg.CustomRoutes = req.Rules
			return nil
		}
		for _, nr := range req.Rules {
			merged := false
			for i := range cfg.CustomRoutes {
				if cfg.CustomRoutes[i].ID == nr.ID ||
					(strings.EqualFold(cfg.CustomRoutes[i].Type, nr.Type) && strings.EqualFold(cfg.CustomRoutes[i].Value, nr.Value)) {
					nr.ID = cfg.CustomRoutes[i].ID
					cfg.CustomRoutes[i] = nr
					merged = true
					break
				}
			}
			if !merged {
				cfg.CustomRoutes = append(cfg.CustomRoutes, nr)
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.engine.Reload(); err != nil {
		_, _ = s.store.Update(func(cfg *config.Settings) error {
			cfg.CustomRoutes = prev
			return nil
		})
		writeError(w, http.StatusBadRequest, "导入的规则未能通过内核校验: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(req.Rules), "rules": updated.CustomRoutes})
}


func (s *Server) handleRoutingRulesReorder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "ids is required")
		return
	}
	prev := s.store.Get().CustomRoutes
	updated, err := s.store.Update(func(cfg *config.Settings) error {
		byID := make(map[string]config.RouteRule, len(cfg.CustomRoutes))
		for _, item := range cfg.CustomRoutes {
			byID[item.ID] = item
		}
		next := make([]config.RouteRule, 0, len(cfg.CustomRoutes))
		seen := make(map[string]bool, len(cfg.CustomRoutes))
		for _, id := range req.IDs {
			if item, ok := byID[id]; ok && !seen[id] {
				seen[id] = true
				next = append(next, item)
			}
		}
		for _, item := range cfg.CustomRoutes {
			if !seen[item.ID] {
				next = append(next, item)
			}
		}
		cfg.CustomRoutes = next
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.engine.Reload(); err != nil {
		_, _ = s.store.Update(func(cfg *config.Settings) error {
			cfg.CustomRoutes = prev
			return nil
		})
		writeError(w, http.StatusInternalServerError, "调整规则顺序失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rules": updated.CustomRoutes})
}

func (s *Server) handleRoutingRuleAction(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/routing/rules/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]

	if len(parts) == 1 && (r.Method == http.MethodPut || r.Method == http.MethodPatch) {
		var rule config.RouteRule
		if err := decodeJSON(r, &rule); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		rule.ID = id
		if err := normalizeAndValidateRouteRule(&rule); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		prev := s.store.Get().CustomRoutes
		updated, err := s.store.Update(func(cfg *config.Settings) error {
			for i := range cfg.CustomRoutes {
				if cfg.CustomRoutes[i].ID == id {
					cfg.CustomRoutes[i] = rule
					return nil
				}
			}
			return fmt.Errorf("route rule %q not found", id)
		})
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if err := s.engine.Reload(); err != nil {
			_, _ = s.store.Update(func(cfg *config.Settings) error {
				cfg.CustomRoutes = prev
				return nil
			})
			writeError(w, http.StatusBadRequest, "规则未能通过内核校验: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rule": rule, "rules": updated.CustomRoutes})
		return
	}

	if len(parts) == 1 && r.Method == http.MethodDelete {
		updated, err := s.store.Update(func(cfg *config.Settings) error {
			for i, rule := range cfg.CustomRoutes {
				if rule.ID == id {
					cfg.CustomRoutes = append(cfg.CustomRoutes[:i], cfg.CustomRoutes[i+1:]...)
					return nil
				}
			}
			return fmt.Errorf("route rule %q not found", id)
		})
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if err := s.engine.Reload(); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rules": updated.CustomRoutes})
		return
	}

	if len(parts) == 2 && parts[1] == "toggle" && r.Method == http.MethodPost {
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		updated, err := s.store.Update(func(cfg *config.Settings) error {
			for i := range cfg.CustomRoutes {
				if cfg.CustomRoutes[i].ID == id {
					cfg.CustomRoutes[i].Enabled = req.Enabled
					return nil
				}
			}
			return fmt.Errorf("route rule %q not found", id)
		})
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if err := s.engine.Reload(); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rules": updated.CustomRoutes})
		return
	}

	writeError(w, http.StatusMethodNotAllowed, "unsupported route rule action")
}

func (s *Server) handleRoutingMatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	host := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("host")))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = strings.Trim(h, "[]")
	}
	st := s.store.Get()

	var matchedRule *config.RouteRule
	for i := range st.CustomRoutes {
		rule := st.CustomRoutes[i]
		if !rule.Enabled {
			continue
		}
		if routeRuleMatchesHost(rule, host) {
			cp := rule
			matchedRule = &cp
			break
		}
	}

	mitmMatched := st.MitmDecryptAll
	var mitmPattern string
	if !mitmMatched && host != "" {
		for _, pat := range st.MitmAllowlist {
			p := strings.ToLower(strings.TrimSpace(pat))
			if p == "" {
				continue
			}
			if p == "*" || p == host || (strings.HasPrefix(p, "*.") && (host == strings.TrimPrefix(p, "*.") || strings.HasSuffix(host, "."+strings.TrimPrefix(p, "*.")))) {
				mitmMatched = true
				mitmPattern = pat
				break
			}
		}
	}

	live := s.engine.MatchHost(host)

	writeJSON(w, http.StatusOK, map[string]any{
		"host":                host,
		"mode":                live.Mode,
		"effective_action":    live.Action,
		"effective_target":    live.Target,
		"effective_node":      live.Node,
		"effective_rule":      live.Rule,
		"routing_preset":      st.RoutingPreset,
		"default_proxy_group": s.engine.DefaultProxyGroup(),
		"matched_rule":        matchedRule,
		"mitm_decrypt_all":    st.MitmDecryptAll,
		"mitm_decrypted":      mitmMatched,
		"mitm_pattern":        mitmPattern,
	})
}

func (s *Server) handleRoutingGeoUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st := s.store.Get()
	reqURL := "http://" + st.ControllerAddr + "/configs/geo"
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, reqURL, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if st.ControllerSecret != "" {
		req.Header.Set("Authorization", "Bearer "+st.ControllerSecret)
	}
	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "请求内核更新 Geo 数据库失败: "+err.Error())
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Geo 更新失败 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body))))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"geo_files": s.engine.GeoFilesInfo(),
	})
}

func routeRuleMatchesHost(r config.RouteRule, host string) bool {
	if host == "" {
		return false
	}
	val := strings.ToLower(strings.TrimSpace(r.Value))
	switch strings.ToUpper(r.Type) {
	case "DOMAIN":
		return host == val
	case "DOMAIN-SUFFIX":
		return host == val || strings.HasSuffix(host, "."+val)
	case "DOMAIN-KEYWORD":
		return val != "" && strings.Contains(host, val)
	case "IP-CIDR", "IP-CIDR6":
		ip := net.ParseIP(host)
		if ip == nil {
			return false
		}
		_, ipNet, err := net.ParseCIDR(val)
		return err == nil && ipNet.Contains(ip)
	default:
		return false
	}
}

func normalizeAndValidateRouteRule(r *config.RouteRule) error {
	r.Type = strings.ToUpper(strings.TrimSpace(r.Type))
	if r.Type == "" {
		r.Type = "DOMAIN-SUFFIX"
	}
	r.Value = strings.ToLower(strings.TrimSpace(r.Value))
	if (r.Type == "DOMAIN-SUFFIX" || r.Type == "DOMAIN") && strings.Contains(r.Value, "://") {
		if u, err := url.Parse(r.Value); err == nil && u.Hostname() != "" {
			r.Value = strings.ToLower(u.Hostname())
		}
	}
	r.Value = strings.TrimPrefix(r.Value, "*.")
	r.Value = strings.TrimPrefix(r.Value, ".")
	r.Target = strings.TrimSpace(r.Target)
	r.Strategy = strings.ToLower(strings.TrimSpace(r.Strategy))
	r.Note = strings.TrimSpace(r.Note)

	if r.Type == "IP-CIDR" || r.Type == "IP-CIDR6" {
		if !strings.Contains(r.Value, "/") {
			if ip := net.ParseIP(r.Value); ip != nil {
				if ip.To4() != nil {
					r.Value = ip.To4().String() + "/32"
					r.Type = "IP-CIDR"
				} else {
					r.Value = ip.String() + "/128"
					r.Type = "IP-CIDR6"
				}
			}
		}
	}

	if r.Value == "" || strings.ContainsAny(r.Value, ", \t\r\n/") && r.Type != "IP-CIDR" && r.Type != "IP-CIDR6" {
		return fmt.Errorf("无效的规则值: %q", r.Value)
	}
	switch r.Type {
	case "DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD", "GEOSITE":
	case "GEOIP":
		r.Value = strings.ToUpper(r.Value)
	case "IP-CIDR", "IP-CIDR6":
		if _, _, err := net.ParseCIDR(r.Value); err != nil {
			return fmt.Errorf("无效的 IP/网段 %q: %w", r.Value, err)
		}
	default:
		return fmt.Errorf("不支持的规则类型 %q", r.Type)
	}

	// Normalize multi-target list (keep Target synced with Targets[0] for backward compatibility)
	if len(r.Targets) > 0 {
		cleaned := make([]string, 0, len(r.Targets))
		seen := make(map[string]bool)
		for _, t := range r.Targets {
			t = strings.TrimSpace(t)
			if t != "" && !seen[t] {
				seen[t] = true
				cleaned = append(cleaned, t)
			}
		}
		r.Targets = cleaned
	}
	if len(r.Targets) > 0 {
		r.Target = r.Targets[0]
		if len(r.Targets) == 1 {
			r.Targets = nil
			r.Strategy = ""
		} else if r.Strategy != "url-test" && r.Strategy != "select" {
			r.Strategy = "fallback"
		}
	} else {
		if r.Target == "" {
			r.Target = "DIRECT"
		}
		r.Strategy = ""
	}
	if r.ID == "" {
		b := make([]byte, 5)
		_, _ = rand.Read(b)
		r.ID = "rt-" + hex.EncodeToString(b)
	}
	return nil
}

func (s *Server) geoSiteTotal() int {
	total, _ := s.engine.GeoSiteCategories("", 1)
	return total
}

func (s *Server) handleRoutingGeoSites(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query().Get("q")
	total, items := s.engine.GeoSiteCategories(q, 80)
	writeJSON(w, http.StatusOK, map[string]any{
		"total": total,
		"query": q,
		"items": items,
	})
}

func (s *Server) handleRoutingServices(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ServiceRoutes map[string]string `json:"service_routes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	validSvc := make(map[string]bool)
	for _, svc := range core.BuiltinServicePresets() {
		validSvc[svc.ID] = true
	}
	prev := s.store.Get().ServiceRoutes
	updated, err := s.store.Update(func(cfg *config.Settings) error {
		if cfg.ServiceRoutes == nil {
			cfg.ServiceRoutes = map[string]string{}
		}
		for k, v := range req.ServiceRoutes {
			if !validSvc[k] {
				continue
			}
			v = strings.TrimSpace(v)
			if v == "" {
				delete(cfg.ServiceRoutes, k)
			} else {
				cfg.ServiceRoutes[k] = v
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.engine.Reload(); err != nil {
		_, _ = s.store.Update(func(cfg *config.Settings) error {
			cfg.ServiceRoutes = prev
			return nil
		})
		writeError(w, http.StatusInternalServerError, "应用服务分流预设失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"service_routes": updated.ServiceRoutes,
	})
}

func (s *Server) handleGroups(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		st := s.store.Get()
		writeJSON(w, http.StatusOK, map[string]any{
			"auto_region_enabled": st.AutoRegionGroups,
			"auto_region_names":   s.engine.AutoRegionGroupNames(),
			"custom_groups":       st.CustomGroups,
			"available_nodes":     s.engine.NodePool(),
			"proxy_groups":        s.engine.ProxyGroups(),
			"enabled_profile_ids": core.EffectiveEnabledProfileIDs(st),
			"profiles":            st.Profiles,
		})
	case http.MethodPost:
		var cg config.CustomGroup
		if err := decodeJSON(r, &cg); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		cg.Name = strings.TrimSpace(cg.Name)
		if cg.Name == "" || strings.EqualFold(cg.Name, "GLOBAL") {
			writeError(w, http.StatusBadRequest, "分组名称不能为空且不能为 GLOBAL")
			return
		}
		cg.Type = strings.ToLower(strings.TrimSpace(cg.Type))
		if cg.Type != "url-test" && cg.Type != "fallback" {
			cg.Type = "select"
		}
		cg.Filter = strings.TrimSpace(cg.Filter)
		cg.Exclude = strings.TrimSpace(cg.Exclude)
		cg.SourceProfile = strings.TrimSpace(cg.SourceProfile)
		if cg.ID == "" {
			b := make([]byte, 4)
			_, _ = rand.Read(b)
			cg.ID = "cg-" + hex.EncodeToString(b)
			cg.Enabled = true
		}

		prev := s.store.Get().CustomGroups
		updated, err := s.store.Update(func(cfg *config.Settings) error {
			for i := range cfg.CustomGroups {
				if cfg.CustomGroups[i].ID == cg.ID || strings.EqualFold(cfg.CustomGroups[i].Name, cg.Name) {
					cg.ID = cfg.CustomGroups[i].ID
					cfg.CustomGroups[i] = cg
					return nil
				}
			}
			cfg.CustomGroups = append(cfg.CustomGroups, cg)
			return nil
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := s.engine.Reload(); err != nil {
			_, _ = s.store.Update(func(cfg *config.Settings) error {
				cfg.CustomGroups = prev
				return nil
			})
			writeError(w, http.StatusInternalServerError, "应用自定义分组失败: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"group":         cg,
			"custom_groups": updated.CustomGroups,
			"proxy_groups":  s.engine.ProxyGroups(),
		})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleGroupAction(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/groups/"), "/")
	if id == "" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	prev := s.store.Get().CustomGroups
	updated, err := s.store.Update(func(cfg *config.Settings) error {
		next := make([]config.CustomGroup, 0, len(cfg.CustomGroups))
		for _, g := range cfg.CustomGroups {
			if g.ID != id {
				next = append(next, g)
			}
		}
		cfg.CustomGroups = next
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.engine.Reload(); err != nil {
		_, _ = s.store.Update(func(cfg *config.Settings) error {
			cfg.CustomGroups = prev
			return nil
		})
		writeError(w, http.StatusInternalServerError, "删除分组后重载失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"custom_groups": updated.CustomGroups,
		"proxy_groups":  s.engine.ProxyGroups(),
	})
}
