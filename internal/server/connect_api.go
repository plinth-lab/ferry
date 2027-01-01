package server

import (
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ferry/internal/config"
	"ferry/internal/connect"
)

func (s *Server) handleConnectStatus(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.connect.Status())
}

func (s *Server) handleConnectConfig(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Enabled       *bool   `json:"enabled"`
		Port          *int    `json:"port"`
		DeviceName    *string `json:"device_name"`
		Visibility    *string `json:"visibility"`
		ReceiveMode   *string `json:"receive_mode"`
		AutoClipboard *bool   `json:"auto_clipboard"`
		SaveDir       *string `json:"save_dir"`
		RotatePairing bool    `json:"rotate_pairing"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.RotatePairing {
		s.connect.RotatePairing()
	}

	_, err := s.store.Update(func(cfg *config.Settings) error {
		if req.Enabled != nil {
			cfg.ConnectEnabled = *req.Enabled
		}
		if req.Port != nil {
			if *req.Port < 1024 || *req.Port > 65535 {
				return fmt.Errorf("端口必须在 1024 - 65535 之间")
			}
			cfg.ConnectPort = *req.Port
		}
		if req.DeviceName != nil {
			cfg.ConnectDeviceName = strings.TrimSpace(*req.DeviceName)
		}
		if req.Visibility != nil {
			v := strings.ToLower(strings.TrimSpace(*req.Visibility))
			switch v {
			case "nearby", "groups", "hidden":
				cfg.ConnectVisibility = v
			case "public":
				cfg.ConnectVisibility = "nearby"
			case "private":
				cfg.ConnectVisibility = "groups"
			default:
				cfg.ConnectVisibility = "nearby"
			}
		}
		if req.ReceiveMode != nil {
			rm := strings.ToLower(strings.TrimSpace(*req.ReceiveMode))
			switch rm {
			case "confirm", "auto_trusted", "auto_all":
				cfg.ConnectReceiveMode = rm
			default:
				cfg.ConnectReceiveMode = "confirm"
			}
		}
		if req.AutoClipboard != nil {
			cfg.ConnectAutoClipboard = *req.AutoClipboard
		}
		if req.SaveDir != nil {
			cfg.ConnectSaveDir = strings.TrimSpace(*req.SaveDir)
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.connect.Sync(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.connect.ProbeNearbyPeers()
	s.connect.BroadcastStatus()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "connect": s.connect.Status()})
}

func (s *Server) handleConnectQR(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	st := s.connect.Status()
	ip := strings.TrimSpace(r.URL.Query().Get("ip"))
	groupID := strings.TrimSpace(r.URL.Query().Get("group_id"))
	token := st.PairToken
	if groupID != "" {
		for _, g := range st.Groups {
			if g.ID == groupID {
				token = g.InviteToken
				break
			}
		}
	}
	hostIP := ip
	if hostIP == "" && len(st.LANIPs) > 0 {
		hostIP = st.LANIPs[0]
	}
	if hostIP == "" {
		hostIP = "127.0.0.1"
	}
	pairURL := fmt.Sprintf("http:"+"//%s:%d/pair?token=%s", hostIP, st.Port, token)
	svg, err := connect.RenderQRSVG(pairURL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(svg)
}

func (s *Server) handleConnectGroups(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"groups": s.connect.Status().Groups})
	case http.MethodPost:
		var req struct {
			Name string `json:"name"`
			Note string `json:"note"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		g, err := s.connect.CreateGroupWithNote(req.Name, req.Note)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "group": g, "connect": s.connect.Status()})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleConnectGroupAction(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/connect/groups/"), "/")
	if id == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	switch r.Method {
	case http.MethodPost, http.MethodPatch:
		var req struct {
			Name             *string   `json:"name"`
			Note             *string   `json:"note"`
			ClipboardEnabled *bool     `json:"clipboard_enabled"`
			AutoClipboard    *bool     `json:"auto_clipboard"`
			AutoAcceptFiles  *bool     `json:"auto_accept_files"`
			AllowConfigSync  *bool     `json:"allow_config_sync"`
			MemberIDs        *[]string `json:"member_ids"`
			RotateCode       bool      `json:"rotate_code"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		g, err := s.connect.UpdateGroupFull(id, req.Name, req.Note, req.ClipboardEnabled, req.AutoClipboard, req.AutoAcceptFiles, req.AllowConfigSync, req.RotateCode)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.MemberIDs != nil {
			g, err = s.connect.SetGroupMembers(id, *req.MemberIDs)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "group": g, "connect": s.connect.Status()})
	case http.MethodDelete:
		if err := s.connect.DeleteGroup(id); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "connect": s.connect.Status()})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleConnectAuthorizePeer(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		IP       string `json:"ip"`
		Port     int    `json:"port"`
		PeerID   string `json:"peer_id"`
		Name     string `json:"name"`
		Platform string `json:"platform"`
		PIN      string `json:"pin"`
		GroupID  string `json:"group_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Port <= 0 {
		req.Port = config.DefaultConnectPort
	}
	dev, err := s.connect.AuthorizeNearbyPeer(req.IP, req.Port, req.PeerID, req.Name, req.Platform, req.PIN, req.GroupID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "device": dev, "connect": s.connect.Status()})
}

