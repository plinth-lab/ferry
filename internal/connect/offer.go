package connect

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ferry/internal/config"
)

const (
	OfferStatusPending   = "pending"
	OfferStatusAccepted  = "accepted"
	OfferStatusRejected  = "rejected"
	OfferStatusExpired   = "expired"
	OfferStatusCompleted = "completed"
	offerTTLSec          = 90
)

// OfferFileMeta describes a single file inside a batch transfer offer.
type OfferFileMeta struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	MimeType string `json:"mime_type,omitempty"`
}

// TransferOffer represents a Phase-1 handshake batch before any file bytes are transmitted.
type TransferOffer struct {
	ID             string          `json:"id"`
	Status         string          `json:"status"`
	Files          []OfferFileMeta `json:"files"`
	TotalSize      int64           `json:"total_size"`
	FromDeviceID   string          `json:"from_device_id"`
	FromDeviceName string          `json:"from_device_name"`
	FromPlatform   string          `json:"from_platform,omitempty"`
	FromIP         string          `json:"from_ip,omitempty"`
	FromGroupID    string          `json:"from_group_id,omitempty"`
	FromGroupName  string          `json:"from_group_name,omitempty"`
	InGroup        bool            `json:"in_group"`
	FirstContact   bool            `json:"first_contact"`
	Encrypted      bool            `json:"encrypted"`
	UploadedCount  int             `json:"uploaded_count"`
	CreatedAt      int64           `json:"created_at"`
	ExpiresAt      int64           `json:"expires_at"`

	uploadToken string
	decryptCode string
	waiters     []chan struct{}
}

// OutboundFile is a file staged by the sender for SendBatchToPeer.
type OutboundFile struct {
	Name     string
	Size     int64
	MimeType string
	Reader   io.Reader
}

// CreateOfferRequest is the JSON payload sent in Phase 1 (POST /m/api/offers).
type CreateOfferRequest struct {
	Files       []OfferFileMeta `json:"files"`
	SenderID    string          `json:"sender_id,omitempty"`
	SenderName  string          `json:"sender_name,omitempty"`
	Platform    string          `json:"platform,omitempty"`
	Encrypted   bool            `json:"encrypted,omitempty"`
}

func (m *Manager) shouldAutoAcceptOfferLocked(dev *Device, encrypted bool) bool {
	if encrypted {
		// Encrypted transfers ALWAYS require receiver to enter the passcode
		return false
	}
	mode := m.effectiveReceiveMode(m.store.Get())
	switch mode {
	case ReceiveModeAutoAll:
		return true
	case ReceiveModeAutoTrusted:
		if dev == nil {
			return false
		}
		if dev.AutoAccept {
			return true
		}
		if g := m.groups[dev.GroupID]; g != nil && g.AutoAcceptFiles {
			return true
		}
		return false
	default:
		return false
	}
}

func (m *Manager) senderKey(senderID, ip string) string {
	if strings.TrimSpace(senderID) != "" {
		return "id:" + strings.TrimSpace(senderID)
	}
	return "ip:" + strings.TrimSpace(ip)
}

func (m *Manager) pruneExpiredOffersLocked(now int64) {
	for id, of := range m.offers {
		if of.Status == OfferStatusPending && now > of.ExpiresAt {
			of.Status = OfferStatusExpired
			m.wakeOfferLocked(of)
		}
		// Garbage collect finished offers after 15 minutes
		if of.Status != OfferStatusPending && now-of.CreatedAt/1000 > 900 {
			delete(m.offers, id)
		}
	}
}

func (m *Manager) wakeOfferLocked(of *TransferOffer) {
	for _, ch := range of.waiters {
		close(ch)
	}
	of.waiters = nil
}

