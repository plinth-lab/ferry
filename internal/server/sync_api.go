package server

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"ferry/internal/config"
)

func (s *Server) handleSyncStatus(w http.ResponseWriter, r *http.Request) {
	if s.syncMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "sync manager unavailable")
		return
	}
	writeJSON(w, http.StatusOK, s.syncMgr.Status())
}

func (s *Server) handleSyncConfig(w http.ResponseWriter, r *http.Request) {
	if s.syncMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "sync manager unavailable")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, s.syncMgr.Status().Config)
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var cfg config.SyncConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	saved, err := s.syncMgr.UpdateConfig(cfg)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleSyncTest(w http.ResponseWriter, r *http.Request) {
	if s.syncMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "sync manager unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := s.syncMgr.TestConnection(ctx); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSyncNow(w http.ResponseWriter, r *http.Request) {
	if s.syncMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "sync manager unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	summary, err := s.syncMgr.SyncNow(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary": summary,
		"status":  s.syncMgr.Status(),
	})
}

func (s *Server) handleSyncSources(w http.ResponseWriter, r *http.Request) {
	if s.syncMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "sync manager unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	sources, err := s.syncMgr.ListSources(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources})
}

func (s *Server) handleSyncPreview(w http.ResponseWriter, r *http.Request) {
	if s.syncMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "sync manager unavailable")
		return
	}
	sourceID := r.URL.Query().Get("source_id")
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	prev, err := s.syncMgr.PreviewPull(ctx, sourceID)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, prev)
}

func (s *Server) handleSyncPull(w http.ResponseWriter, r *http.Request) {
	if s.syncMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "sync manager unavailable")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		SourceID string `json:"source_id"`
		Strategy string `json:"strategy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	summary, err := s.syncMgr.PullApply(ctx, req.SourceID, req.Strategy)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"summary": summary, "status": s.syncMgr.Status()})
}

func (s *Server) handleSyncRestore(w http.ResponseWriter, r *http.Request) {
	if s.syncMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "sync manager unavailable")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := s.syncMgr.RestoreBackup(req.Name); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
