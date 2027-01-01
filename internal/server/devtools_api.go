package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"ferry/internal/config"
	"ferry/internal/devtools"
)

func (s *Server) devtoolsScanOptions(st config.Settings) devtools.ScanOptions {
	ferryPorts := []int{
		st.MixedPort,
		st.ForceProxyPort,
		st.SocksPort,
		st.HTTPPort,
		st.MitmPort,
		st.ConnectPort,
	}
	if _, pStr, err := net.SplitHostPort(st.UIAddr); err == nil {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
			ferryPorts = append(ferryPorts, p)
		}
	}
	if _, pStr, err := net.SplitHostPort(st.ControllerAddr); err == nil {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
			ferryPorts = append(ferryPorts, p)
		}
	}

	runningAsRoot := os.Geteuid() == 0
	allowedUID := os.Getuid()
	if runningAsRoot {
		allowedUID = devtools.ResolveOwnerUID(s.store.DataDir())
	}

	return devtools.ScanOptions{
		FerryPorts:    ferryPorts,
		SentinelPorts: st.SentinelPorts,
		SelfPID:       os.Getpid(),
		AllowedUID:    allowedUID,
		RunningAsRoot: runningAsRoot,
	}
}

func (s *Server) buildHostsPayload(st config.Settings) map[string]any {
	profiles := make([]config.HostsProfile, 0, len(st.HostsProfiles))
	for _, hp := range st.HostsProfiles {
		cp := hp
		if strings.TrimSpace(cp.RawText) == "" && len(cp.Entries) > 0 {
			cp.RawText = devtools.FormatHostsText(cp.Entries)
		}
		profiles = append(profiles, cp)
	}
	eff := config.EffectiveHosts(st)
	return map[string]any{
		"hosts_enabled":   st.HostsEnabled,
		"profiles":        profiles,
		"effective_hosts": eff,
		"effective_count": len(eff),
		"system_hosts":    devtools.ReadSystemHosts(),
	}
}

// applyHostsReloadOrRollback attempts engine.Reload(); if reload fails, rolls back settings to prev and reports any rollback failure honestly.
// Caller MUST hold s.hostsMu.
func (s *Server) applyHostsReloadOrRollback(prev config.Settings) error {
	if s.engine == nil {
		return nil
	}
	if err := s.engine.Reload(); err != nil {
		_, rbSaveErr := s.store.Update(func(cfg *config.Settings) error {
			cfg.HostsEnabled = prev.HostsEnabled
			cfg.Hosts = prev.Hosts
			cfg.HostsProfiles = prev.HostsProfiles
			return nil
		})
		rbReloadErr := s.engine.Reload()
		if rbSaveErr != nil || rbReloadErr != nil {
			return fmt.Errorf("应用 Hosts 热重载失败 (%w)，且自动回滚异常 (save=%v, reload=%v)", err, rbSaveErr, rbReloadErr)
		}
		return fmt.Errorf("应用 Hosts 热重载失败（已自动回滚以保障代理稳定）: %w", err)
	}
	return nil
}

func (s *Server) handleDevToolsHosts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.buildHostsPayload(s.store.Get()))
}