// ListPendingOffers returns all active pending Phase-1 batch offers awaiting confirmation.
func (m *Manager) ListPendingOffers() []TransferOffer {
	now := time.Now().Unix()
	m.mu.Lock()
	m.pruneExpiredOffersLocked(now)
	out := make([]TransferOffer, 0)
	for _, of := range m.offers {
		if of.Status == OfferStatusPending {
			cp := *of
			cp.waiters = nil
			out = append(out, cp)
		}
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

// CreateOffer registers a Phase-1 transfer batch without reading any file bytes yet.
func (m *Manager) CreateOffer(req CreateOfferRequest, dev *Device, clientIP string) (*TransferOffer, string, error) {
	if len(req.Files) == 0 {
		return nil, "", errors.New("文件列表不能为空")
	}
	if len(req.Files) > 100 {
		return nil, "", errors.New("单次最多同时发送 100 个文件")
	}
	st := m.store.Get()
	vis := m.effectiveVisibility(st)
	if dev == nil && vis == "hidden" {
		return nil, "", errors.New("对方已开启隐身模式，暂不接受陌生设备传输")
	}

	sKey := m.senderKey(req.SenderID, clientIP)
	now := time.Now().Unix()

	m.mu.Lock()
	m.pruneExpiredOffersLocked(now)
	if dev == nil {
		if until, ignored := m.ignoredPeers[sKey]; ignored && now < until {
			m.mu.Unlock()
			return nil, "", errors.New("对方已忽略你的本次会话传输请求")
		}
	}

	var totalSize int64
	cleanFiles := make([]OfferFileMeta, 0, len(req.Files))
	for i, f := range req.Files {
		name := sanitizeFileName(f.Name)
		if f.Size < 0 || f.Size > maxUploadFileBytes {
			m.mu.Unlock()
			return nil, "", fmt.Errorf("文件 %s 大小超出 1GB 限制", name)
		}
		fid := strings.TrimSpace(f.ID)
		if fid == "" {
			fid = fmt.Sprintf("f%d", i+1)
		}
		totalSize += f.Size
		cleanFiles = append(cleanFiles, OfferFileMeta{
			ID:       fid,
			Name:     name,
			Size:     f.Size,
			MimeType: f.MimeType,
		})
	}

	fromID := strings.TrimSpace(req.SenderID)
	fromName := strings.TrimSpace(req.SenderName)
	fromPlat := strings.TrimSpace(req.Platform)
	fromGroupID := ""
	fromGroupName := ""
	inGroup := false
	firstContact := false

	if dev != nil {
		fromID = dev.ID
		fromName = dev.Name
		fromPlat = dev.Platform
		fromGroupID = dev.GroupID
		if g := m.groups[dev.GroupID]; g != nil {
			fromGroupName = g.Name
		}
		inGroup = true
	} else {
		if fromID == "" {
			fromID = "stranger:" + clientIP
		}
		if fromName == "" {
			fromName = "附近设备 (" + clientIP + ")"
		}
		if !m.seenSenders[sKey] {
			firstContact = true
		}
	}

	of := &TransferOffer{
		ID:             "ofr-" + randomHex(5),
		Status:         OfferStatusPending,
		Files:          cleanFiles,
		TotalSize:      totalSize,
		FromDeviceID:   fromID,
		FromDeviceName: fromName,
		FromPlatform:   fromPlat,
		FromIP:         clientIP,
		FromGroupID:    fromGroupID,
		FromGroupName:  fromGroupName,
		InGroup:        inGroup,
		FirstContact:   firstContact,
		Encrypted:      req.Encrypted,
		CreatedAt:      time.Now().UnixMilli(),
		ExpiresAt:      now + offerTTLSec,
	}

	uploadToken := ""
	if m.shouldAutoAcceptOfferLocked(dev, req.Encrypted) {
		of.Status = OfferStatusAccepted
		of.uploadToken = randomHex(16)
		uploadToken = of.uploadToken
	}

	if m.offers == nil {
		m.offers = make(map[string]*TransferOffer)
	}
	m.offers[of.ID] = of
	cp := *of
	cp.waiters = nil
	m.mu.Unlock()

	if cp.Status == OfferStatusPending {
		m.publish(Event{Type: "offer_added", Payload: cp})
		m.publish(Event{Type: "offers_updated", Payload: m.ListPendingOffers()})
	}
	return &cp, uploadToken, nil
}

// WaitOfferStatus checks or long-polls an offer until it leaves "pending" or waitSec elapses.
func (m *Manager) WaitOfferStatus(offerID string, waitSec int) (*TransferOffer, string, error) {
	if waitSec < 0 {
		waitSec = 0
	}
	if waitSec > 30 {
		waitSec = 30
	}
	now := time.Now().Unix()

	m.mu.Lock()
	m.pruneExpiredOffersLocked(now)
	of, ok := m.offers[offerID]
	if !ok {
		m.mu.Unlock()
		return nil, "", errors.New("传输请求不存在或已过期")
	}
	if of.Status != OfferStatusPending || waitSec == 0 {
		cp := *of
		tok := of.uploadToken
		cp.waiters = nil
		m.mu.Unlock()
		return &cp, tok, nil
	}
	ch := make(chan struct{})
	of.waiters = append(of.waiters, ch)
	m.mu.Unlock()

	timer := time.NewTimer(time.Duration(waitSec) * time.Second)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
	}

	m.mu.Lock()
	m.pruneExpiredOffersLocked(time.Now().Unix())
	of, ok = m.offers[offerID]
	if !ok {
		m.mu.Unlock()
		return nil, "", errors.New("传输请求已过期")
	}
	cp := *of
	tok := of.uploadToken
	cp.waiters = nil
	m.mu.Unlock()
	return &cp, tok, nil
}

// AcceptOffer approves a pending batch offer and issues an upload token to the waiting sender.
func (m *Manager) AcceptOffer(offerID, passcode string, trustDevice, trustGroup bool) (*TransferOffer, error) {
	now := time.Now().Unix()
	m.mu.Lock()
	m.pruneExpiredOffersLocked(now)
	of, ok := m.offers[offerID]
	if !ok {
		m.mu.Unlock()
		return nil, errors.New("传输请求不存在或已过期")
	}
	if of.Status != OfferStatusPending {
		m.mu.Unlock()
		return nil, fmt.Errorf("传输请求当前状态为 %s，无法重复确认", of.Status)
	}
	if of.Encrypted && strings.TrimSpace(passcode) == "" {
		m.mu.Unlock()
		return nil, errors.New("该传输已加密，请输入发送方提供的提取码")
	}
	of.Status = OfferStatusAccepted
	of.uploadToken = randomHex(16)
	of.decryptCode = strings.TrimSpace(passcode)
	of.ExpiresAt = now + 300 // 5 min window to finish uploading bytes

	// Record seen sender
	if !of.InGroup {
		if m.seenSenders == nil {
			m.seenSenders = make(map[string]bool)
		}
		m.seenSenders[m.senderKey(of.FromDeviceID, of.FromIP)] = true
	}

	trustedUpdated := false
	if of.InGroup {
		if trustDevice {
			if dev, ok := m.devices[of.FromDeviceID]; ok {
				dev.AutoAccept = true
				trustedUpdated = true
			}
		}
		if trustGroup && of.FromGroupID != "" {
			if g, ok := m.groups[of.FromGroupID]; ok {
				g.AutoAcceptFiles = true
				trustedUpdated = true
			}
		}
		if trustedUpdated {
			m.saveStateLocked()
		}
	}
	m.wakeOfferLocked(of)
	cp := *of
	cp.waiters = nil
	m.mu.Unlock()

	if trustedUpdated && m.effectiveReceiveMode(m.store.Get()) == ReceiveModeConfirm {
		_, _ = m.store.Update(func(cfg *config.Settings) error {
			cfg.ConnectReceiveMode = ReceiveModeAutoTrusted
			return nil
		})
	}
	m.publish(Event{Type: "offers_updated", Payload: m.ListPendingOffers()})
	if trustedUpdated {
		m.BroadcastStatus()
	}
	return &cp, nil
}

// RejectOffer declines a pending batch offer so 0 bytes are ever transmitted.
func (m *Manager) RejectOffer(offerID string, ignoreSender bool) error {
	m.mu.Lock()
	of, ok := m.offers[offerID]
	if !ok {
		m.mu.Unlock()
		return errors.New("传输请求不存在")
	}
	of.Status = OfferStatusRejected
	if ignoreSender && !of.InGroup {
		if m.ignoredPeers == nil {
			m.ignoredPeers = make(map[string]int64)
		}
		// Ignore stranger for 8 hours (this session)
		m.ignoredPeers[m.senderKey(of.FromDeviceID, of.FromIP)] = time.Now().Unix() + 8*3600
	}
	m.wakeOfferLocked(of)
	m.mu.Unlock()
	m.publish(Event{Type: "offers_updated", Payload: m.ListPendingOffers()})
	return nil
}

// UploadOfferFile handles Phase-2 streaming upload for an accepted offer (with live AES-256-GCM decryption if encrypted).
func (m *Manager) UploadOfferFile(offerID, uploadToken, origName, mimeType string, body io.Reader) (TransferFile, error) {
	m.mu.RLock()
	of, ok := m.offers[offerID]
	if !ok {
		m.mu.RUnlock()
		return TransferFile{}, errors.New("传输会话不存在")
	}
	if of.Status != OfferStatusAccepted || of.uploadToken == "" || of.uploadToken != uploadToken {
		m.mu.RUnlock()
		return TransferFile{}, errors.New("传输未获授权或令牌无效")
	}
	encrypted := of.Encrypted
	decryptCode := of.decryptCode
	fromID := of.FromDeviceID
	fromName := of.FromDeviceName
	fromPublic := !of.InGroup
	m.mu.RUnlock()

	saveDir := m.effectiveSaveDir(m.store.Get())
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		return TransferFile{}, fmt.Errorf("创建保存目录失败: %w", err)
	}
	chownToOwner(saveDir, m.owner)

	safeName := sanitizeFileName(origName)
	dstPath := uniqueFilePath(saveDir, safeName)

	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return TransferFile{}, fmt.Errorf("创建文件失败: %w", err)
	}

	var written int64
	var writeErr error
	if encrypted {
		written, writeErr = DecryptStream(body, f, decryptCode, maxUploadFileBytes)
	} else {
		written, writeErr = io.Copy(f, io.LimitReader(body, maxUploadFileBytes+1))
		if writeErr == nil && written > maxUploadFileBytes {
			writeErr = errors.New("文件超过 1GB 大小限制")
		}
	}
	clErr := f.Close()
	if writeErr != nil || clErr != nil {
		_ = os.Remove(dstPath)
		if writeErr != nil {
			return TransferFile{}, writeErr
		}
		return TransferFile{}, clErr
	}
	chownToOwner(dstPath, m.owner)

	if mimeType == "" {
		mimeType = mime.TypeByExtension(filepath.Ext(safeName))
	}

	item := TransferFile{
		ID:             "file-" + randomHex(5),
		Name:           filepath.Base(dstPath),
		Size:           written,
		MimeType:       mimeType,
		StoredPath:     dstPath,
		FromDeviceID:   fromID,
		FromDeviceName: fromName,
		Direction:      "received",
		FromPublic:     fromPublic,
		Encrypted:      encrypted,
		CreatedAt:      time.Now().UnixMilli(),
	}

	m.mu.Lock()
	m.files = append([]TransferFile{item}, m.files...)
	msgGroup := of.FromGroupID
	if msgGroup == "" {
		msgGroup = NearbyTempGroupID
	}
	fileMsg := m.appendFileMessageLocked(
		msgGroup,
		of.FromDeviceID,
		of.FromDeviceName,
		of.ID,
		"downloaded",
		"received",
		of.Encrypted,
		[]MessageFileRef{{
			FileID:       item.ID,
			Name:         item.Name,
			Size:         item.Size,
			MimeType:     item.MimeType,
			LocalPath:    item.StoredPath,
			ExistsOnDisk: true,
		}},
	)
	_ = fileMsg
	if len(m.files) > 200 {
		m.files = m.files[:200]
	}
	if cur, ok := m.offers[offerID]; ok {
		cur.UploadedCount++
		if cur.UploadedCount >= len(cur.Files) {
			cur.Status = OfferStatusCompleted
		}
	}
	m.saveStateLocked()
	m.mu.Unlock()

	m.publish(Event{Type: "file_added", Payload: item.public()})
	return item, nil
}

