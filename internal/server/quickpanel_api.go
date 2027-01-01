package server

import (
	"net/http"
	"os"
	"strings"

	"ferry/internal/connect"
)

func (s *Server) handleQuickState(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.connect.QuickPanelState())
}

func (s *Server) handleQuickIngest(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req connect.IngestQuickClipReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	item, err := s.connect.IngestQuickClip(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item})
}

func (s *Server) handleQuickHistoryClear(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	if r.Method != http.MethodDelete && r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.connect.ClearQuickHistory()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleQuickItems(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/connect/quick/items/"), "/")
	if rest == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	parts := strings.Split(rest, "/")
	id := parts[0]

	if len(parts) == 2 && parts[1] == "bump" && r.Method == http.MethodPost {
		item, ok := s.connect.BumpQuickClip(id)
		if !ok {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item})
		return
	}

	if len(parts) == 2 && parts[1] == "pin" && r.Method == http.MethodPost {
		var req struct {
			BoardID string `json:"board_id"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		item, err := s.connect.PinQuickClip(id, req.BoardID)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item})
		return
	}

	switch r.Method {
	case http.MethodPatch, http.MethodPost:
		var req struct {
			Title   *string `json:"title"`
			Text    *string `json:"text"`
			OCRText *string `json:"ocr_text"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		item, err := s.connect.UpdateQuickClip(id, req.Title, req.Text, req.OCRText)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item})
	case http.MethodDelete:
		if err := s.connect.DeleteQuickClip(id); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleQuickBoards(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"boards": s.connect.QuickPanelState().Boards})
	case http.MethodPost:
		var req struct {
			Name  string `json:"name"`
			Color string `json:"color"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		b, err := s.connect.CreatePinboard(req.Name, req.Color)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": b})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleQuickBoardAction(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/connect/quick/boards/"), "/")
	if id == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	switch r.Method {
	case http.MethodPatch, http.MethodPost:
		var req struct {
			Name          *string `json:"name"`
			Color         *string `json:"color"`
			SharedGroupID *string `json:"shared_group_id"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		b, err := s.connect.UpdatePinboard(id, req.Name, req.Color, req.SharedGroupID)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": b})
	case http.MethodDelete:
		if err := s.connect.DeletePinboard(id); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleQuickImage(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/connect/quick/images/"), "/")
	var p, ct string
	if r.URL.Query().Get("thumb") == "1" {
		p, ct = s.connect.QuickThumbPath(id)
	} else {
		p = s.connect.QuickImagePath(id)
		ct = "image/png"
	}
	if p == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if _, err := os.Stat(p); err != nil {
		writeError(w, http.StatusNotFound, "image not found")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
	http.ServeFile(w, r, p)
}

func (s *Server) handleQuickHeartbeat(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	s.connect.TouchDesktopObserver()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleQuickAppIcon(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/connect/quick/icons/"), "/")
	p := s.connect.AppIconPath(id)
	if p == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if _, err := os.Stat(p); err != nil {
		writeError(w, http.StatusNotFound, "icon not found")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	http.ServeFile(w, r, p)
}


func (s *Server) handleQuickIgnoreHash(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.connect.MarkOwnClipboardText(req.Text)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
