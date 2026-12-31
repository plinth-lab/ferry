package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ferry/internal/config"
	"ferry/internal/mitm"
	"ferry/internal/sysproxy"
)

func (s *Server) handleCAPortal(w http.ResponseWriter, r *http.Request) {
	if s.mitm == nil {
		writeError(w, http.StatusServiceUnavailable, "mitm manager unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	st := s.store.Get()
	_, _ = io.WriteString(w, mitm.BuildCAPortalHTML(s.mitm.CA().Fingerprint(), st.MitmPort, mitm.LANAddresses()))
}

func (s *Server) handleCACertDownload(w http.ResponseWriter, r *http.Request) {
	if s.mitm == nil {
		writeError(w, http.StatusServiceUnavailable, "mitm manager unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="Ferry-Root-CA.crt"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(s.mitm.CA().CertPEM())
}

func (s *Server) handleMitmConfig(w http.ResponseWriter, r *http.Request) {
	if s.mitm == nil {
		writeError(w, http.StatusServiceUnavailable, "mitm manager unavailable")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, s.mitm.Status())
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		Enabled         *bool     `json:"enabled"`
		Port            *int      `json:"port"`
		AllowLAN        *bool     `json:"allow_lan"`
		DecryptMode     *string   `json:"decrypt_mode"`
		DecryptAll      *bool     `json:"decrypt_all"`
		BlockQUIC       *bool     `json:"block_quic"`
		Allowlist       *[]string `json:"allowlist"`
		Denylist        *[]string `json:"denylist"`
		MaxRecords      *int      `json:"max_records"`
		SysProxyUseMitm *bool     `json:"sysproxy_use_mitm"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	prev := s.store.Get()
	updated, err := s.store.Update(func(cfg *config.Settings) error {
		if req.Enabled != nil {
			cfg.MitmEnabled = *req.Enabled
		}
		if req.Port != nil {
			if *req.Port < 1024 || *req.Port > 65535 {
				return fmt.Errorf("mitm port must be between 1024 and 65535")
			}
			cfg.MitmPort = *req.Port
		}
		if req.AllowLAN != nil {
			cfg.MitmAllowLAN = *req.AllowLAN
		}
		if req.DecryptMode != nil {
			mode := strings.ToLower(strings.TrimSpace(*req.DecryptMode))
			switch mode {
			case "allowlist", "smart", "all":
				cfg.MitmDecryptMode = mode
				cfg.MitmDecryptAll = mode == "all"
			default:
				return fmt.Errorf("invalid decrypt_mode: %q", mode)
			}
		} else if req.DecryptAll != nil {
			cfg.MitmDecryptAll = *req.DecryptAll
			if *req.DecryptAll {
				cfg.MitmDecryptMode = "all"
			} else if cfg.MitmDecryptMode == "all" || cfg.MitmDecryptMode == "" {
				cfg.MitmDecryptMode = "allowlist"
			}
		}
		if req.Denylist != nil {
			cleaned := make([]string, 0, len(*req.Denylist))
			seen := make(map[string]bool)
			for _, item := range *req.Denylist {
				item = strings.ToLower(strings.TrimSpace(item))
				if item != "" && !seen[item] {
					seen[item] = true
					cleaned = append(cleaned, item)
				}
			}
			cfg.MitmDenylist = cleaned
		}
		if req.BlockQUIC != nil {
			cfg.MitmBlockQUIC = *req.BlockQUIC
		}
		if req.Allowlist != nil {
			cleaned := make([]string, 0, len(*req.Allowlist))
			seen := make(map[string]bool)
			for _, item := range *req.Allowlist {
				item = strings.ToLower(strings.TrimSpace(item))
				if item != "" && !seen[item] {
					seen[item] = true
					cleaned = append(cleaned, item)
				}
			}
			cfg.MitmAllowlist = cleaned
		}
		if req.MaxRecords != nil {
			if *req.MaxRecords < 50 || *req.MaxRecords > 5000 {
				return fmt.Errorf("max_records must be between 50 and 5000")
			}
			cfg.MitmMaxRecords = *req.MaxRecords
		}
		if req.SysProxyUseMitm != nil {
			cfg.SysProxyUseMitm = *req.SysProxyUseMitm
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := s.mitm.Sync(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Reload Mihomo only when QUIC fallback rules might have changed.
	quicChanged := updated.MitmEnabled != prev.MitmEnabled ||
		updated.MitmBlockQUIC != prev.MitmBlockQUIC ||
		updated.MitmDecryptAll != prev.MitmDecryptAll ||
		updated.MitmDecryptMode != prev.MitmDecryptMode ||
		req.Allowlist != nil ||
		req.Denylist != nil
	if quicChanged {
		_ = s.engine.Reload()
	}

	// Sync macOS/OS system proxy port cleanly when toggling local capture or MITM state.
	needSysProxySync := updated.SysProxyUseMitm != prev.SysProxyUseMitm ||
		updated.MitmEnabled != prev.MitmEnabled ||
		updated.MitmPort != prev.MitmPort
	if needSysProxySync {
		sp, _ := sysproxy.Status()
		if (req.SysProxyUseMitm != nil && *req.SysProxyUseMitm && updated.MitmEnabled) || sp.Enabled || updated.SysProxyEnabled {
			port := s.effectiveSysProxyPort(updated)
			if err := sysproxy.Enable("127.0.0.1", port, updated.SysProxyBypass); err == nil {
				if !updated.SysProxyEnabled && updated.SysProxyUseMitm && updated.MitmEnabled {
					_, _ = s.store.Update(func(cfg *config.Settings) error {
						cfg.SysProxyEnabled = true
						return nil
					})
					if s.onSysProxyChanged != nil {
						s.onSysProxyChanged(true)
					}
				}
			}
		}
	}

	closedTunnels := s.mitm.ReconcileActiveTunnels(updated)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "closed_tunnels": closedTunnels, "mitm": s.mitm.Status()})
}

func (s *Server) handleMitmAllowlistAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Host string `json:"host"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	host := strings.ToLower(strings.TrimSpace(req.Host))
	if host == "" {
		writeError(w, http.StatusBadRequest, "host is required")
		return
	}
	_, err := s.store.Update(func(cfg *config.Settings) error {
		cfg.MitmDenylist = removeHostPattern(cfg.MitmDenylist, host)
		for _, existing := range cfg.MitmAllowlist {
			if strings.EqualFold(existing, host) {
				return nil
			}
		}
		cfg.MitmAllowlist = append(cfg.MitmAllowlist, host)
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	closed := s.mitm.ClosePassthroughMatching(host)
	if s.store.Get().MitmBlockQUIC {
		_ = s.engine.Reload()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "closed_tunnels": closed, "mitm": s.mitm.Status()})
}

func (s *Server) handleMitmAllowlistRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Host string `json:"host"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	host := strings.ToLower(strings.TrimSpace(req.Host))
	if host == "" {
		writeError(w, http.StatusBadRequest, "host is required")
		return
	}
	_, err := s.store.Update(func(cfg *config.Settings) error {
		next := make([]string, 0, len(cfg.MitmAllowlist))
		for _, existing := range cfg.MitmAllowlist {
			p := strings.ToLower(strings.TrimSpace(existing))
			if p == host || p == "*."+host || (strings.HasPrefix(p, "*.") && strings.HasSuffix(host, "."+strings.TrimPrefix(p, "*."))) {
				continue
			}
			next = append(next, existing)
		}
		cfg.MitmAllowlist = next
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	closed := s.mitm.CloseDecryptedMatching(host)
	if s.store.Get().MitmBlockQUIC {
		_ = s.engine.Reload()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "closed_tunnels": closed, "mitm": s.mitm.Status()})
}

func removeHostPattern(list []string, host string) []string {
	h := strings.ToLower(strings.TrimSpace(host))
	next := make([]string, 0, len(list))
	for _, existing := range list {
		p := strings.ToLower(strings.TrimSpace(existing))
		if p == h || p == "*."+h || (strings.HasPrefix(p, "*.") && strings.HasSuffix(h, "."+strings.TrimPrefix(p, "*."))) {
			continue
		}
		next = append(next, existing)
	}
	return next
}

func appendHostPatternUnique(list []string, host string) []string {
	h := strings.ToLower(strings.TrimSpace(host))
	for _, existing := range list {
		if strings.EqualFold(strings.TrimSpace(existing), h) {
			return list
		}
	}
	return append(list, h)
}

// handleMitmHostDecrypt handles per-domain lock/unlock across all 3 decrypt modes (allowlist / smart / all)
// and immediately evicts existing passthrough or decrypted connections for that host.
func (s *Server) handleMitmHostDecrypt(w http.ResponseWriter, r *http.Request) {
	if s.mitm == nil {
		writeError(w, http.StatusServiceUnavailable, "mitm manager unavailable")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Host    string `json:"host"`
		Decrypt bool   `json:"decrypt"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	host := strings.ToLower(strings.TrimSpace(req.Host))
	if host == "" {
		writeError(w, http.StatusBadRequest, "host is required")
		return
	}

	updated, err := s.store.Update(func(cfg *config.Settings) error {
		mode := mitm.EffectiveDecryptMode(*cfg)
		if req.Decrypt {
			cfg.MitmDenylist = removeHostPattern(cfg.MitmDenylist, host)
			if mode == "allowlist" || mitm.MatchesSmartBypass(host) {
				cfg.MitmAllowlist = appendHostPatternUnique(cfg.MitmAllowlist, host)
			}
		} else {
			cfg.MitmAllowlist = removeHostPattern(cfg.MitmAllowlist, host)
			if mode == "all" || (mode == "smart" && !mitm.MatchesSmartBypass(host)) {
				cfg.MitmDenylist = appendHostPatternUnique(cfg.MitmDenylist, host)
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var closed int
	if req.Decrypt {
		closed = s.mitm.ClosePassthroughMatching(host)
	} else {
		closed = s.mitm.CloseDecryptedMatching(host)
	}
	if updated.MitmBlockQUIC {
		_ = s.engine.Reload()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"closed_tunnels": closed,
		"mitm":           s.mitm.Status(),
	})
}

func (s *Server) handleMitmFlows(w http.ResponseWriter, r *http.Request) {
	if s.mitm == nil {
		writeError(w, http.StatusServiceUnavailable, "mitm manager unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		q := r.URL.Query().Get("q")
		writeJSON(w, http.StatusOK, map[string]any{
			"flows": s.mitm.Flows().List(q),
		})
	case http.MethodDelete:
		s.mitm.Flows().Clear()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleMitmFlowByID(w http.ResponseWriter, r *http.Request) {
	if s.mitm == nil {
		writeError(w, http.StatusServiceUnavailable, "mitm manager unavailable")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/mitm/flows/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]

	if len(parts) == 2 && parts[1] == "replay" && r.Method == http.MethodPost {
		code, err := s.mitm.Replay(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status_code": code})
		return
	}

	if len(parts) != 1 || r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rec, ok := s.mitm.Flows().Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "flow not found")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleMitmRules(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"rules": s.store.Get().MitmRules,
		})
	case http.MethodPost:
		var rule config.MitmRule
		if err := decodeJSON(r, &rule); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := normalizeAndValidateRule(&rule); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		updated, err := s.store.Update(func(cfg *config.Settings) error {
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
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rule": rule, "rules": updated.MitmRules})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleMitmRulesImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Replace bool              `json:"replace"`
		Rules   []config.MitmRule `json:"rules"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	for i := range req.Rules {
		if err := normalizeAndValidateRule(&req.Rules[i]); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("rule #%d: %v", i+1, err))
			return
		}
	}
	updated, err := s.store.Update(func(cfg *config.Settings) error {
		if req.Replace {
			cfg.MitmRules = req.Rules
			return nil
		}
		idx := make(map[string]int, len(cfg.MitmRules))
		for i, existing := range cfg.MitmRules {
			idx[existing.ID] = i
		}
		for _, nr := range req.Rules {
			if pos, ok := idx[nr.ID]; ok {
				cfg.MitmRules[pos] = nr
			} else {
				cfg.MitmRules = append(cfg.MitmRules, nr)
				idx[nr.ID] = len(cfg.MitmRules) - 1
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(req.Rules), "rules": updated.MitmRules})
}

func (s *Server) handleMitmRuleAction(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/mitm/rules/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]

	if len(parts) == 1 && r.Method == http.MethodDelete {
		updated, err := s.store.Update(func(cfg *config.Settings) error {
			for i, rule := range cfg.MitmRules {
				if rule.ID == id {
					cfg.MitmRules = append(cfg.MitmRules[:i], cfg.MitmRules[i+1:]...)
					return nil
				}
			}
			return fmt.Errorf("rule %q not found", id)
		})
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rules": updated.MitmRules})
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
			for i := range cfg.MitmRules {
				if cfg.MitmRules[i].ID == id {
					cfg.MitmRules[i].Enabled = req.Enabled
					return nil
				}
			}
			return fmt.Errorf("rule %q not found", id)
		})
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rules": updated.MitmRules})
		return
	}

	writeError(w, http.StatusMethodNotAllowed, "unsupported rule action")
}

func (s *Server) handleMitmBreakpoints(w http.ResponseWriter, r *http.Request) {
	if s.mitm == nil {
		writeError(w, http.StatusServiceUnavailable, "mitm manager unavailable")
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"breakpoints": s.mitm.Breakpoints().List(),
	})
}

func (s *Server) handleMitmBreakpointAction(w http.ResponseWriter, r *http.Request) {
	if s.mitm == nil {
		writeError(w, http.StatusServiceUnavailable, "mitm manager unavailable")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/mitm/breakpoints/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[1] != "resolve" || r.Method != http.MethodPost {
		writeError(w, http.StatusBadRequest, "expected POST /api/mitm/breakpoints/{id}/resolve")
		return
	}
	var dec mitm.BreakpointDecision
	if err := decodeJSON(r, &dec); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.mitm.Breakpoints().Resolve(parts[0], dec); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMitmEvents(w http.ResponseWriter, r *http.Request) {
	if s.mitm == nil {
		writeError(w, http.StatusServiceUnavailable, "mitm manager unavailable")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "event: ready\ndata: {}\n\n")
	flusher.Flush()

	ch := s.mitm.Flows().Subscribe()
	defer s.mitm.Flows().Unsubscribe(ch)

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case ev := <-ch:
			data, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}
}

func normalizeAndValidateRule(r *config.MitmRule) error {
	r.Name = strings.TrimSpace(r.Name)
	r.URLPattern = strings.TrimSpace(r.URLPattern)
	r.Action = strings.ToLower(strings.TrimSpace(r.Action))
	r.Method = strings.ToUpper(strings.TrimSpace(r.Method))
	r.Phase = strings.ToLower(strings.TrimSpace(r.Phase))

	if r.URLPattern == "" {
		return fmt.Errorf("url_pattern is required")
	}
	switch r.Action {
	case "map_local":
		if r.MockStatus <= 0 {
			r.MockStatus = http.StatusOK
		}
	case "rewrite":
	case "breakpoint":
		if r.Phase == "" {
			r.Phase = "response"
		}
		if r.Phase != "request" && r.Phase != "response" && r.Phase != "both" {
			return fmt.Errorf("breakpoint phase must be request, response, or both")
		}
	default:
		return fmt.Errorf("action must be map_local, rewrite, or breakpoint")
	}

	if r.ID == "" {
		b := make([]byte, 5)
		_, _ = rand.Read(b)
		r.ID = "r-" + hex.EncodeToString(b)
	}
	if r.Name == "" {
		r.Name = fmt.Sprintf("%s %s", r.Action, r.URLPattern)
	}
	return nil
}
