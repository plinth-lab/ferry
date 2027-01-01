package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ferry/internal/config"
	"ferry/internal/tunnel"
)

func (s *Server) handleTunnelStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.tunnel == nil {
		writeError(w, http.StatusServiceUnavailable, "tunnel manager unavailable")
		return
	}
	writeJSON(w, http.StatusOK, s.tunnel.Status())
}

func (s *Server) handleTunnelConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.tunnel == nil {
		writeError(w, http.StatusServiceUnavailable, "tunnel manager unavailable")
		return
	}
	var req struct {
		Enabled            *bool   `json:"enabled"`
		ServerAddr         *string `json:"server_addr"`
		Token              *string `json:"token"`
		ClearToken         bool    `json:"clear_token"`
		UseTLS             *bool   `json:"use_tls"`
		InsecureSkipVerify *bool   `json:"insecure_skip_verify"`
		ServerName         *string `json:"server_name"`
		BaseDomain         *string `json:"base_domain"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	_, err := s.store.Update(func(cfg *config.Settings) error {
		if req.Enabled != nil {
			cfg.Tunnel.Enabled = *req.Enabled
		}
		if req.ServerAddr != nil {
			cfg.Tunnel.ServerAddr = strings.TrimSpace(*req.ServerAddr)
		}
		if req.ClearToken {
			cfg.Tunnel.Token = ""
		} else if req.Token != nil && strings.TrimSpace(*req.Token) != "" {
			cfg.Tunnel.Token = strings.TrimSpace(*req.Token)
		}
		if req.UseTLS != nil {
			cfg.Tunnel.UseTLS = *req.UseTLS
		}
		if req.InsecureSkipVerify != nil {
			cfg.Tunnel.InsecureSkipVerify = *req.InsecureSkipVerify
		}
		if req.ServerName != nil {
			cfg.Tunnel.ServerName = strings.TrimSpace(*req.ServerName)
		}
		if req.BaseDomain != nil {
			cfg.Tunnel.BaseDomain = strings.Trim(strings.ToLower(strings.TrimSpace(*req.BaseDomain)), ".")
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.tunnel.Sync()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": s.tunnel.Status(),
	})
}

func (s *Server) handleTunnelTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.tunnel == nil {
		writeError(w, http.StatusServiceUnavailable, "tunnel manager unavailable")
		return
	}
	var req struct {
		ServerAddr         string `json:"server_addr"`
		Token              string `json:"token"`
		UseTLS             *bool  `json:"use_tls"`
		InsecureSkipVerify *bool  `json:"insecure_skip_verify"`
		ServerName         string `json:"server_name"`
	}
	_ = decodeJSON(r, &req)

	cfg := s.store.Get().Tunnel
	if strings.TrimSpace(req.ServerAddr) != "" {
		cfg.ServerAddr = strings.TrimSpace(req.ServerAddr)
	}
	if strings.TrimSpace(req.Token) != "" {
		cfg.Token = strings.TrimSpace(req.Token)
	}
	if req.UseTLS != nil {
		cfg.UseTLS = *req.UseTLS
	}
	if req.InsecureSkipVerify != nil {
		cfg.InsecureSkipVerify = *req.InsecureSkipVerify
	}
	if strings.TrimSpace(req.ServerName) != "" {
		cfg.ServerName = strings.TrimSpace(req.ServerName)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	res, err := s.tunnel.TestConnection(ctx, cfg)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleTunnelReconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.tunnel == nil {
		writeError(w, http.StatusServiceUnavailable, "tunnel manager unavailable")
		return
	}
	s.tunnel.Reconnect()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": s.tunnel.Status(),
	})
}

func (s *Server) handleTunnelRules(w http.ResponseWriter, r *http.Request) {
	if s.tunnel == nil {
		writeError(w, http.StatusServiceUnavailable, "tunnel manager unavailable")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]any{
			"rules":  s.tunnel.Status().Rules,
			"status": s.tunnel.Status(),
		})
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req config.TunnelRule
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	norm, err := tunnel.ValidateTunnelRule(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	norm.UpdatedAt = time.Now().Unix()

	_, err = s.store.Update(func(cfg *config.Settings) error {
		// Prevent duplicate active subdomain or duplicate explicit TCP remote port within the same client
		for _, existing := range cfg.Tunnel.Rules {
			if existing.ID == norm.ID {
				continue
			}
			if norm.Protocol == "http" && existing.Protocol == "http" && existing.Subdomain == norm.Subdomain {
				return fmt.Errorf("子域名 %q 已在另一条规则中使用", norm.Subdomain)
			}
			if norm.Protocol == "tcp" && norm.RemotePort > 0 && existing.Protocol == "tcp" && existing.RemotePort == norm.RemotePort {
				return fmt.Errorf("远端 TCP 端口 :%d 已在另一条规则中使用", norm.RemotePort)
			}
		}
		for i := range cfg.Tunnel.Rules {
			if cfg.Tunnel.Rules[i].ID == norm.ID {
				cfg.Tunnel.Rules[i] = norm
				return nil
			}
		}
		cfg.Tunnel.Rules = append(cfg.Tunnel.Rules, norm)
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.tunnel.Sync()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"rule":   norm,
		"status": s.tunnel.Status(),
	})
}

func (s *Server) handleTunnelRuleAction(w http.ResponseWriter, r *http.Request) {
	if s.tunnel == nil {
		writeError(w, http.StatusServiceUnavailable, "tunnel manager unavailable")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/tunnel/rules/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "missing rule id")
		return
	}
	id := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	if r.Method == http.MethodDelete && action == "" {
		_, err := s.store.Update(func(cfg *config.Settings) error {
			next := make([]config.TunnelRule, 0, len(cfg.Tunnel.Rules))
			found := false
			for _, item := range cfg.Tunnel.Rules {
				if item.ID == id {
					found = true
					continue
				}
				next = append(next, item)
			}
			if !found {
				return fmt.Errorf("未找到隧道规则 %q", id)
			}
			cfg.Tunnel.Rules = next
			return nil
		})
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		_ = s.tunnel.Sync()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"status": s.tunnel.Status(),
		})
		return
	}

	if r.Method == http.MethodPost && action == "toggle" {
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		_ = decodeJSON(r, &req)
		now := time.Now().Unix()
		_, err := s.store.Update(func(cfg *config.Settings) error {
			for i := range cfg.Tunnel.Rules {
				if cfg.Tunnel.Rules[i].ID == id {
					if req.Enabled != nil {
						cfg.Tunnel.Rules[i].Enabled = *req.Enabled
					} else {
						cfg.Tunnel.Rules[i].Enabled = !cfg.Tunnel.Rules[i].Enabled
					}
					cfg.Tunnel.Rules[i].UpdatedAt = now
					return nil
				}
			}
			return fmt.Errorf("未找到隧道规则 %q", id)
		})
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		_ = s.tunnel.Sync()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"status": s.tunnel.Status(),
		})
		return
	}

	writeError(w, http.StatusMethodNotAllowed, "unsupported action")
}