// SendBatchToPeer executes the full 2-phase Offer -> Wait Accept -> (Optional Encrypt) Upload flow to a remote Ferry peer.
func (m *Manager) SendBatchToPeer(targetIP string, targetPort int, remoteToken string, files []OutboundFile, encrypted bool, passcode string) error {
	targetIP = strings.TrimSpace(targetIP)
	if targetIP == "" || targetPort <= 0 || targetPort > 65535 {
		return errors.New("目标设备地址无效")
	}
	if len(files) == 0 {
		return errors.New("未选择要发送的文件")
	}
	if encrypted && strings.TrimSpace(passcode) == "" {
		return errors.New("加密传输必须提供提取码")
	}

	st := m.store.Get()
	selfName := m.effectiveDeviceName(st)
	m.mu.RLock()
	selfID := m.selfID
	m.mu.RUnlock()

	metas := make([]OfferFileMeta, len(files))
	for i, f := range files {
		metas[i] = OfferFileMeta{
			ID:       fmt.Sprintf("f%d", i+1),
			Name:     f.Name,
			Size:     f.Size,
			MimeType: f.MimeType,
		}
	}

	// Phase 1: Create Offer
	offerReq := CreateOfferRequest{
		Files:      metas,
		SenderID:   selfID,
		SenderName: selfName,
		Platform:   currentPlatformLabel(),
		Encrypted:  encrypted,
	}
	reqBytes, _ := json.Marshal(offerReq)
	baseURL := fmt.Sprintf("http://%s:%d", targetIP, targetPort)

	cli := &http.Client{Timeout: 35 * time.Second}
	req, err := http.NewRequest(http.MethodPost, baseURL+"/m/api/offers", bytes.NewReader(reqBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if remoteToken != "" {
		req.Header.Set("X-Ferry-Device-Token", remoteToken)
	}
	resp, err := cli.Do(req)
	if err != nil {
		return fmt.Errorf("连接 %s 失败: %w", targetIP, err)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errObj struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &errObj)
		if errObj.Error != "" {
			return errors.New(errObj.Error)
		}
		return fmt.Errorf("发起传输请求失败 (HTTP %d)", resp.StatusCode)
	}

	var offerResp struct {
		OfferID     string `json:"offer_id"`
		Status      string `json:"status"`
		UploadToken string `json:"upload_token"`
	}
	if err := json.Unmarshal(raw, &offerResp); err != nil || offerResp.OfferID == "" {
		return errors.New("对方响应格式异常")
	}

	// Wait for receiver approval via long-polling (up to 90s)
	uploadToken := offerResp.UploadToken
	deadline := time.Now().Add(offerTTLSec * time.Second)
	for offerResp.Status == OfferStatusPending {
		if time.Now().After(deadline) {
			return errors.New("等待对方确认超时（90 秒）")
		}
		stReq, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/m/api/offers/%s/status?wait=25", baseURL, offerResp.OfferID), nil)
		if remoteToken != "" {
			stReq.Header.Set("X-Ferry-Device-Token", remoteToken)
		}
		stResp, err := cli.Do(stReq)
		if err != nil {
			return fmt.Errorf("查询确认状态失败: %w", err)
		}
		sRaw, _ := io.ReadAll(io.LimitReader(stResp.Body, 16*1024))
		stResp.Body.Close()
		var poll struct {
			Status      string `json:"status"`
			UploadToken string `json:"upload_token"`
			Error       string `json:"error"`
		}
		_ = json.Unmarshal(sRaw, &poll)
		if poll.Error != "" {
			return errors.New(poll.Error)
		}
		offerResp.Status = poll.Status
		uploadToken = poll.UploadToken
	}

	if offerResp.Status == OfferStatusRejected {
		return errors.New("对方拒绝接收")
	}
	if offerResp.Status != OfferStatusAccepted || uploadToken == "" {
		return fmt.Errorf("对方未确认接收 (%s)", offerResp.Status)
	}

	// Phase 2: Stream each file (encrypting on-the-fly if encrypted=true)
	upCli := &http.Client{Timeout: 10 * time.Minute}
	for _, f := range files {
		pr, pw := io.Pipe()
		mw := multipart.NewWriter(pw)
		go func(cur OutboundFile) {
			part, err := mw.CreateFormFile("file", cur.Name)
			if err != nil {
				_ = pw.CloseWithError(err)
				return
			}
			if encrypted {
				err = EncryptStream(cur.Reader, part, passcode)
			} else {
				_, err = io.Copy(part, cur.Reader)
			}
			if err != nil {
				_ = pw.CloseWithError(err)
				return
			}
			_ = pw.CloseWithError(mw.Close())
		}(f)

		upReq, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/m/api/offers/%s/upload", baseURL, offerResp.OfferID), pr)
		if err != nil {
			return err
		}
		upReq.Header.Set("Content-Type", mw.FormDataContentType())
		upReq.Header.Set("X-Ferry-Upload-Token", uploadToken)
		upResp, err := upCli.Do(upReq)
		if err != nil {
			return fmt.Errorf("上传 %s 失败: %w", f.Name, err)
		}
		uRaw, _ := io.ReadAll(io.LimitReader(upResp.Body, 16*1024))
		upResp.Body.Close()
		if upResp.StatusCode < 200 || upResp.StatusCode >= 300 {
			var errObj struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(uRaw, &errObj)
			if errObj.Error != "" {
				return fmt.Errorf("上传 %s 失败: %s", f.Name, errObj.Error)
			}
			return fmt.Errorf("上传 %s 失败 (HTTP %d)", f.Name, upResp.StatusCode)
		}
	}
	return nil
}
