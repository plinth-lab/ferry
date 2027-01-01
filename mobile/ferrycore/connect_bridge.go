package ferrycore

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"ferry/internal/config"
	"ferry/internal/connect"
	"ferry/internal/mitm"
)

// ConnectEventListener receives live JSON events from the embedded LAN connect receiver
// (offer_added, offers_updated, file_added, file_deleted, device_updated, status_changed).
type ConnectEventListener interface {
	OnConnectEvent(eventJSON string)
}

var (
	connectMgr    *connect.Manager
	connectSubMu  sync.Mutex
	connectSubCh  chan connect.Event
	connectSubEnd chan struct{}
)

func initConnectManager(st *config.Store, mm *mitm.Manager) {
	if connectMgr != nil {
		connectMgr.Stop()
		connectMgr = nil
	}
	if cm, err := connect.NewManager(st, mm); err == nil {
		connectMgr = cm
	}
}

func requireConnectMgr() (*connect.Manager, error) {
	mu.Lock()
	cm := connectMgr
	mu.Unlock()
	if cm == nil {
		return nil, errors.New("connect manager not initialized")
	}
	return cm, nil
}

// SetConnectEventListener registers (or clears if nil) a real-time event listener for Android UI.
func SetConnectEventListener(cb ConnectEventListener) {
	cm, err := requireConnectMgr()
	if err != nil {
		return
	}

	connectSubMu.Lock()
	if connectSubEnd != nil {
		close(connectSubEnd)
		connectSubEnd = nil
	}
	if connectSubCh != nil {
		cm.Unsubscribe(connectSubCh)
		connectSubCh = nil
	}
	if cb == nil {
		connectSubMu.Unlock()
		return
	}
	ch := cm.Subscribe()
	done := make(chan struct{})
	connectSubCh = ch
	connectSubEnd = done
	connectSubMu.Unlock()

	go func() {
		for {
			select {
			case <-done:
				return
			case ev, ok := <-ch:
				if !ok {
					return
				}
				if raw, err := json.Marshal(ev); err == nil {
					cb.OnConnectEvent(string(raw))
				}
			}
		}
	}()
}

