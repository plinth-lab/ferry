package connect

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"ferry/internal/config"
)

func makeMultipart(t *testing.T, field, filename, content string, extra map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range extra {
		_ = mw.WriteField(k, v)
	}
	fw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(fw, content)
	_ = mw.Close()
	return &body, mw.FormDataContentType()
}

func TestEncryptDecryptStream(t *testing.T) {
	// Test multi-chunk (150 KiB), exact boundary (64 KiB), and empty payloads
	cases := [][]byte{
		{},
		bytes.Repeat([]byte("A"), 64*1024),
		bytes.Repeat([]byte("Ferry-LAN-AES256GCM-"), 8000),
	}
	for idx, plain := range cases {
		var enc bytes.Buffer
		if err := EncryptStream(bytes.NewReader(plain), &enc, "654321"); err != nil {
			t.Fatalf("case %d EncryptStream: %v", idx, err)
		}
		// Wrong passcode must fail
		var bad bytes.Buffer
		if _, err := DecryptStream(bytes.NewReader(enc.Bytes()), &bad, "000000", 10<<20); err == nil {
			t.Fatalf("case %d expected wrong passcode failure", idx)
		}
		// Correct passcode must match bit-for-bit
		var dec bytes.Buffer
		n, err := DecryptStream(bytes.NewReader(enc.Bytes()), &dec, "654321", 10<<20)
		if err != nil {
			t.Fatalf("case %d DecryptStream: %v", idx, err)
		}
		if n != int64(len(plain)) || !bytes.Equal(dec.Bytes(), plain) {
			t.Fatalf("case %d mismatch: got %d bytes want %d", idx, n, len(plain))
		}
	}
}

func TestGroupsClipboardIsolationAndPermissions(t *testing.T) {
	dir := t.TempDir()
	store, err := config.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(store, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := mgr.buildLANHandler()

	// Create collaboration group "测试组"
	qaGrp, err := mgr.CreateGroup("测试组")
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	if qaGrp.ClipboardEnabled || qaGrp.AutoClipboard || qaGrp.IsPersonal {
		t.Fatalf("unexpected default collab group flags: %+v", qaGrp)
	}

	// Non-personal group must NOT allow AutoClipboard
	tr := true
	if _, err := mgr.UpdateGroup(qaGrp.ID, nil, nil, &tr, nil, false); err == nil {
		t.Fatalf("expected error enabling AutoClipboard on collab group")
	}

	// Pair Device A into personal group and Device B into "测试组"
	st := mgr.Status()
	pairA, _ := json.Marshal(map[string]any{"pin": st.PairPIN, "name": "我的手机", "fingerprint": "fp-a"})
	reqA := httptest.NewRequest(http.MethodPost, "/m/api/pair", bytes.NewReader(pairA))
	recA := httptest.NewRecorder()
	h.ServeHTTP(recA, reqA)
	if recA.Code != http.StatusOK {
		t.Fatalf("pair A failed: %d %s", recA.Code, recA.Body.String())
	}
	var respA struct {
		DeviceToken string `json:"device_token"`
		GroupID     string `json:"group_id"`
	}
	_ = json.Unmarshal(recA.Body.Bytes(), &respA)
	if respA.GroupID != PersonalGroupID {
		t.Fatalf("expected personal group, got %s", respA.GroupID)
	}

	pairB, _ := json.Marshal(map[string]any{"pin": qaGrp.InviteCode, "name": "同事测试机", "fingerprint": "fp-b"})
	reqB := httptest.NewRequest(http.MethodPost, "/m/api/pair", bytes.NewReader(pairB))
	recB := httptest.NewRecorder()
	h.ServeHTTP(recB, reqB)
	if recB.Code != http.StatusOK {
		t.Fatalf("pair B failed: %d %s", recB.Code, recB.Body.String())
	}
	var respB struct {
		DeviceToken string `json:"device_token"`
		GroupID     string `json:"group_id"`
	}
	_ = json.Unmarshal(recB.Body.Bytes(), &respB)
	if respB.GroupID != qaGrp.ID {
		t.Fatalf("expected qa group %s, got %s", qaGrp.ID, respB.GroupID)
	}

	// /m/api/sync-bundle must succeed for personal group, and return 403 for collab group!
	syncB := httptest.NewRequest(http.MethodGet, "/m/api/sync-bundle", nil)
	syncB.Header.Set("X-Ferry-Device-Token", respB.DeviceToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, syncB)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("collab group must be blocked from sync-bundle (403), got %d", rec.Code)
	}

	// Clipboard is OFF by default for BOTH groups -> 403 on POST
	clipReq := httptest.NewRequest(http.MethodPost, "/m/api/clipboard", strings.NewReader(`{"content":"secret"}`))
	clipReq.Header.Set("X-Ferry-Device-Token", respA.DeviceToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, clipReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when personal clipboard is off, got %d", rec.Code)
	}

	// Enable clipboard on BOTH groups and verify strict cross-group isolation
	if _, err := mgr.UpdateGroup(PersonalGroupID, nil, &tr, nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.UpdateGroup(qaGrp.ID, nil, &tr, nil, nil, false); err != nil {
		t.Fatal(err)
	}

	// Push to personal & collab groups
	if _, err := mgr.PushClipboardToGroup(PersonalGroupID, "personal-password-123", "host", "Mac", false); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.PushClipboardToGroup(qaGrp.ID, "qa-test-url", "host", "Mac", false); err != nil {
		t.Fatal(err)
	}

	// Device B (测试组) must ONLY see "qa-test-url", NEVER "personal-password-123"
	getB := httptest.NewRequest(http.MethodGet, "/m/api/clipboard", nil)
	getB.Header.Set("X-Ferry-Device-Token", respB.DeviceToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, getB)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "qa-test-url") || strings.Contains(rec.Body.String(), "personal-password-123") {
		t.Fatalf("clipboard isolation violated: %s", rec.Body.String())
	}
}

