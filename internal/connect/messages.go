package connect

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	maxChatMessages    = 200
	NearbyTempGroupID  = "nearby"
)

// MessageFileRef is a lightweight metadata reference inside a file chat card.
// The message stream only stores metadata (never duplicates file bytes).
type MessageFileRef struct {
	FileID       string `json:"file_id,omitempty"`
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	MimeType     string `json:"mime_type,omitempty"`
	LocalPath    string `json:"local_path,omitempty"`
	ExistsOnDisk bool   `json:"exists_on_disk"`
}

// MessageFileBatch describes a temporary file/batch transfer bubble in a group chat.
type MessageFileBatch struct {
	OfferID   string           `json:"offer_id,omitempty"`
	Encrypted bool             `json:"encrypted,omitempty"`
	Status    string           `json:"status"` // "pending" | "available" | "downloaded" | "expired" | "rejected"
	Direction string           `json:"direction,omitempty"`
	Files     []MessageFileRef `json:"files"`
}

// ChatMessage unifies clipboard entries, text messages, and temporary file cards into one group stream.
type ChatMessage struct {
	ID         string            `json:"id"`
	GroupID    string            `json:"group_id"`
	Kind       string            `json:"kind"` // "clipboard" | "text" | "file" | "image"
	SenderID   string            `json:"sender_id"`
	SenderName string            `json:"sender_name"`
	CreatedAt  int64             `json:"created_at"` // UnixMilli
	Text       string            `json:"text,omitempty"`
	ImageID    string            `json:"image_id,omitempty"`
	Width      int               `json:"width,omitempty"`
	Height     int               `json:"height,omitempty"`
	OCRText    string            `json:"ocr_text,omitempty"`
	FileBatch  *MessageFileBatch `json:"file_batch,omitempty"`
}

func computeGroupTag(groupKey, nonce string) string {
	if groupKey == "" || nonce == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(groupKey))
	mac.Write([]byte(nonce))
	return hex.EncodeToString(mac.Sum(nil)[:8])
}

func (m *Manager) appendMessageLocked(msg ChatMessage) ChatMessage {
	if msg.ID == "" {
		msg.ID = "msg-" + randomHex(5)
	}
	if msg.CreatedAt == 0 {
		msg.CreatedAt = time.Now().UnixMilli()
	}
	if msg.GroupID == "" {
		msg.GroupID = PersonalGroupID
	}
	m.messages = append([]ChatMessage{msg}, m.messages...)
	if len(m.messages) > maxChatMessages {
		m.messages = m.messages[:maxChatMessages]
	}
	m.saveStateLocked()
	return msg
}

func (m *Manager) appendFileMessageLocked(groupID, senderID, senderName, offerID, status, direction string, encrypted bool, refs []MessageFileRef) ChatMessage {
	if groupID == "" {
		groupID = NearbyTempGroupID
	}
	// Update existing offer message in place when offerID matches
	if offerID != "" {
		for i := range m.messages {
			if m.messages[i].FileBatch != nil && m.messages[i].FileBatch.OfferID == offerID {
				m.messages[i].FileBatch.Status = status
				if len(refs) > 0 {
					m.messages[i].FileBatch.Files = refs
				}
				m.saveStateLocked()
				return m.messages[i]
			}
		}
	}
	msg := ChatMessage{
		ID:         "msg-" + randomHex(5),
		GroupID:    groupID,
		Kind:       "file",
		SenderID:   senderID,
		SenderName: senderName,
		CreatedAt:  time.Now().UnixMilli(),
		FileBatch: &MessageFileBatch{
			OfferID:   offerID,
			Encrypted: encrypted,
			Status:    status,
			Direction: direction,
			Files:     refs,
		},
	}
	return m.appendMessageLocked(msg)
}

func (m *Manager) updateOfferMessageStatusLocked(offerID, status string) {
	if offerID == "" {
		return
	}
	for i := range m.messages {
		if m.messages[i].FileBatch != nil && m.messages[i].FileBatch.OfferID == offerID {
			m.messages[i].FileBatch.Status = status
			m.saveStateLocked()
			return
		}
	}
}

// ListMessages returns bounded group chat history (newest-first) with live disk existence checks for files.
func (m *Manager) ListMessages(groupID string) []ChatMessage {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]ChatMessage, 0, len(m.messages))
	for _, msg := range m.messages {
		if groupID != "" && msg.GroupID != groupID {
			continue
		}
		cp := msg
		if msg.FileBatch != nil {
			fb := *msg.FileBatch
			filesCopy := make([]MessageFileRef, len(fb.Files))
			for i, f := range fb.Files {
				fc := f
				if fc.LocalPath != "" {
					_, err := os.Stat(fc.LocalPath)
					fc.ExistsOnDisk = err == nil
				}
				filesCopy[i] = fc
			}
			fb.Files = filesCopy
			cp.FileBatch = &fb
		}
		out = append(out, cp)
	}
	return out
}