// ConfigureConnect updates embedded LAN receiver config and starts/stops HTTP + UDP discovery.
func ConfigureConnect(enabled bool, deviceName, visibility, receiveMode, saveDir string, port int32) (string, error) {
	mu.Lock()
	st := store
	cm := connectMgr
	mu.Unlock()
	if st == nil || cm == nil {
		return "", errors.New("ferrycore not initialized")
	}

	vis := strings.ToLower(strings.TrimSpace(visibility))
	switch vis {
	case "nearby", "groups", "hidden":
	case "public":
		vis = "nearby"
	case "private":
		vis = "groups"
	default:
		vis = "nearby"
	}

	rm := strings.ToLower(strings.TrimSpace(receiveMode))
	switch rm {
	case "confirm", "auto_trusted", "auto_all":
	default:
		rm = "confirm"
	}

	p := int(port)
	if p < 1024 || p > 65535 {
		p = config.DefaultConnectPort
	}

	_, err := st.Update(func(cfg *config.Settings) error {
		cfg.ConnectEnabled = enabled
		cfg.ConnectPort = p
		if dn := strings.TrimSpace(deviceName); dn != "" {
			cfg.ConnectDeviceName = dn
		}
		cfg.ConnectVisibility = vis
		cfg.ConnectReceiveMode = rm
		if sd := strings.TrimSpace(saveDir); sd != "" {
			cfg.ConnectSaveDir = sd
		}
		cfg.ConnectAutoClipboard = false
		return nil
	})
	if err != nil {
		return "", err
	}
	if err := cm.Sync(); err != nil {
		return "", err
	}
	if enabled {
		cm.ProbeNearbyPeers()
	}
	cm.BroadcastStatus()
	raw, err := json.Marshal(cm.Status())
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ConnectStatusJSON returns the current LAN connect receiver snapshot.
func ConnectStatusJSON() string {
	cm, err := requireConnectMgr()
	if err != nil {
		return "{}"
	}
	raw, err := json.Marshal(cm.Status())
	if err != nil {
		return "{}"
	}
	return string(raw)
}

// ConnectDiscoverJSON probes LAN UDP :19096 and returns visible nearby peers as JSON array.
func ConnectDiscoverJSON() (string, error) {
	cm, err := requireConnectMgr()
	if err != nil {
		return "[]", err
	}
	cm.ProbeNearbyPeers()
	time.Sleep(400 * time.Millisecond)
	raw, err := json.Marshal(cm.ListNearbyPeers())
	if err != nil {
		return "[]", err
	}
	return string(raw), nil
}

// ConnectPendingOffersJSON returns all active Phase-1 batch offers awaiting user approval.
func ConnectPendingOffersJSON() string {
	cm, err := requireConnectMgr()
	if err != nil {
		return "[]"
	}
	raw, err := json.Marshal(cm.ListPendingOffers())
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// ConnectAcceptOffer approves a pending Phase-1 batch offer (with optional AES-256 passcode).
func ConnectAcceptOffer(offerID, passcode string, trustDevice, trustGroup bool) error {
	cm, err := requireConnectMgr()
	if err != nil {
		return err
	}
	_, err = cm.AcceptOffer(strings.TrimSpace(offerID), strings.TrimSpace(passcode), trustDevice, trustGroup)
	return err
}

// ConnectRejectOffer rejects a pending Phase-1 batch offer so 0 bytes are transferred.
func ConnectRejectOffer(offerID string, ignoreSender bool) error {
	cm, err := requireConnectMgr()
	if err != nil {
		return err
	}
	return cm.RejectOffer(strings.TrimSpace(offerID), ignoreSender)
}

// ConnectFilesJSON returns locally received files (including StoredPath) newest-first.
func ConnectFilesJSON() string {
	cm, err := requireConnectMgr()
	if err != nil {
		return "[]"
	}
	raw, err := json.Marshal(cm.ListFiles())
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// ConnectDeleteFile removes a received file record (and optionally its disk file).
func ConnectDeleteFile(id string, removeDisk bool) error {
	cm, err := requireConnectMgr()
	if err != nil {
		return err
	}
	return cm.DeleteFile(strings.TrimSpace(id), removeDisk)
}

// ConnectRotatePIN rotates the 6-digit pairing PIN for this device and returns the new status JSON.
func ConnectRotatePIN() (string, error) {
	cm, err := requireConnectMgr()
	if err != nil {
		return "", err
	}
	cm.RotatePairing()
	raw, err := json.Marshal(cm.Status())
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ConnectSetDeviceAutoAccept toggles silent file reception for a paired device.
func ConnectSetDeviceAutoAccept(id string, autoAccept bool) error {
	cm, err := requireConnectMgr()
	if err != nil {
		return err
	}
	return cm.SetDeviceAutoAccept(strings.TrimSpace(id), autoAccept)
}

// ConnectRemoveDevice removes a paired device from this Android receiver.
func ConnectRemoveDevice(id string) error {
	cm, err := requireConnectMgr()
	if err != nil {
		return err
	}
	return cm.RemoveDevice(strings.TrimSpace(id))
}


// ConnectMessagesJSON returns unified group chat messages for a group (or all groups if empty).
func ConnectMessagesJSON(groupID string) string {
	cm, err := requireConnectMgr()
	if err != nil {
		return `{"messages":[]}`
	}
	raw, _ := json.Marshal(map[string]any{"messages": cm.ListMessages(groupID)})
	return string(raw)
}

// ConnectSendMessage appends a text/clipboard message to the local embedded connect group stream.
func ConnectSendMessage(groupID, text string, syncClipboard bool) (string, error) {
	cm, err := requireConnectMgr()
	if err != nil {
		return "", err
	}
	st := cm.Status()
	msg, err := cm.SendChatText(groupID, text, st.SelfID, st.DeviceName, syncClipboard, false)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(msg)
	return string(raw), nil
}

// ConnectClearMessages clears local chat history for a group.
func ConnectClearMessages(groupID string) error {
	cm, err := requireConnectMgr()
	if err != nil {
		return err
	}
	cm.ClearMessages(groupID)
	return nil
}

// ConnectCreateGroup creates a local group with name and note.
func ConnectCreateGroup(name, note string) (string, error) {
	cm, err := requireConnectMgr()
	if err != nil {
		return "", err
	}
	g, err := cm.CreateGroupWithNote(name, note)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(g)
	return string(raw), nil
}

// ConnectUpdateGroup updates group name, note and policy flags.
func ConnectUpdateGroup(id, name, note string, clipEnabled, autoAccept, allowConfigSync bool) (string, error) {
	cm, err := requireConnectMgr()
	if err != nil {
		return "", err
	}
	var nPtr, notePtr *string
	if strings.TrimSpace(name) != "" {
		n := strings.TrimSpace(name)
		nPtr = &n
	}
	notePtr = &note
	g, err := cm.UpdateGroupFull(id, nPtr, notePtr, &clipEnabled, nil, &autoAccept, &allowConfigSync, false)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(g)
	return string(raw), nil
}

// ConnectSetGroupMembers sets many-to-many member device IDs (JSON array string) for a group.
func ConnectSetGroupMembers(groupID, memberIDsJSON string) error {
	cm, err := requireConnectMgr()
	if err != nil {
		return err
	}
	var ids []string
	if err := json.Unmarshal([]byte(memberIDsJSON), &ids); err != nil {
		return err
	}
	_, err = cm.SetGroupMembers(groupID, ids)
	return err
}

// ConnectDeleteGroup deletes a custom group.
func ConnectDeleteGroup(id string) error {
	cm, err := requireConnectMgr()
	if err != nil {
		return err
	}
	return cm.DeleteGroup(id)
}


// ConnectQuickStateJSON returns Pinboards, pinned clips, and local quick history as JSON.
func ConnectQuickStateJSON() string {
	cm, err := requireConnectMgr()
	if err != nil {
		return `{"boards":[],"history":[],"pinned":[],"source_apps":[]}`
	}
	raw, _ := json.Marshal(cm.QuickPanelState())
	return string(raw)
}

// ConnectQuickImagePath resolves a local cached pinned image ID to an absolute file path on Android disk.
func ConnectQuickImagePath(imageID string) string {
	cm, err := requireConnectMgr()
	if err != nil {
		return ""
	}
	return cm.QuickImagePath(imageID)
}

// ConnectQuickCreateBoard creates a new colored Pinboard (8 Paste colors).
func ConnectQuickCreateBoard(name, color string) (string, error) {
	cm, err := requireConnectMgr()
	if err != nil {
		return "", err
	}
	b, err := cm.CreatePinboard(name, color)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(b)
	return string(raw), nil
}

// ConnectQuickUpdateBoard renames or recolors an existing Pinboard.
func ConnectQuickUpdateBoard(id, name, color string) (string, error) {
	cm, err := requireConnectMgr()
	if err != nil {
		return "", err
	}
	var nPtr, cPtr *string
	if n := strings.TrimSpace(name); n != "" {
		nPtr = &n
	}
	if c := strings.TrimSpace(color); c != "" {
		cPtr = &c
	}
	b, err := cm.UpdatePinboard(id, nPtr, cPtr, nil)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(b)
	return string(raw), nil
}

// ConnectQuickDeleteBoard removes a Pinboard and its pinned clips.
func ConnectQuickDeleteBoard(id string) error {
	cm, err := requireConnectMgr()
	if err != nil {
		return err
	}
	return cm.DeletePinboard(id)
}

// ConnectQuickAddSnippet adds a text/link snippet (with optional trigger keyword) directly into a Pinboard on Android.
func ConnectQuickAddSnippet(boardID, title, text, keyword string) (string, error) {
	cm, err := requireConnectMgr()
	if err != nil {
		return "", err
	}
	st := cm.Status()
	item, err := cm.IngestQuickClip(connect.IngestQuickClipReq{
		Title:        strings.TrimSpace(title),
		Text:         text,
		Keyword:      strings.TrimSpace(keyword),
		PinboardID:   strings.TrimSpace(boardID),
		SourceDevice: st.DeviceName,
	})
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(item)
	return string(raw), nil
}

// ConnectQuickUpdateItem updates a pinned clip's title, text, and optional trigger keyword.
func ConnectQuickUpdateItem(id, title, text, keyword string) (string, error) {
	cm, err := requireConnectMgr()
	if err != nil {
		return "", err
	}
	t := title
	body := text
	kw := keyword
	item, err := cm.UpdateQuickClip(id, &t, &body, &kw)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(item)
	return string(raw), nil
}

// ConnectQuickDeleteItem deletes a clip from Pinboards or history.
func ConnectQuickDeleteItem(id string) error {
	cm, err := requireConnectMgr()
	if err != nil {
		return err
	}
	return cm.DeleteQuickClip(id)
}

// ConnectQuickPinItem pins a history item into a Pinboard or moves a pinned clip to another Pinboard.
func ConnectQuickPinItem(itemID, boardID string) (string, error) {
	cm, err := requireConnectMgr()
	if err != nil {
		return "", err
	}
	item, err := cm.PinQuickClip(strings.TrimSpace(itemID), strings.TrimSpace(boardID))
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(item)
	return string(raw), nil
}