func TestTwoPhaseBatchOfferAndEncryptedTransfer(t *testing.T) {
	// Receiver server
	dirRx := t.TempDir()
	storeRx, err := config.OpenStore(dirRx)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = storeRx.Update(func(cfg *config.Settings) error {
		cfg.ConnectSaveDir = dirRx + "/downloads"
		cfg.ConnectVisibility = "nearby"
		cfg.ConnectReceiveMode = ReceiveModeConfirm
		return nil
	})
	mgrRx, err := NewManager(storeRx, nil)
	if err != nil {
		t.Fatal(err)
	}
	srvRx := httptest.NewServer(mgrRx.buildLANHandler())
	defer srvRx.Close()

	u, _ := url.Parse(srvRx.URL)
	rxIP := u.Hostname()
	rxPort, _ := strconv.Atoi(u.Port())

	// Sender manager
	dirTx := t.TempDir()
	storeTx, _ := config.OpenStore(dirTx)
	mgrTx, _ := NewManager(storeTx, nil)

	// 1. Reject stranger batch offer -> 0 bytes transferred & ignoreSender blocks next offer
	of, tok, err := mgrRx.CreateOffer(CreateOfferRequest{
		Files:      []OfferFileMeta{{Name: "big.bin", Size: 500 << 20}},
		SenderID:   "stranger-spammer",
		SenderName: "陌生人",
	}, nil, "192.168.1.99")
	if err != nil || of.Status != OfferStatusPending || tok != "" || !of.FirstContact || of.InGroup {
		t.Fatalf("unexpected stranger offer: of=%+v tok=%q err=%v", of, tok, err)
	}
	if err := mgrRx.RejectOffer(of.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := mgrRx.CreateOffer(CreateOfferRequest{
		Files:    []OfferFileMeta{{Name: "spam2.bin", Size: 100}},
		SenderID: "stranger-spammer",
	}, nil, "192.168.1.99"); err == nil {
		t.Fatalf("expected ignored stranger to be blocked")
	}

	// 2. Hidden mode blocks unauthenticated stranger offer
	_, _ = storeRx.Update(func(cfg *config.Settings) error {
		cfg.ConnectVisibility = "hidden"
		return nil
	})
	if _, _, err := mgrRx.CreateOffer(CreateOfferRequest{
		Files:    []OfferFileMeta{{Name: "x.txt", Size: 10}},
		SenderID: "other-stranger",
	}, nil, "192.168.1.100"); err == nil {
		t.Fatalf("expected hidden mode to reject stranger")
	}
	_, _ = storeRx.Update(func(cfg *config.Settings) error {
		cfg.ConnectVisibility = "nearby"
		return nil
	})

	// 3. Full end-to-end 2-phase Encrypted Batch SendBatchToPeer (2 files, AES-256-GCM with passcode "882244")
	payload1 := bytes.Repeat([]byte("Encrypted-APK-Chunk-Data-"), 4000) // ~100 KB
	payload2 := []byte("hello encrypted batch #2")
	passcode := "882244"

	// Receiver auto-approves once the offer arrives (simulating user typing passcode in confirmation modal)
	go func() {
		for i := 0; i < 40; i++ {
			offers := mgrRx.ListPendingOffers()
			if len(offers) > 0 {
				if _, err := mgrRx.AcceptOffer(offers[0].ID, passcode, false, false); err != nil {
					t.Errorf("AcceptOffer failed: %v", err)
				}
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
	}()

	err = mgrTx.SendBatchToPeer(rxIP, rxPort, "", []OutboundFile{
		{Name: "release.apk", Size: int64(len(payload1)), Reader: bytes.NewReader(payload1)},
		{Name: "notes.txt", Size: int64(len(payload2)), Reader: bytes.NewReader(payload2)},
	}, true, passcode)
	if err != nil {
		t.Fatalf("SendBatchToPeer encrypted failed: %v", err)
	}

	files := mgrRx.ListFiles()
	if len(files) != 2 {
		t.Fatalf("expected 2 decrypted files on receiver, got %d", len(files))
	}
	for _, f := range files {
		if !f.Encrypted || !f.FromPublic {
			t.Fatalf("expected Encrypted=true & FromPublic=true, got %+v", f)
		}
		got, err := os.ReadFile(f.StoredPath)
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "release.apk" && !bytes.Equal(got, payload1) {
			t.Fatalf("decrypted release.apk mismatch")
		}
		if f.Name == "notes.txt" && !bytes.Equal(got, payload2) {
			t.Fatalf("decrypted notes.txt mismatch")
		}
	}
}


func TestManyToManyGroupsAndChatMessages(t *testing.T) {
	dir := t.TempDir()
	st, err := config.OpenStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	mgr, err := NewManager(st, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// Pair one friend device into personal group
	dev, err := mgr.PairDeviceWithMeta(mgr.Status().PairPIN, "", "vivo V2057A", "fp-vivo-1", "Android", 19095, "Ferry/Android", "192.168.31.133")
	if err != nil {
		t.Fatalf("PairDevice: %v", err)
	}

	// Create a second group with note
	gTest, err := mgr.CreateGroupWithNote("测试机群", "QA专用")
	if err != nil {
		t.Fatalf("CreateGroupWithNote: %v", err)
	}
	if gTest.Note != "QA专用" || len(gTest.GroupKey) < 32 || gTest.KeyVersion != 1 {
		t.Fatalf("unexpected group metadata: %+v", gTest)
	}

	// Add same device into second group (many-to-many)
	if err := mgr.AddDeviceToGroup(dev.ID, gTest.ID); err != nil {
		t.Fatalf("AddDeviceToGroup: %v", err)
	}
	stNow := mgr.Status()
	foundDev := false
	for _, d := range stNow.Devices {
		if d.ID == dev.ID {
			foundDev = true
			if len(d.GroupIDs) != 2 {
				t.Fatalf("expected device in 2 groups, got %v", d.GroupIDs)
			}
		}
	}
	if !foundDev {
		t.Fatalf("paired device not found in status")
	}

	// HMAC group tag check
	tag1 := computeGroupTag(gTest.GroupKey, "nonce123")
	if len(tag1) != 16 || tag1 != computeGroupTag(gTest.GroupKey, "nonce123") {
		t.Fatalf("unexpected HMAC tag: %q", tag1)
	}

	// Send chat message & clipboard message
	clipOn := true
	if _, err := mgr.UpdateGroup(PersonalGroupID, nil, &clipOn, nil, nil, false); err != nil {
		t.Fatalf("enable personal clipboard: %v", err)
	}
	if _, err := mgr.SendChatText(PersonalGroupID, "hello ferry chat", "host", "Mac", true, false); err != nil {
		t.Fatalf("SendChatText personal: %v", err)
	}
	if _, err := mgr.SendChatText(gTest.ID, "qa build ready", "host", "Mac", false, false); err != nil {
		t.Fatalf("SendChatText qa: %v", err)
	}
	pMsgs := mgr.ListMessages(PersonalGroupID)
	qMsgs := mgr.ListMessages(gTest.ID)
	if len(pMsgs) != 1 || pMsgs[0].Kind != "clipboard" {
		t.Fatalf("expected 1 clipboard message in personal group, got %+v", pMsgs)
	}
	if len(qMsgs) != 1 || qMsgs[0].Kind != "text" {
		t.Fatalf("expected 1 text message in qa group, got %+v", qMsgs)
	}

	// Removing member rotates GroupKey & increments KeyVersion
	if err := mgr.RemoveDeviceFromGroup(dev.ID, gTest.ID); err != nil {
		t.Fatalf("RemoveDeviceFromGroup: %v", err)
	}
	for _, g := range mgr.Status().Groups {
		if g.ID == gTest.ID {
			if g.KeyVersion != 2 || g.DeviceCount != 0 {
				t.Fatalf("expected key rotation v2 & 0 members, got %+v", g)
			}
		}
	}
}


func TestQuickPanelPinboardsAndIngest(t *testing.T) {
	dir := t.TempDir()
	store, err := config.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(store, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Create pinboard
	pb, err := mgr.CreatePinboard("命令行", "orange")
	if err != nil || pb.Name != "命令行" || pb.Color != "orange" {
		t.Fatalf("CreatePinboard failed: %+v, err=%v", pb, err)
	}

	// Ingest text & link & image
	c1, err := mgr.IngestQuickClip(IngestQuickClipReq{
		Text:      "https://github.com/plinth-lab/ferry",
		SourceApp: "Google Chrome",
	})
	if err != nil || c1.Kind != "link" {
		t.Fatalf("expected link kind, got %+v err=%v", c1, err)
	}

	// Minimal 1x1 PNG base64
	pngB64 := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	cImg, err := mgr.IngestQuickClip(IngestQuickClipReq{
		Kind:        "image",
		OCRText:     "订单号 20270101 ERROR",
		ImageBase64: pngB64,
		Width:       1,
		Height:      1,
		SourceApp:   "Google Chrome",
	})
	if err != nil || cImg.ImageID == "" || cImg.OCRText != "订单号 20270101 ERROR" {
		t.Fatalf("Ingest image failed: %+v err=%v", cImg, err)
	}

	// Pin link to pinboard & edit title
	pinned, err := mgr.PinQuickClip(c1.ID, pb.ID)
	if err != nil || pinned.PinboardID != pb.ID {
		t.Fatalf("PinQuickClip failed: %+v err=%v", pinned, err)
	}
	title := "Ferry Repo"
	upd, err := mgr.UpdateQuickClip(pinned.ID, &title, nil, nil)
	if err != nil || upd.Title != "Ferry Repo" {
		t.Fatalf("UpdateQuickClip failed: %+v err=%v", upd, err)
	}

	snap := mgr.QuickPanelState()
	if len(snap.Boards) != 1 || len(snap.History) != 2 || len(snap.Pinned) != 1 || len(snap.SourceApps) != 1 {
		t.Fatalf("unexpected snapshot: boards=%d hist=%d pinned=%d apps=%d", len(snap.Boards), len(snap.History), len(snap.Pinned), len(snap.SourceApps))
	}

	// Delete board cleans up pinned items
	if err := mgr.DeletePinboard(pb.ID); err != nil {
		t.Fatalf("DeletePinboard: %v", err)
	}
	if len(mgr.QuickPanelState().Pinned) != 0 {
		t.Fatalf("expected pinned items cleaned on board delete")
	}
}
