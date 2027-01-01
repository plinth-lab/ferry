package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"runtime"
	"strings"
	"sync"
	"time"

	"ferry/internal/autostart"
	"ferry/internal/config"
	"ferry/internal/connect"
	"ferry/internal/core"
	"ferry/internal/mcp"
	"ferry/internal/mitm"
	"ferry/internal/profile"
	cloudsync "ferry/internal/sync"
	"ferry/internal/sysproxy"
	"ferry/internal/tunnel"
	"ferry/web"
)

// Server exposes the embedded Web UI, local management API, MITM capture API, and Mihomo reverse proxy.
type Server struct {
	store             *config.Store
	engine            *core.Engine
	profiles          *profile.Manager
	mitm              *mitm.Manager
	connect           *connect.Manager
	tunnel            *tunnel.Manager
	syncMgr           *cloudsync.Manager
	mcpSrv            *mcp.Server
	execPath          string
	version           string
	onSysProxyChanged  func(enabled bool)
	onRestartRequested func()
	httpServer        *http.Server
	hostsMu           sync.Mutex
}

func New(store *config.Store, engine *core.Engine, profiles *profile.Manager, mitmMgr *mitm.Manager, connectMgr *connect.Manager, tunnelMgr *tunnel.Manager, execPath, version string, onSysProxyChanged func(bool), onRestartRequested func()) *Server {
	s := &Server{
		store:             store,
		engine:            engine,
		profiles:          profiles,
		mitm:              mitmMgr,
		connect:           connectMgr,
		tunnel:            tunnelMgr,
		syncMgr:           cloudsync.NewManager(store, engine, runtime.GOOS),
		mcpSrv:            mcp.NewServer(store, engine, mitmMgr, version),
		execPath:          execPath,
		version:           version,
		onSysProxyChanged:  onSysProxyChanged,
		onRestartRequested: onRestartRequested,
	}
	if s.syncMgr != nil {
		s.syncMgr.SetOnApplied(func() {
			if s.connect != nil {
				s.connect.ReloadQuickState()
			}
			if s.tunnel != nil {
				_ = s.tunnel.Sync()
			}
		})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleStatic)
	mux.HandleFunc("/ca", s.handleCAPortal)
	mux.HandleFunc("/ca.crt", s.handleCACertDownload)
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/reload", s.handleReload)
	mux.HandleFunc("/api/restart", s.handleRestart)
	mux.HandleFunc("/api/update/check", s.handleUpdateCheck)
	mux.HandleFunc("/api/update/apply", s.handleUpdateApply)
	mux.HandleFunc("/api/profiles", s.handleProfiles)
	mux.HandleFunc("/api/profiles/remote", s.handleAddRemote)
	mux.HandleFunc("/api/profiles/local", s.handleAddLocal)
	mux.HandleFunc("/api/profiles/", s.handleProfileAction)
	mux.HandleFunc("/api/import/verge", s.handleImportVerge)
	mux.HandleFunc("/api/sysproxy", s.handleSysProxy)
	mux.HandleFunc("/api/tun", s.handleTun)
	mux.HandleFunc("/api/autostart", s.handleAutostart)
	mux.HandleFunc("/api/routing", s.handleRouting)
	mux.HandleFunc("/api/routing/config", s.handleRoutingConfig)
	mux.HandleFunc("/api/routing/rules", s.handleRoutingRules)
	mux.HandleFunc("/api/routing/rules/batch", s.handleRoutingRulesBatch)
	mux.HandleFunc("/api/routing/rules/import", s.handleRoutingRulesImport)
	mux.HandleFunc("/api/routing/rules/reorder", s.handleRoutingRulesReorder)
	mux.HandleFunc("/api/routing/rules/", s.handleRoutingRuleAction)
	mux.HandleFunc("/api/routing/match", s.handleRoutingMatch)
	mux.HandleFunc("/api/routing/services", s.handleRoutingServices)
	mux.HandleFunc("/api/routing/geosites", s.handleRoutingGeoSites)
	mux.HandleFunc("/api/routing/geo/update", s.handleRoutingGeoUpdate)
	mux.HandleFunc("/api/groups", s.handleGroups)
	mux.HandleFunc("/api/groups/", s.handleGroupAction)
	mux.HandleFunc("/api/mitm/config", s.handleMitmConfig)
	mux.HandleFunc("/api/mitm/allowlist/add", s.handleMitmAllowlistAdd)
	mux.HandleFunc("/api/mitm/allowlist/remove", s.handleMitmAllowlistRemove)
	mux.HandleFunc("/api/mitm/host-decrypt", s.handleMitmHostDecrypt)
	mux.HandleFunc("/api/mitm/flows", s.handleMitmFlows)
	mux.HandleFunc("/api/mitm/flows/", s.handleMitmFlowByID)
	mux.HandleFunc("/api/mitm/rules", s.handleMitmRules)
	mux.HandleFunc("/api/mitm/rules/import", s.handleMitmRulesImport)
	mux.HandleFunc("/api/mitm/rules/", s.handleMitmRuleAction)
	mux.HandleFunc("/api/mitm/breakpoints", s.handleMitmBreakpoints)
	mux.HandleFunc("/api/mitm/breakpoints/", s.handleMitmBreakpointAction)
	mux.HandleFunc("/api/mitm/events", s.handleMitmEvents)
	mux.HandleFunc("/api/connect/status", s.handleConnectStatus)
	mux.HandleFunc("/api/connect/config", s.handleConnectConfig)
	mux.HandleFunc("/api/connect/qr.svg", s.handleConnectQR)
	mux.HandleFunc("/api/connect/devices", s.handleConnectDevices)
	mux.HandleFunc("/api/connect/devices/", s.handleConnectDevices)
	mux.HandleFunc("/api/connect/clipboard", s.handleConnectClipboard)
	mux.HandleFunc("/api/connect/files", s.handleConnectFiles)
	mux.HandleFunc("/api/connect/files/", s.handleConnectFileAction)
	mux.HandleFunc("/api/connect/events", s.handleConnectEvents)
	mux.HandleFunc("/api/connect/discover", s.handleConnectDiscover)
	mux.HandleFunc("/api/connect/send-peer", s.handleConnectSendPeer)
	mux.HandleFunc("/api/connect/pending", s.handleConnectPending)
	mux.HandleFunc("/api/connect/pending/", s.handleConnectPendingAction)
	mux.HandleFunc("/api/connect/authorize-peer", s.handleConnectAuthorizePeer)
	mux.HandleFunc("/api/connect/offers/", s.handleConnectOfferAction)
	mux.HandleFunc("/api/connect/offers", s.handleConnectOffers)
	mux.HandleFunc("/api/connect/groups/", s.handleConnectGroupAction)
	mux.HandleFunc("/api/connect/groups", s.handleConnectGroups)
	mux.HandleFunc("/api/connect/messages", s.handleConnectMessages)
	mux.HandleFunc("/api/connect/quick/state", s.handleQuickState)
	mux.HandleFunc("/api/connect/quick/ingest", s.handleQuickIngest)
	mux.HandleFunc("/api/connect/quick/ignore-hash", s.handleQuickIgnoreHash)
	mux.HandleFunc("/api/connect/quick/heartbeat", s.handleQuickHeartbeat)
	mux.HandleFunc("/api/connect/quick/history", s.handleQuickHistoryClear)
	mux.HandleFunc("/api/connect/quick/items/", s.handleQuickItems)
	mux.HandleFunc("/api/connect/quick/boards", s.handleQuickBoards)
	mux.HandleFunc("/api/connect/quick/boards/", s.handleQuickBoardAction)
	mux.HandleFunc("/api/connect/quick/images/", s.handleQuickImage)
	mux.HandleFunc("/api/connect/quick/icons/", s.handleQuickAppIcon)
	mux.HandleFunc("/api/sync/status", s.handleSyncStatus)
	mux.HandleFunc("/api/sync/config", s.handleSyncConfig)
	mux.HandleFunc("/api/sync/test", s.handleSyncTest)
	mux.HandleFunc("/api/sync/now", s.handleSyncNow)
	mux.HandleFunc("/api/sync/sources", s.handleSyncSources)
	mux.HandleFunc("/api/sync/preview", s.handleSyncPreview)
	mux.HandleFunc("/api/sync/pull", s.handleSyncPull)
	mux.HandleFunc("/api/sync/restore", s.handleSyncRestore)
	mux.HandleFunc("/api/devtools/hosts", s.handleDevToolsHosts)
	mux.HandleFunc("/api/devtools/hosts/toggle", s.handleDevToolsHostsToggle)
	mux.HandleFunc("/api/devtools/hosts/profiles", s.handleDevToolsHostsProfiles)
	mux.HandleFunc("/api/devtools/hosts/profiles/", s.handleDevToolsHostsProfileAction)
	mux.HandleFunc("/api/devtools/ports", s.handleDevToolsPorts)
	mux.HandleFunc("/api/devtools/ports/sentinel", s.handleDevToolsSentinelPorts)
	mux.HandleFunc("/api/devtools/ports/kill", s.handleDevToolsPortKill)
	mux.HandleFunc("/api/tunnel/status", s.handleTunnelStatus)
	mux.HandleFunc("/api/tunnel/config", s.handleTunnelConfig)
	mux.HandleFunc("/api/tunnel/test", s.handleTunnelTest)
	mux.HandleFunc("/api/tunnel/reconnect", s.handleTunnelReconnect)
	mux.HandleFunc("/api/tunnel/rules", s.handleTunnelRules)
	mux.HandleFunc("/api/tunnel/rules/", s.handleTunnelRuleAction)
	mux.Handle("/mcp", s.mcpSrv)
	mux.Handle("/mihomo/", s.mihomoProxyHandler())

	st := store.Get()
	s.httpServer = &http.Server{
		Addr:              st.UIAddr,
		Handler:           s.localGuard(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s
}

func (s *Server) Start() error {
	err := s.httpServer.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) localGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. DNS-Rebinding defense: strictly validate Host header against loopback / configured UIAddr.
		if r.Host != "" && !s.isTrustedHost(r.Host) {
			writeError(w, http.StatusForbidden, "untrusted host header blocked")
			return
		}
		isMutating := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
		// 2. Reject browser Fetch Metadata cross-site mutations (even if Origin were omitted).
		if isMutating && strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
			writeError(w, http.StatusForbidden, "cross-site mutation blocked")
			return
		}
		// 3. Privileged control mutations must originate from loopback peers.
		if isMutating && isPrivilegedMutationPath(r.URL.Path) && r.RemoteAddr != "" && !isLoopbackRemoteAddr(r.RemoteAddr) {
			writeError(w, http.StatusForbidden, "privileged operation requires loopback caller")
			return
		}

		origin := r.Header.Get("Origin")
		if origin != "" {
			if isTrustedLocalOrigin(origin) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			} else if isMutating {
				writeError(w, http.StatusForbidden, "cross-origin mutation blocked")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) isTrustedHost(hostHeader string) bool {
	h := strings.ToLower(strings.TrimSpace(hostHeader))
	if parsed, _, err := net.SplitHostPort(h); err == nil {
		h = parsed
	}
	h = strings.Trim(h, "[]")
	if h == "127.0.0.1" || h == "localhost" || h == "::1" {
		return true
	}
	if s.store != nil {
		uiHost := strings.ToLower(strings.TrimSpace(s.store.Get().UIAddr))
		if parsed, _, err := net.SplitHostPort(uiHost); err == nil {
			uiHost = strings.Trim(parsed, "[]")
		}
		if uiHost != "" && uiHost != "0.0.0.0" && uiHost != "::" && h == uiHost {
			return true
		}
	}
	return false
}

func isPrivilegedMutationPath(path string) bool {
	return path == "/api/devtools/ports/kill" ||
		path == "/api/restart" ||
		path == "/api/settings" ||
		path == "/api/tunnel/config" ||
		strings.HasPrefix(path, "/api/tunnel/rules") ||
		strings.HasPrefix(path, "/api/devtools/hosts")
}

func isTrustedLocalOrigin(origin string) bool {
	if strings.HasPrefix(origin, "chrome-extension://") || strings.HasPrefix(origin, "moz-extension://") || strings.HasPrefix(origin, "wails://") {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

// redactSettings strips all stored secrets before returning Settings in any HTTP API response.
func redactSettings(st config.Settings) config.Settings {
	st.ControllerSecret = ""
	st.Tunnel.Token = ""
	st.Sync.Password = ""
	st.Sync.SecretKey = ""
	st.Sync.Passphrase = ""
	return st
}

func (s *Server) mihomoProxyHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st := s.store.Get()
		target, err := url.Parse("http://" + st.ControllerAddr)
		if err != nil {
			writeError(w, http.StatusBadGateway, "invalid mihomo controller address")
			return
		}
		rp := &httputil.ReverseProxy{
			FlushInterval: -1,
			ModifyResponse: func(resp *http.Response) error {
				// localGuard already sets exact trusted CORS headers; strip upstream mihomo '*' duplicates
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Private-Network")
				resp.Header.Del("Vary")
				return nil
			},
			Director: func(req *http.Request) {
				req.URL.Scheme = target.Scheme
				req.URL.Host = target.Host
				trimmed := strings.TrimPrefix(req.URL.Path, "/mihomo")
				if trimmed == "" {
					trimmed = "/"
				}
				req.URL.Path = trimmed
				req.URL.RawPath = ""
				req.Host = target.Host
				if st.ControllerSecret != "" {
					req.Header.Set("Authorization", "Bearer "+st.ControllerSecret)
					q := req.URL.Query()
					if q.Get("token") == "" {
						q.Set("token", st.ControllerSecret)
						req.URL.RawQuery = q.Encode()
					}
				}
			},
			ErrorHandler: func(rw http.ResponseWriter, req *http.Request, proxyErr error) {
				writeError(rw, http.StatusBadGateway, "mihomo controller unreachable: "+proxyErr.Error())
			},
		}
		rp.ServeHTTP(w, r)
	})
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(web.FS, "dist")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleanPath == "" || cleanPath == "." {
		cleanPath = "index.html"
	}
	data, err := fs.ReadFile(sub, cleanPath)
	if err != nil {
		if !strings.Contains(path.Base(cleanPath), ".") {
			data, err = fs.ReadFile(sub, "index.html")
			cleanPath = "index.html"
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	switch {
	case strings.HasSuffix(cleanPath, ".html"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
	case strings.HasSuffix(cleanPath, ".js"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case strings.HasSuffix(cleanPath, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case strings.HasSuffix(cleanPath, ".svg"):
		w.Header().Set("Content-Type", "image/svg+xml")
	case strings.HasSuffix(cleanPath, ".png"):
		w.Header().Set("Content-Type", "image/png")
	}
	_, _ = w.Write(data)
}

func (s *Server) effectiveSysProxyPort(st config.Settings) int {
	if st.SysProxyUseMitm && st.MitmEnabled && st.MitmPort > 0 {
		return st.MitmPort
	}
	return st.MixedPort
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st := redactSettings(s.store.Get())
	sp, _ := sysproxy.Status()
	as, _ := autostart.Status()
	var mitmStatus any
	if s.mitm != nil {
		mitmStatus = s.mitm.Status()
	}
	var connectStatus any
	if s.connect != nil {
		connectStatus = s.connect.Status()
	}
	var tunnelStatus any
	if s.tunnel != nil {
		tunnelStatus = s.tunnel.Status()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"version":   s.version,
		"os":        runtime.GOOS,
		"arch":      runtime.GOARCH,
		"pid":       os.Getpid(),
		"data_dir":  s.store.DataDir(),
		"exec_path": s.execPath,
		"engine":    s.engine.Status(),
		"mitm":      mitmStatus,
		"connect":   connectStatus,
		"tunnel":    tunnelStatus,
		"tun_hint":  core.TunPrivilegeHint(s.execPath),
		"settings":  st,
		"sysproxy":  sp,
		"autostart": as,
	})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		MixedPort        *int               `json:"mixed_port"`
		SocksPort        *int               `json:"socks_port"`
		HTTPPort         *int               `json:"http_port"`
		HostsEnabled     *bool              `json:"hosts_enabled"`
		AutoRegionGroups *bool              `json:"auto_region_groups"`
		Hosts            *map[string]string `json:"hosts"`
		AllowLAN         *bool     `json:"allow_lan"`
		Mode             *string   `json:"mode"`
		LogLevel         *string   `json:"log_level"`
		IPv6             *bool     `json:"ipv6"`
		SysProxyBypass   *[]string `json:"sysproxy_bypass"`
		TunStack         *string   `json:"tun_stack"`
		TunStrictRoute   *bool     `json:"tun_strict_route"`
		TunExcludeRoutes *[]string `json:"tun_exclude_routes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	prev := s.store.Get()
	updated, err := s.store.Update(func(cfg *config.Settings) error {
		if req.MixedPort != nil {
			if *req.MixedPort < 1024 || *req.MixedPort > 65535 {
				return fmt.Errorf("mixed_port must be between 1024 and 65535")
			}
			cfg.MixedPort = *req.MixedPort
		}
		if req.SocksPort != nil {
			if *req.SocksPort < 0 || *req.SocksPort > 65535 {
				return fmt.Errorf("socks_port must be 0 or 1-65535")
			}
			cfg.SocksPort = *req.SocksPort
		}
		if req.HTTPPort != nil {
			if *req.HTTPPort < 0 || *req.HTTPPort > 65535 {
				return fmt.Errorf("http_port must be 0 or 1-65535")
			}
			cfg.HTTPPort = *req.HTTPPort
		}
		if req.HostsEnabled != nil {
			cfg.HostsEnabled = *req.HostsEnabled
		}
		if req.AutoRegionGroups != nil {
			cfg.AutoRegionGroups = *req.AutoRegionGroups
		}
		if req.Hosts != nil {
			cleaned := make(map[string]string, len(*req.Hosts))
			for k, v := range *req.Hosts {
				k = strings.TrimSpace(k)
				v = strings.TrimSpace(v)
				if k != "" && v != "" {
					cleaned[k] = v
				}
			}
			cfg.Hosts = cleaned
			if len(cfg.HostsProfiles) == 0 && len(cleaned) > 0 {
				cfg.HostsProfiles = []config.HostsProfile{{
					ID:      "default",
					Name:    "默认环境",
					Color:   "blue",
					Enabled: true,
					Entries: cleaned,
				}}
			} else if len(cfg.HostsProfiles) == 1 && cfg.HostsProfiles[0].ID == "default" {
				cfg.HostsProfiles[0].Entries = cleaned
				cfg.HostsProfiles[0].RawText = ""
			}
		}
		if req.AllowLAN != nil {
			cfg.AllowLAN = *req.AllowLAN
		}
		if req.Mode != nil {
			m := strings.ToLower(strings.TrimSpace(*req.Mode))
			if m != "rule" && m != "global" && m != "direct" {
				return fmt.Errorf("mode must be rule, global, or direct")
			}
			cfg.Mode = m
		}
		if req.LogLevel != nil {
			lv := strings.ToLower(strings.TrimSpace(*req.LogLevel))
			switch lv {
			case "debug", "info", "warning", "error", "silent":
				cfg.LogLevel = lv
			default:
				return fmt.Errorf("invalid log_level %q", lv)
			}
		}
		if req.IPv6 != nil {
			cfg.IPv6 = *req.IPv6
		}
		if req.SysProxyBypass != nil {
			cleaned := make([]string, 0, len(*req.SysProxyBypass))
			for _, item := range *req.SysProxyBypass {
				item = strings.TrimSpace(item)
				if item != "" {
					cleaned = append(cleaned, item)
				}
			}
			if len(cleaned) > 0 {
				cfg.SysProxyBypass = cleaned
			}
		}
		if req.TunStack != nil {
			st := strings.ToLower(strings.TrimSpace(*req.TunStack))
			if st != "mixed" && st != "gvisor" && st != "system" {
				return fmt.Errorf("tun_stack must be mixed, gvisor, or system")
			}
			cfg.TunStack = st
		}
		if req.TunStrictRoute != nil {
			cfg.TunStrictRoute = *req.TunStrictRoute
		}
		if req.TunExcludeRoutes != nil {
			cleaned := make([]string, 0, len(*req.TunExcludeRoutes))
			for _, item := range *req.TunExcludeRoutes {
				item = strings.TrimSpace(item)
				if item != "" {
					cleaned = append(cleaned, item)
				}
			}
			cfg.TunExcludeRoutes = cleaned
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := s.engine.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// If OS system proxy is currently enabled and port/bypass changed, update OS proxy automatically.
	if sp, _ := sysproxy.Status(); sp.Enabled && (updated.MixedPort != prev.MixedPort || req.SysProxyBypass != nil) {
		if err := sysproxy.Enable("127.0.0.1", s.effectiveSysProxyPort(updated), updated.SysProxyBypass); err != nil {
			writeError(w, http.StatusInternalServerError, "settings applied, but failed to update system proxy: "+err.Error())
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": redactSettings(updated)})
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := s.engine.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "engine": s.engine.Status()})
}

func (s *Server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st := s.store.Get()
	writeJSON(w, http.StatusOK, map[string]any{
		"active_profile_id":   st.ActiveProfileID,
		"enabled_profile_ids": core.EffectiveEnabledProfileIDs(st),
		"profiles":            st.Profiles,
	})
}

func (s *Server) handleAddRemote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Name     string `json:"name"`
		URL      string `json:"url"`
		Activate bool   `json:"activate"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	meta, err := s.profiles.AddRemote(r.Context(), req.Name, req.URL, req.Activate)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": meta})
}

func (s *Server) handleAddLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Name     string `json:"name"`
		Content  string `json:"content"`
		Activate bool   `json:"activate"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	meta, err := s.profiles.AddLocal(req.Name, []byte(req.Content), req.Activate)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": meta})
}

func (s *Server) handleProfileAction(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/profiles/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]

	if len(parts) == 1 && (r.Method == http.MethodPut || r.Method == http.MethodPatch) {
		var req struct {
			Name   string `json:"name"`
			Prefix string `json:"prefix"`
			URL    string `json:"url"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		meta, err := s.profiles.UpdateMeta(id, req.Name, req.Prefix, req.URL)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": meta})
		return
	}

	if len(parts) == 1 && r.Method == http.MethodDelete {
		if err := s.profiles.Delete(id); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	if len(parts) == 2 && r.Method == http.MethodPost {
		switch parts[1] {
		case "toggle":
			var req struct {
				Enabled bool `json:"enabled"`
			}
			if err := decodeJSON(r, &req); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			enabledIDs, primaryID, err := s.profiles.ToggleEnabled(id, req.Enabled)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":                  true,
				"active_profile_id":   primaryID,
				"enabled_profile_ids": enabledIDs,
			})
			return
		case "prefix":
			var req struct {
				Prefix string `json:"prefix"`
			}
			if err := decodeJSON(r, &req); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if err := s.profiles.SetPrefix(id, req.Prefix); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		case "activate":
			if err := s.profiles.Activate(id); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			st := s.store.Get()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":                  true,
				"active_profile_id":   st.ActiveProfileID,
				"enabled_profile_ids": core.EffectiveEnabledProfileIDs(st),
			})
			return
		case "update":
			meta, err := s.profiles.UpdateRemote(r.Context(), id)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": meta})
			return
		}
	}

	writeError(w, http.StatusMethodNotAllowed, "unsupported profile action")
}

