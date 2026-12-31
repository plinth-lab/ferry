package connect

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ferry/internal/config"
)

const (
	ReceiveModeConfirm     = "confirm"
	ReceiveModeAutoTrusted = "auto_trusted"
	ReceiveModeAutoAll     = "auto_all"
)

// PendingTransfer represents an incoming file awaiting explicit user confirmation before saving.
type PendingTransfer struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Size           int64  `json:"size"`
	MimeType       string `json:"mime_type,omitempty"`
	TempPath       string `json:"-"`
	FromDeviceID   string `json:"from_device_id"`
	FromDeviceName string `json:"from_device_name"`
	FromIP         string `json:"from_ip,omitempty"`
	FromPublic     bool   `json:"from_public,omitempty"`
	CreatedAt      int64  `json:"created_at"`
}

func (m *Manager) effectiveReceiveMode(st config.Settings) string {
	switch strings.ToLower(strings.TrimSpace(st.ConnectReceiveMode)) {
	case ReceiveModeAutoAll:
		return ReceiveModeAutoAll
	case ReceiveModeAutoTrusted:
		return ReceiveModeAutoTrusted
	default:
		return ReceiveModeConfirm
	}
}

func (m *Manager) shouldAutoAccept(dev *Device, fromPublic bool) bool {
	mode := m.effectiveReceiveMode(m.store.Get())
	switch mode {
	case ReceiveModeAutoAll:
		return true
	case ReceiveModeAutoTrusted:
		return !fromPublic && dev != nil && dev.AutoAccept
	default:
		return false
	}
}

func (m *Manager) pendingDir() string {
	return filepath.Join(m.stateDir, "pending")
}

func (m *Manager) cleanupPendingDir() {
	_ = os.RemoveAll(m.pendingDir())
}

// ListPending returns all incoming files waiting for user approval, newest first.
func (m *Manager) ListPending() []PendingTransfer {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]PendingTransfer, len(m.pending))
	copy(out, m.pending)
	return out
}

// SetDeviceAutoAccept updates whether a paired device is trusted for silent file reception.
func (m *Manager) SetDeviceAutoAccept(id string, autoAccept bool) error {
	m.mu.Lock()
	dev, ok := m.devices[id]
	if !ok {
		m.mu.Unlock()
		return errors.New("设备不存在")
	}
	dev.AutoAccept = autoAccept
	m.saveStateLocked()
	m.mu.Unlock()
	m.publish(Event{Type: "device_updated", Payload: m.Status()})
	return nil
}

// ReceiveIncomingFile applies the configured receive policy: either saves directly or queues for confirmation.
func (m *Manager) ReceiveIncomingFile(
	origName, mimeType string,
	body io.Reader,
	dev *Device,
	fromID, fromName, fromIP string,
	fromPublic bool,
) (*TransferFile, *PendingTransfer, error) {
	if m.shouldAutoAccept(dev, fromPublic) {
		saved, err := m.saveUploadedFileInternal(origName, mimeType, body, fromID, fromName, "received", fromPublic)
		if err != nil {
			return nil, nil, err
		}
		return &saved, nil, nil
	}

	pDir := m.pendingDir()
	if err := os.MkdirAll(pDir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("创建暂存目录失败: %w", err)
	}
	chownToOwner(pDir, m.owner)

	safeName := sanitizeFileName(origName)
	id := "pend-" + randomHex(5)
	tmpPath := filepath.Join(pDir, id+".part")

	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("暂存文件失败: %w", err)
	}
	n, cpErr := io.Copy(f, io.LimitReader(body, maxUploadFileBytes+1))
	clErr := f.Close()
	if cpErr != nil {
		_ = os.Remove(tmpPath)
		return nil, nil, fmt.Errorf("写入暂存文件失败: %w", cpErr)
	}
	if clErr != nil {
		_ = os.Remove(tmpPath)
		return nil, nil, clErr
	}
	if n > maxUploadFileBytes {
		_ = os.Remove(tmpPath)
		return nil, nil, errors.New("文件超过 1GB 大小限制")
	}
	chownToOwner(tmpPath, m.owner)

	if mimeType == "" {
		mimeType = mime.TypeByExtension(filepath.Ext(safeName))
	}

	pt := PendingTransfer{
		ID:             id,
		Name:           safeName,
		Size:           n,
		MimeType:       mimeType,
		TempPath:       tmpPath,
		FromDeviceID:   fromID,
		FromDeviceName: fromName,
		FromIP:         fromIP,
		FromPublic:     fromPublic,
		CreatedAt:      time.Now().UnixMilli(),
	}

	m.mu.Lock()
	m.pending = append([]PendingTransfer{pt}, m.pending...)
	if len(m.pending) > 50 {
		for _, old := range m.pending[50:] {
			_ = os.Remove(old.TempPath)
		}
		m.pending = m.pending[:50]
	}
	m.mu.Unlock()

	m.publish(Event{Type: "pending_added", Payload: pt})
	m.publish(Event{Type: "pending_updated", Payload: m.ListPending()})
	return nil, &pt, nil
}