func (s *Server) handleDevToolsHostsToggle(w http.ResponseWriter, r *http.Request) {
	s.hostsMu.Lock()
	defer s.hostsMu.Unlock()
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	prev := s.store.Get()
	updated, err := s.store.Update(func(cfg *config.Settings) error {
		cfg.HostsEnabled = req.Enabled
		config.SyncHostsFromProfiles(cfg)
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.applyHostsReloadOrRollback(prev); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	payload := s.buildHostsPayload(updated)
	payload["ok"] = true
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleDevToolsHostsProfiles(w http.ResponseWriter, r *http.Request) {
	s.hostsMu.Lock()
	defer s.hostsMu.Unlock()
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, s.buildHostsPayload(s.store.Get()))
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ID      string            `json:"id"`
		Name    string            `json:"name"`
		Color   string            `json:"color"`
		Enabled *bool             `json:"enabled"`
		RawText *string           `json:"raw_text"`
		Entries map[string]string `json:"entries"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "环境名称不能为空")
		return
	}
	color := strings.TrimSpace(req.Color)
	if color == "" {
		color = "blue"
	}

	var parsedEntries map[string]string
	var rawText string
	var parseErr error
	if req.RawText != nil {
		rawText = *req.RawText
		parsedEntries, parseErr = devtools.ParseHostsText(rawText)
	} else {
		parsedEntries, parseErr = devtools.ValidateHostsEntries(req.Entries)
		rawText = devtools.FormatHostsText(parsedEntries)
	}
	if parseErr != nil {
		writeError(w, http.StatusBadRequest, parseErr.Error())
		return
	}

	now := time.Now().Unix()
	targetID := strings.TrimSpace(req.ID)
	prev := s.store.Get()
	var savedProfile config.HostsProfile

	updated, err := s.store.Update(func(cfg *config.Settings) error {
		if targetID != "" {
			for i := range cfg.HostsProfiles {
				if cfg.HostsProfiles[i].ID == targetID {
					cfg.HostsProfiles[i].Name = name
					cfg.HostsProfiles[i].Color = color
					cfg.HostsProfiles[i].Entries = parsedEntries
					cfg.HostsProfiles[i].RawText = rawText
					cfg.HostsProfiles[i].UpdatedAt = now
					if req.Enabled != nil {
						cfg.HostsProfiles[i].Enabled = *req.Enabled
					}
					savedProfile = cfg.HostsProfiles[i]
					config.SyncHostsFromProfiles(cfg)
					return nil
				}
			}
		}
		if targetID == "" {
			targetID = devtools.NewHostsProfileID()
		}
		en := true
		if req.Enabled != nil {
			en = *req.Enabled
		}
		hp := config.HostsProfile{
			ID:        targetID,
			Name:      name,
			Color:     color,
			Enabled:   en,
			Entries:   parsedEntries,
			RawText:   rawText,
			UpdatedAt: now,
		}
		cfg.HostsProfiles = append(cfg.HostsProfiles, hp)
		if en && len(parsedEntries) > 0 {
			cfg.HostsEnabled = true
		}
		savedProfile = hp
		config.SyncHostsFromProfiles(cfg)
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.applyHostsReloadOrRollback(prev); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	payload := s.buildHostsPayload(updated)
	payload["ok"] = true
	payload["profile"] = savedProfile
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleDevToolsHostsProfileAction(w http.ResponseWriter, r *http.Request) {
	s.hostsMu.Lock()
	defer s.hostsMu.Unlock()
	rest := strings.TrimPrefix(r.URL.Path, "/api/devtools/hosts/profiles/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "missing profile id")
		return
	}
	id := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	// DELETE /api/devtools/hosts/profiles/{id}
	if r.Method == http.MethodDelete && action == "" {
		prev := s.store.Get()
		found := false
		updated, err := s.store.Update(func(cfg *config.Settings) error {
			next := make([]config.HostsProfile, 0, len(cfg.HostsProfiles))
			for _, hp := range cfg.HostsProfiles {
				if hp.ID == id {
					found = true
					continue
				}
				next = append(next, hp)
			}
			if !found {
				return fmt.Errorf("未找到 Hosts 环境 %q", id)
			}
			cfg.HostsProfiles = next
			if len(next) == 0 {
				cfg.Hosts = map[string]string{}
			} else {
				config.SyncHostsFromProfiles(cfg)
			}
			return nil
		})
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if err := s.applyHostsReloadOrRollback(prev); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		payload := s.buildHostsPayload(updated)
		payload["ok"] = true
		writeJSON(w, http.StatusOK, payload)
		return
	}

	// POST /api/devtools/hosts/profiles/{id}/activate
	if r.Method == http.MethodPost && action == "activate" {
		var req struct {
			Exclusive bool  `json:"exclusive"`
			Enabled   *bool `json:"enabled"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		prev := s.store.Get()
		now := time.Now().Unix()
		updated, err := s.store.Update(func(cfg *config.Settings) error {
			found := false
			for i := range cfg.HostsProfiles {
				if cfg.HostsProfiles[i].ID == id {
					found = true
					if req.Exclusive {
						cfg.HostsProfiles[i].Enabled = true
					} else if req.Enabled != nil {
						cfg.HostsProfiles[i].Enabled = *req.Enabled
					} else {
						cfg.HostsProfiles[i].Enabled = !cfg.HostsProfiles[i].Enabled
					}
					cfg.HostsProfiles[i].UpdatedAt = now
				} else if req.Exclusive {
					cfg.HostsProfiles[i].Enabled = false
				}
			}
			if !found {
				return fmt.Errorf("未找到 Hosts 环境 %q", id)
			}
			if req.Exclusive || (req.Enabled != nil && *req.Enabled) {
				cfg.HostsEnabled = true
			}
			config.SyncHostsFromProfiles(cfg)
			return nil
		})
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if err := s.applyHostsReloadOrRollback(prev); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		payload := s.buildHostsPayload(updated)
		payload["ok"] = true
		writeJSON(w, http.StatusOK, payload)
		return
	}

	writeError(w, http.StatusMethodNotAllowed, "unsupported action")
}

func (s *Server) handleDevToolsPorts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st := s.store.Get()
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()

	snap, err := devtools.ScanListeningPorts(ctx, s.devtoolsScanOptions(st))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if q != "" {
		filtered := make([]devtools.ListeningPort, 0, len(snap.Listeners))
		for _, l := range snap.Listeners {
			if strings.Contains(strconv.Itoa(l.Port), q) ||
				strings.Contains(strconv.Itoa(l.PID), q) ||
				strings.Contains(strings.ToLower(l.Process), q) ||
				strings.Contains(strings.ToLower(l.Command), q) ||
				strings.Contains(strings.ToLower(l.Address), q) {
				filtered = append(filtered, l)
			}
		}
		snap.Listeners = filtered
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleDevToolsSentinelPorts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Ports  *[]int `json:"ports"`
		Add    *int   `json:"add"`
		Remove *int   `json:"remove"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.store.Update(func(cfg *config.Settings) error {
		if req.Ports != nil {
			cleaned := make([]int, 0, len(*req.Ports))
			seen := map[int]bool{}
			for _, pt := range *req.Ports {
				if pt < 1 || pt > 65535 {
					return fmt.Errorf("端口号必须在 1-65535 之间（收到 %d）", pt)
				}
				if !seen[pt] && len(cleaned) < 64 {
					seen[pt] = true
					cleaned = append(cleaned, pt)
				}
			}
			cfg.SentinelPorts = cleaned
			return nil
		}
		if req.Add != nil {
			pt := *req.Add
			if pt < 1 || pt > 65535 {
				return fmt.Errorf("端口号必须在 1-65535 之间（收到 %d）", pt)
			}
			for _, cur := range cfg.SentinelPorts {
				if cur == pt {
					return nil
				}
			}
			if len(cfg.SentinelPorts) >= 64 {
				return fmt.Errorf("最多关注 64 个哨兵端口")
			}
			cfg.SentinelPorts = append(cfg.SentinelPorts, pt)
		}
		if req.Remove != nil {
			pt := *req.Remove
			next := make([]int, 0, len(cfg.SentinelPorts))
			for _, cur := range cfg.SentinelPorts {
				if cur != pt {
					next = append(next, cur)
				}
			}
			cfg.SentinelPorts = next
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	snap, _ := devtools.ScanListeningPorts(ctx, s.devtoolsScanOptions(updated))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"sentinel_ports": updated.SentinelPorts,
		"snapshot":       snap,
	})
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func (s *Server) handleDevToolsPortKill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !isLoopbackRemoteAddr(r.RemoteAddr) {
		writeError(w, http.StatusForbidden, "仅允许本机回环请求终止本地进程")
		return
	}
	var req struct {
		PID   int  `json:"pid"`
		Port  int  `json:"port"`
		Force bool `json:"force"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	st := s.store.Get()
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()

	stopped, err := devtools.StopProcessOnPort(ctx, req.PID, req.Port, req.Force, s.devtoolsScanOptions(st))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	snap, _ := devtools.ScanListeningPorts(ctx, s.devtoolsScanOptions(st))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"stopped":  stopped,
		"snapshot": snap,
	})
}