func (s *Server) handleImportVerge(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Dir string `json:"dir"`
	}
	_ = decodeJSON(r, &req)
	res, err := s.profiles.ImportFromVerge(req.Dir, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

func (s *Server) handleSysProxy(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		sp, err := sysproxy.Status()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, sp)
		return
	}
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
	st := s.store.Get()
	if req.Enabled {
		if err := sysproxy.Enable("127.0.0.1", s.effectiveSysProxyPort(st), st.SysProxyBypass); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		if err := sysproxy.Disable(); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	_, _ = s.store.Update(func(cfg *config.Settings) error {
		cfg.SysProxyEnabled = req.Enabled
		return nil
	})
	if s.onSysProxyChanged != nil {
		s.onSysProxyChanged(req.Enabled)
	}
	sp, _ := sysproxy.Status()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sysproxy": sp})
}

func (s *Server) handleTun(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		st := s.engine.Status()
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":    s.store.Get().TunEnabled,
			"active":     st.TunActive,
			"privileged": st.TunPrivileged,
			"build_tags": st.BuildTags,
			"hint":       core.TunPrivilegeHint(s.execPath),
		})
		return
	}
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
	if req.Enabled && !core.HasTunPrivilege() {
		writeError(w, http.StatusForbidden, core.TunPrivilegeHint(s.execPath))
		return
	}
	_, err := s.store.Update(func(cfg *config.Settings) error {
		cfg.TunEnabled = req.Enabled
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.engine.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "engine": s.engine.Status()})
}

func (s *Server) handleAutostart(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		as, err := autostart.Status()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, as)
		return
	}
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
	if req.Enabled {
		if err := autostart.Enable(s.execPath, s.store.DataDir()); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		if err := autostart.Disable(); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	as, _ := autostart.Status()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "autostart": as})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 20<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	return json.Unmarshal(body, dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}