// SendChatText appends a text or clipboard message into a group chat stream.
// If syncClipboard is true and the group enables clipboard sharing, also updates clipboard stream & OS clipboard.
func (m *Manager) SendChatText(groupID, text, fromID, fromName string, syncClipboard bool, writeHostOS bool) (ChatMessage, error) {
	if strings.TrimSpace(groupID) == "" {
		groupID = PersonalGroupID
	}
	if len(text) == 0 {
		return ChatMessage{}, errors.New("消息内容为空")
	}
	if len(text) > maxClipboardBytes {
		return ChatMessage{}, errors.New("消息内容超过 512KB 限制")
	}

	m.mu.RLock()
	grp, ok := m.groups[groupID]
	clipEnabled := ok && grp.ClipboardEnabled
	m.mu.RUnlock()
	if !ok && groupID != NearbyTempGroupID {
		return ChatMessage{}, errors.New("目标分组不存在")
	}

	if syncClipboard && clipEnabled {
		item, err := m.PushClipboardToGroup(groupID, text, fromID, fromName, writeHostOS)
		if err != nil {
			return ChatMessage{}, err
		}
		m.mu.RLock()
		for _, msg := range m.messages {
			if msg.GroupID == groupID && msg.Text == item.Content && msg.Kind == "clipboard" {
				cp := msg
				m.mu.RUnlock()
				return cp, nil
			}
		}
		m.mu.RUnlock()
	}

	m.mu.Lock()
	msg := m.appendMessageLocked(ChatMessage{
		GroupID:    groupID,
		Kind:       "text",
		SenderID:   fromID,
		SenderName: fromName,
		Text:       text,
	})
	m.mu.Unlock()
	m.publish(Event{Type: "message_added", Payload: msg})
	return msg, nil
}

// ClearMessages clears chat history for one group (or all groups if groupID is empty).
func (m *Manager) ClearMessages(groupID string) {
	m.mu.Lock()
	if groupID == "" {
		m.messages = nil
	} else {
		kept := make([]ChatMessage, 0, len(m.messages))
		for _, msg := range m.messages {
			if msg.GroupID != groupID {
				kept = append(kept, msg)
			}
		}
		m.messages = kept
	}
	m.saveStateLocked()
	m.mu.Unlock()
	m.publish(Event{Type: "messages_cleared", Payload: map[string]string{"group_id": groupID}})
}

// handleMobileMessages serves LAN paired-device GET/POST /m/api/messages for unified group chat.
func (m *Manager) handleMobileMessages(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(r)
	if !ok {
		writeErrResp(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	switch r.Method {
	case http.MethodGet:
		gid := strings.TrimSpace(r.URL.Query().Get("group_id"))
		if gid == "" {
			gid = dev.GroupID
		}
		m.mu.RLock()
		allowed := m.deviceInGroupLocked(dev, gid)
		m.mu.RUnlock()
		if !allowed {
			writeErrResp(w, http.StatusForbidden, "不在该分组内")
			return
		}
		msgs := m.ListMessages(gid)
		// Strip local absolute disk paths before sending to remote peers
		for i := range msgs {
			if msgs[i].FileBatch != nil {
				for j := range msgs[i].FileBatch.Files {
					msgs[i].FileBatch.Files[j].LocalPath = ""
				}
			}
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"group_id": gid, "messages": msgs})
	case http.MethodPost:
		var req struct {
			GroupID       string `json:"group_id"`
			Text          string `json:"text"`
			SyncClipboard bool   `json:"sync_clipboard"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, maxClipboardBytes+4096)).Decode(&req); err != nil {
			writeErrResp(w, http.StatusBadRequest, "invalid json")
			return
		}
		gid := strings.TrimSpace(req.GroupID)
		if gid == "" {
			gid = dev.GroupID
		}
		m.mu.RLock()
		allowed := m.deviceInGroupLocked(dev, gid)
		m.mu.RUnlock()
		if !allowed {
			writeErrResp(w, http.StatusForbidden, "不在该分组内")
			return
		}
		msg, err := m.SendChatText(gid, req.Text, dev.ID, dev.Name, req.SyncClipboard, true)
		if err != nil {
			writeErrResp(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
	default:
		writeErrResp(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleMobileGroupsSync exposes the groups a paired device belongs to (including group_key for peer Mesh auto-discovery).
func (m *Manager) handleMobileGroupsSync(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(r)
	if !ok {
		writeErrResp(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if r.Method != http.MethodGet {
		writeErrResp(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	m.mu.RLock()
	var list []DeviceGroup
	for _, g := range m.groups {
		if m.deviceInGroupLocked(dev, g.ID) {
			cp := *g
			list = append(list, cp)
		}
	}
	m.mu.RUnlock()
	writeJSONResp(w, http.StatusOK, map[string]any{
		"ok":     true,
		"groups": list,
	})
}
