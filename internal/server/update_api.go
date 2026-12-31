package server

import (
	"net/http"
	"strings"
	"time"

	"ferry/internal/updater"
)

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st := s.store.Get()
	repo := strings.TrimSpace(r.URL.Query().Get("repo"))
	if repo == "" {
		repo = updater.DefaultRepo
	}
	res, err := updater.Check(r.Context(), s.version, repo, st.MixedPort)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		URL    string `json:"url"`
		SHA256 string `json:"sha256"`
		Repo   string `json:"repo"`
	}
	_ = decodeJSON(r, &req)

	st := s.store.Get()
	assetURL := strings.TrimSpace(req.URL)
	expectedHash := strings.TrimSpace(req.SHA256)

	if assetURL == "" {
		res, err := updater.Check(r.Context(), s.version, req.Repo, st.MixedPort)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		if res.DaemonAsset == nil || res.DaemonAsset.URL == "" {
			writeError(w, http.StatusNotFound, "当前 Release 中未找到适配本平台的内核更新包")
			return
		}
		assetURL = res.DaemonAsset.URL
		expectedHash = res.DaemonAsset.SHA256
	}

	if err := updater.ApplyDaemon(r.Context(), s.execPath, assetURL, expectedHash, st.MixedPort); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"restarting": true,
		"message":    "内核已校验替换，正在由系统守护进程免 sudo 自动重启...",
	})
	if fl, ok := w.(http.Flusher); ok {
		fl.Flush()
	}
	if s.onRestartRequested != nil {
		go func() {
			time.Sleep(250 * time.Millisecond)
			s.onRestartRequested()
		}()
	}
}

func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"restarting": true,
		"message":    "正在优雅重启后台内核（免 sudo，保持现有权限与系统代理）...",
	})
	if fl, ok := w.(http.Flusher); ok {
		fl.Flush()
	}
	if s.onRestartRequested != nil {
		go func() {
			time.Sleep(200 * time.Millisecond)
			s.onRestartRequested()
		}()
	}
}
