package ferrycore

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ferry/internal/config"
	"ferry/internal/connect"
)

type testListener struct {
	mu     sync.Mutex
	events []string
}

func (l *testListener) OnConnectEvent(ev string) {
	l.mu.Lock()
	l.events = append(l.events, ev)
	l.mu.Unlock()
}

func TestConnectBridgeEndToEndEncryptedOffer(t *testing.T) {
	dir := t.TempDir()
	saveDir := filepath.Join(dir, "received")
	if err := Init(dir, nil); err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer func() {
		_, _ = ConfigureConnect(false, "AndroidTest", "hidden", "confirm", saveDir, 19195)
		SetConnectEventListener(nil)
	}()

	lis := &testListener{}
	SetConnectEventListener(lis)

	// Start embedded receiver on high test port
	stJSON, err := ConfigureConnect(true, "测试安卓机", "nearby", "confirm", saveDir, 19195)
	if err != nil {
		t.Fatalf("ConfigureConnect: %v", err)
	}
	var st connect.Status
	if err := json.Unmarshal([]byte(stJSON), &st); err != nil {
		t.Fatalf("unmarshal status: %v", err)
	}
	if !st.Running || st.DeviceName != "测试安卓机" || st.Port != 19195 {
		t.Fatalf("unexpected bridge status: %+v", st)
	}

	// Simulate another Android phone sending an AES-256-GCM encrypted batch offer over localhost:19195
	txDir := t.TempDir()
	txStore, _ := config.OpenStore(txDir)
	txMgr, err := connect.NewManager(txStore, nil)
	if err != nil {
		t.Fatal(err)
	}

	payload := bytes.Repeat([]byte("Android-to-Android-AES256-"), 4000)
	passcode := "918273"

	go func() {
		for i := 0; i < 40; i++ {
			raw := ConnectPendingOffersJSON()
			var offers []connect.TransferOffer
			if json.Unmarshal([]byte(raw), &offers) == nil && len(offers) > 0 {
				if err := ConnectAcceptOffer(offers[0].ID, passcode, false, false); err != nil {
					t.Errorf("ConnectAcceptOffer: %v", err)
				}
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
	}()

	err = txMgr.SendBatchToPeer("127.0.0.1", 19195, "", []connect.OutboundFile{
		{Name: "demo_app.apk", Size: int64(len(payload)), Reader: bytes.NewReader(payload)},
	}, true, passcode)
	if err != nil {
		t.Fatalf("SendBatchToPeer to ferrycore receiver failed: %v", err)
	}

	var files []connect.TransferFile
	if err := json.Unmarshal([]byte(ConnectFilesJSON()), &files); err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "demo_app.apk" || !files[0].Encrypted {
		t.Fatalf("unexpected received files: %+v", files)
	}
	got, err := os.ReadFile(files[0].StoredPath)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("decrypted file mismatch: err=%v len=%d", err, len(got))
	}

	lis.mu.Lock()
	evCnt := len(lis.events)
	lis.mu.Unlock()
	if evCnt == 0 {
		t.Fatalf("expected live ConnectEventListener callbacks, got 0")
	}
}

func TestConnectBridgePinboardsCRUD(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, nil); err != nil {
		t.Fatalf("Init: %v", err)
	}
	b1JSON, err := ConnectQuickCreateBoard("工作常用", "blue")
	if err != nil {
		t.Fatalf("CreateBoard: %v", err)
	}
	var b1 connect.Pinboard
	if err := json.Unmarshal([]byte(b1JSON), &b1); err != nil || b1.ID == "" {
		t.Fatalf("bad board1: %s err=%v", b1JSON, err)
	}
	b2JSON, err := ConnectQuickCreateBoard("代码片段", "purple")
	if err != nil {
		t.Fatalf("CreateBoard2: %v", err)
	}
	var b2 connect.Pinboard
	_ = json.Unmarshal([]byte(b2JSON), &b2)

	itJSON, err := ConnectQuickAddSnippet(b1.ID, "部署命令", "make deploy-prod", ";dep")
	if err != nil {
		t.Fatalf("AddSnippet: %v", err)
	}
	var it connect.QuickClipItem
	if err := json.Unmarshal([]byte(itJSON), &it); err != nil || it.PinboardID != b1.ID {
		t.Fatalf("bad snippet: %s err=%v", itJSON, err)
	}

	updJSON, err := ConnectQuickUpdateItem(it.ID, "生产发布", "make deploy-prod --force", ";prod")
	if err != nil {
		t.Fatalf("UpdateItem: %v", err)
	}
	var upd connect.QuickClipItem
	_ = json.Unmarshal([]byte(updJSON), &upd)
	if upd.Title != "生产发布" || upd.Text != "make deploy-prod --force" || upd.Keyword != ";prod" {
		t.Fatalf("unexpected updated item: %+v", upd)
	}

	movedJSON, err := ConnectQuickPinItem(it.ID, b2.ID)
	if err != nil {
		t.Fatalf("PinItem move: %v", err)
	}
	var moved connect.QuickClipItem
	_ = json.Unmarshal([]byte(movedJSON), &moved)
	if moved.PinboardID != b2.ID {
		t.Fatalf("expected moved to %s, got %+v", b2.ID, moved)
	}

	stateRaw := ConnectQuickStateJSON()
	if bytes.Contains([]byte(stateRaw), []byte("ocr_text")) {
		t.Fatalf("unexpected ocr_text in state JSON: %s", stateRaw)
	}
	if err := ConnectQuickDeleteItem(moved.ID); err != nil {
		t.Fatalf("DeleteItem: %v", err)
	}
	if err := ConnectQuickDeleteBoard(b1.ID); err != nil {
		t.Fatalf("DeleteBoard: %v", err)
	}
}