func (s *Server) handleConnectDevices(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/connect/devices"), "/")
	if rest == "" {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"devices": s.connect.Status().Devices})
		return
	}
	parts := strings.Split(rest, "/")
	id := parts[0]

	if len(parts) == 1 && r.Method == http.MethodDelete {
		if err := s.connect.RemoveDevice(id); err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "connect": s.connect.Status()})
		return
	}
	if len(parts) == 2 && parts[1] == "auto-accept" && r.Method == http.MethodPost {
		var req struct {
			AutoAccept bool `json:"auto_accept"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.connect.SetDeviceAutoAccept(id, req.AutoAccept); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "connect": s.connect.Status()})
		return
	}
	if len(parts) == 2 && parts[1] == "move-group" && r.Method == http.MethodPost {
		var req struct {
			GroupID string `json:"group_id"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.connect.MoveDeviceToGroup(id, req.GroupID); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "connect": s.connect.Status()})
		return
	}
	if len(parts) == 2 && parts[1] == "rename" && r.Method == http.MethodPost {
		var req struct {
			Name string `json:"name"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.connect.RenameDevice(id, req.Name); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "connect": s.connect.Status()})
		return
	}
	writeError(w, http.StatusMethodNotAllowed, "unsupported device action")
}

func (s *Server) handleConnectClipboard(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	groupID := strings.TrimSpace(r.URL.Query().Get("group_id"))
	switch r.Method {
	case http.MethodGet:
		cur, _ := s.connect.ReadHostClipboard()
		writeJSON(w, http.StatusOK, map[string]any{
			"host_clipboard": cur,
			"items":          s.connect.ListClipboardByGroup(groupID),
		})
	case http.MethodPost:
		var req struct {
			GroupID     string `json:"group_id"`
			Content     string `json:"content"`
			FromHostOS  bool   `json:"from_host_os"`
			WriteHostOS bool   `json:"write_host_os"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		gid := strings.TrimSpace(req.GroupID)
		if gid == "" {
			gid = connect.PersonalGroupID
		}
		content := req.Content
		if req.FromHostOS && content == "" {
			cur, err := s.connect.ReadHostClipboard()
			if err != nil {
				writeError(w, http.StatusInternalServerError, "读取本机剪切板失败: "+err.Error())
				return
			}
			content = cur
		}
		hostName := s.connect.Status().DeviceName
		fromID := "host"
		if req.WriteHostOS && !req.FromHostOS {
			fromID = "host_copy_only"
		}
		item, err := s.connect.PushClipboardToGroup(gid, content, fromID, hostName, req.WriteHostOS)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item})
	case http.MethodDelete:
		s.connect.ClearClipboardGroup(groupID)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleConnectFiles(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"save_dir": s.connect.Status().SaveDir,
			"files":    s.connect.ListFiles(),
		})
	case http.MethodPost:
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "解析上传文件失败: "+err.Error())
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "缺少 file 字段")
			return
		}
		defer file.Close()
		hostName := s.connect.Status().DeviceName
		saved, err := s.connect.SaveUploadedFile(hdr.Filename, hdr.Header.Get("Content-Type"), file, "host", hostName, "sent")
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "file": saved})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleConnectFileAction(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/connect/files/"), "/")
	if rest == "open-dir" && r.Method == http.MethodPost {
		if err := s.connect.OpenSaveDir(); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	if len(parts) == 1 && r.Method == http.MethodDelete {
		removeDisk := r.URL.Query().Get("disk") != "0"
		if err := s.connect.DeleteFile(id, removeDisk); err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if len(parts) == 2 && parts[1] == "download" && r.Method == http.MethodGet {
		f, ok := s.connect.GetFile(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
		http.ServeFile(w, r, f.StoredPath)
		return
	}
	if len(parts) == 2 && parts[1] == "reveal" && r.Method == http.MethodPost {
		if err := s.connect.RevealFile(id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	writeError(w, http.StatusMethodNotAllowed, "unsupported file action")
}

func (s *Server) handleConnectEvents(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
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

	ch := s.connect.Subscribe()
	defer s.connect.Unsubscribe(ch)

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
			if raw, err := json.Marshal(ev); err == nil {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
				flusher.Flush()
			}
		}
	}
}

func (s *Server) handleConnectDiscover(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	s.connect.ProbeNearbyPeers()
	time.Sleep(350 * time.Millisecond)
	writeJSON(w, http.StatusOK, map[string]any{
		"nearby_peers": s.connect.ListNearbyPeers(),
	})
}

func (s *Server) handleConnectSendPeer(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "解析上传文件失败: "+err.Error())
		return
	}
	targetIP := strings.TrimSpace(r.FormValue("target_ip"))
	targetPort, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("target_port")))
	if targetPort <= 0 {
		targetPort = config.DefaultConnectPort
	}
	encrypted := r.FormValue("encrypted") == "true" || r.FormValue("encrypted") == "1"
	passcode := strings.TrimSpace(r.FormValue("passcode"))
	if encrypted && passcode == "" {
		passcode = connect.GeneratePasscode(6)
	}
	remoteToken := strings.TrimSpace(r.FormValue("remote_token"))

	fileHeaders := r.MultipartForm.File["files"]
	if len(fileHeaders) == 0 {
		fileHeaders = r.MultipartForm.File["file"]
	}
	if len(fileHeaders) == 0 {
		writeError(w, http.StatusBadRequest, "缺少文件字段")
		return
	}

	var closers []func()
	defer func() {
		for _, c := range closers {
			c()
		}
	}()

	outbound := make([]connect.OutboundFile, 0, len(fileHeaders))
	for _, hdr := range fileHeaders {
		f, err := hdr.Open()
		if err != nil {
			writeError(w, http.StatusBadRequest, "读取上传文件失败: "+err.Error())
			return
		}
		closers = append(closers, func() { _ = f.Close() })
		outbound = append(outbound, connect.OutboundFile{
			Name:     hdr.Filename,
			Size:     hdr.Size,
			MimeType: hdr.Header.Get("Content-Type"),
			Reader:   f,
		})
	}

	if err := s.connect.SendBatchToPeer(targetIP, targetPort, remoteToken, outbound, encrypted, passcode); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"count":     len(outbound),
		"encrypted": encrypted,
		"passcode":  passcode,
		"target_ip": targetIP,
	})
}