// AcceptPending approves a queued file transfer and moves it into SaveDir.
// If trustDevice is true for a paired device, marks that device as AutoAccept and ensures auto_trusted mode.
func (m *Manager) AcceptPending(id string, trustDevice bool) (TransferFile, error) {
	m.mu.Lock()
	idx := -1
	var pt PendingTransfer
	for i, p := range m.pending {
		if p.ID == id {
			idx = i
			pt = p
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return TransferFile{}, errors.New("待确认记录不存在或已处理")
	}
	m.pending = append(m.pending[:idx], m.pending[idx+1:]...)
	m.mu.Unlock()

	saveDir := m.effectiveSaveDir(m.store.Get())
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		return TransferFile{}, fmt.Errorf("创建保存目录失败: %w", err)
	}
	chownToOwner(saveDir, m.owner)

	dstPath := uniqueFilePath(saveDir, sanitizeFileName(pt.Name))
	if err := moveFile(pt.TempPath, dstPath); err != nil {
		return TransferFile{}, fmt.Errorf("保存文件失败: %w", err)
	}
	_ = os.Chmod(dstPath, 0o644)
	chownToOwner(dstPath, m.owner)

	item := TransferFile{
		ID:             "file-" + randomHex(5),
		Name:           filepath.Base(dstPath),
		Size:           pt.Size,
		MimeType:       pt.MimeType,
		StoredPath:     dstPath,
		FromDeviceID:   pt.FromDeviceID,
		FromDeviceName: pt.FromDeviceName,
		Direction:      "received",
		FromPublic:     pt.FromPublic,
		CreatedAt:      time.Now().UnixMilli(),
	}

	trustedUpdated := false
	m.mu.Lock()
	m.files = append([]TransferFile{item}, m.files...)
	if len(m.files) > 200 {
		m.files = m.files[:200]
	}
	if trustDevice && !pt.FromPublic && pt.FromDeviceID != "" {
		if dev, ok := m.devices[pt.FromDeviceID]; ok {
			dev.AutoAccept = true
			trustedUpdated = true
		}
	}
	m.saveStateLocked()
	m.mu.Unlock()

	if trustedUpdated && m.effectiveReceiveMode(m.store.Get()) == ReceiveModeConfirm {
		_, _ = m.store.Update(func(cfg *config.Settings) error {
			cfg.ConnectReceiveMode = ReceiveModeAutoTrusted
			return nil
		})
	}

	m.publish(Event{Type: "file_added", Payload: item.public()})
	m.publish(Event{Type: "pending_updated", Payload: m.ListPending()})
	if trustedUpdated {
		m.publish(Event{Type: "device_updated", Payload: m.Status()})
	}
	return item, nil
}

// RejectPending declines a queued transfer and deletes its staged temp file.
func (m *Manager) RejectPending(id string) error {
	m.mu.Lock()
	idx := -1
	var pt PendingTransfer
	for i, p := range m.pending {
		if p.ID == id {
			idx = i
			pt = p
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return errors.New("待确认记录不存在或已处理")
	}
	m.pending = append(m.pending[:idx], m.pending[idx+1:]...)
	m.mu.Unlock()

	if pt.TempPath != "" {
		_ = os.Remove(pt.TempPath)
	}
	m.publish(Event{Type: "pending_updated", Payload: m.ListPending()})
	return nil
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	_ = os.Remove(src)
	return nil
}