func (s *Server) handleConnectOffers(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pending_offers":    s.connect.ListPendingOffers(),
		"pending_transfers": s.connect.ListPending(),
	})
}

func (s *Server) handleConnectOfferAction(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/connect/offers/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	id, action := parts[0], parts[1]
	switch action {
	case "accept":
		var req struct {
			Passcode    string `json:"passcode"`
			TrustDevice bool   `json:"trust_device"`
			TrustGroup  bool   `json:"trust_group"`
		}
		_ = decodeJSON(r, &req)
		of, err := s.connect.AcceptOffer(id, req.Passcode, req.TrustDevice, req.TrustGroup)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "offer": of, "status": s.connect.Status()})
	case "reject":
		var req struct {
			IgnoreSender bool `json:"ignore_sender"`
		}
		_ = decodeJSON(r, &req)
		if err := s.connect.RejectOffer(id, req.IgnoreSender); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": s.connect.Status()})
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) handleConnectPending(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pending_offers":    s.connect.ListPendingOffers(),
		"pending_transfers": s.connect.ListPending(),
	})
}

func (s *Server) handleConnectPendingAction(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/connect/pending/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	id, action := parts[0], parts[1]
	switch action {
	case "accept":
		var req struct {
			TrustDevice bool `json:"trust_device"`
		}
		_ = decodeJSON(r, &req)
		saved, err := s.connect.AcceptPending(id, req.TrustDevice)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "file": saved, "status": s.connect.Status()})
	case "reject":
		if err := s.connect.RejectPending(id); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": s.connect.Status()})
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}


func (s *Server) handleConnectMessages(w http.ResponseWriter, r *http.Request) {
	if s.connect == nil {
		writeError(w, http.StatusServiceUnavailable, "connect manager unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		gid := strings.TrimSpace(r.URL.Query().Get("group_id"))
		writeJSON(w, http.StatusOK, map[string]any{"messages": s.connect.ListMessages(gid)})
	case http.MethodPost:
		var req struct {
			GroupID       string `json:"group_id"`
			Text          string `json:"text"`
			SyncClipboard bool   `json:"sync_clipboard"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		msg, err := s.connect.SendChatText(req.GroupID, req.Text, "host", s.connect.Status().DeviceName, req.SyncClipboard, req.SyncClipboard)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
	case http.MethodDelete:
		gid := strings.TrimSpace(r.URL.Query().Get("group_id"))
		s.connect.ClearMessages(gid)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
