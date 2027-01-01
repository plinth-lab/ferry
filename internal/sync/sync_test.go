package sync

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"ferry/internal/config"
)

func TestEncryptDecryptRoundtrip(t *testing.T) {
	plain := []byte(`{"secret":"sub-url-12345","rules":42}`)
	enc, err := EncryptPayload(plain, "MyStrongPass#2026")
	if err != nil {
		t.Fatalf("EncryptPayload: %v", err)
	}
	if strings.Contains(string(enc), "sub-url-12345") {
		t.Fatalf("plaintext leaked into ciphertext")
	}
	got, err := DecryptPayload(enc, "MyStrongPass#2026")
	if err != nil {
		t.Fatalf("DecryptPayload: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("mismatch: got %q want %q", got, plain)
	}
	if _, err := DecryptPayload(enc, "WrongPass"); err == nil {
		t.Fatalf("expected error on wrong passphrase")
	}
}

func newMockWebDAV(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	objects := map[string][]byte{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "tester" || p != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/")
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			objects[key] = b
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			b, exists := objects[key]
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(b)
		case "PROPFIND":
			prefix := strings.TrimRight(key, "/")
			type respItem struct {
				Href string `xml:"href"`
			}
			type ms struct {
				XMLName   xml.Name   `xml:"multistatus"`
				Responses []respItem `xml:"response"`
			}
			seen := map[string]bool{}
			var res ms
			res.Responses = append(res.Responses, respItem{Href: "/" + prefix + "/"})
			for k := range objects {
				if prefix == "" || strings.HasPrefix(k, prefix+"/") {
					rest := strings.TrimPrefix(k, prefix+"/")
					first := strings.Split(rest, "/")[0]
					child := "/" + prefix + "/" + first
					if !seen[child] {
						seen[child] = true
						res.Responses = append(res.Responses, respItem{Href: child})
					}
				}
			}
			w.WriteHeader(207)
			_ = xml.NewEncoder(w).Encode(res)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
}

func newMockS3(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	objects := map[string][]byte{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKID/") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/mybucket")
		key := strings.TrimPrefix(path, "/")
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			objects[key] = b
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			if r.URL.Query().Get("list-type") == "2" {
				pref := r.URL.Query().Get("prefix")
				var keys []string
				for k := range objects {
					if pref == "" || strings.HasPrefix(k, pref) {
						keys = append(keys, k)
					}
				}
				sort.Strings(keys)
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "<ListBucketResult>")
				for _, k := range keys {
					_, _ = io.WriteString(w, "<Contents><Key>"+k+"</Key></Contents>")
				}
				_, _ = io.WriteString(w, "</ListBucketResult>")
				return
			}
			b, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(b)
		}
	}))
}

func seedProfile(t *testing.T, st *config.Store, id, name, yamlContent string, active bool) {
	t.Helper()
	file := id + ".yaml"
	if err := os.WriteFile(st.ProfilePath(file), []byte(yamlContent), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := st.Update(func(s *config.Settings) error {
		s.Profiles = append(s.Profiles, config.ProfileMeta{
			ID: id, Name: name, Type: "local", File: file, UpdatedAt: 100,
		})
		s.EnabledProfileIDs = append(s.EnabledProfileIDs, id)
		if active {
			s.ActiveProfileID = id
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestUnifiedAndIsolatedDualModeSync(t *testing.T) {
	dav := newMockWebDAV(t)
	defer dav.Close()

	// Device A (Mac, Unified mode)
	stA, err := config.OpenStore(filepath.Join(t.TempDir(), "mac"))
	if err != nil {
		t.Fatal(err)
	}
	seedProfile(t, stA, "p1", "MainSub", `proxies: []`, true)
	_, _ = stA.Update(func(s *config.Settings) error {
		s.CustomRoutes = []config.RouteRule{
			{ID: "r1", Enabled: true, Type: "DOMAIN-SUFFIX", Value: "openai.com", Target: "PROXY", Note: "AI"},
			{ID: "r2", Enabled: true, Type: "DOMAIN", Value: "old.example.com", Target: "DIRECT"},
		}
		return nil
	})
	mgrA := NewManager(stA, nil, "darwin")
	_, err = mgrA.UpdateConfig(config.SyncConfig{
		Enabled: true, Mode: "unified", Provider: "webdav",
		DeviceID: "dev-mac", DeviceName: "MacBook",
		Endpoint: dav.URL, Prefix: "ferry-sync",
		Username: "tester", Password: "secret", Passphrase: "e2ee-pass",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mgrA.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection WebDAV: %v", err)
	}
	if _, err := mgrA.SyncNow(context.Background()); err != nil {
		t.Fatalf("Mac SyncNow #1: %v", err)
	}

	// Device B (Phone, Unified mode) syncs from shared pool, adds r3, deletes r2
	stB, err := config.OpenStore(filepath.Join(t.TempDir(), "phone"))
	if err != nil {
		t.Fatal(err)
	}
	mgrB := NewManager(stB, nil, "android")
	_, _ = mgrB.UpdateConfig(config.SyncConfig{
		Enabled: true, Mode: "unified", Provider: "webdav",
		DeviceID: "dev-phone", DeviceName: "V2057A",
		Endpoint: dav.URL, Prefix: "ferry-sync",
		Username: "tester", Password: "secret", Passphrase: "e2ee-pass",
	})
	if _, err := mgrB.SyncNow(context.Background()); err != nil {
		t.Fatalf("Phone SyncNow #1: %v", err)
	}
	if len(stB.Get().CustomRoutes) != 2 {
		t.Fatalf("expected 2 synced routes on phone, got %d", len(stB.Get().CustomRoutes))
	}

	// Phone deletes r2 and adds r3; Mac concurrently adds r4 -> 3-way merge should yield {r1, r3, r4} (r2 stays deleted via Tombstone!)
	_, _ = stB.Update(func(s *config.Settings) error {
		s.CustomRoutes = []config.RouteRule{
			s.CustomRoutes[0],
			{ID: "r3", Enabled: true, Type: "DOMAIN", Value: "phone.test", Target: "PROXY"},
		}
		return nil
	})
	if _, err := mgrB.SyncNow(context.Background()); err != nil {
		t.Fatalf("Phone SyncNow #2: %v", err)
	}
	_, _ = stA.Update(func(s *config.Settings) error {
		s.CustomRoutes = append(s.CustomRoutes, config.RouteRule{
			ID: "r4", Enabled: true, Type: "DOMAIN", Value: "mac.test", Target: "DIRECT",
		})
		return nil
	})
	if _, err := mgrA.SyncNow(context.Background()); err != nil {
		t.Fatalf("Mac SyncNow #2: %v", err)
	}
	gotIDs := map[string]bool{}
	for _, r := range stA.Get().CustomRoutes {
		gotIDs[r.ID] = true
	}
	if !gotIDs["r1"] || !gotIDs["r3"] || !gotIDs["r4"] || gotIDs["r2"] {
		t.Fatalf("3-way merge with tombstone failed, got route IDs: %v", gotIDs)
	}

	// Device C (Test Phone, Isolated mode) has its own local rule r-iso -> SyncNow MUST NOT overwrite it!
	stC, _ := config.OpenStore(filepath.Join(t.TempDir(), "isolated"))
	_, _ = stC.Update(func(s *config.Settings) error {
		s.CustomRoutes = []config.RouteRule{
			{ID: "r-iso", Enabled: true, Type: "DOMAIN", Value: "local-only.test", Target: "DIRECT"},
		}
		return nil
	})
	mgrC := NewManager(stC, nil, "android")
	_, _ = mgrC.UpdateConfig(config.SyncConfig{
		Enabled: true, Mode: "isolated", Provider: "webdav",
		DeviceID: "dev-test", DeviceName: "TestPhone",
		Endpoint: dav.URL, Prefix: "ferry-sync",
		Username: "tester", Password: "secret", Passphrase: "e2ee-pass",
	})
	if _, err := mgrC.SyncNow(context.Background()); err != nil {
		t.Fatalf("Isolated SyncNow: %v", err)
	}
	if len(stC.Get().CustomRoutes) != 1 || stC.Get().CustomRoutes[0].ID != "r-iso" {
		t.Fatalf("Isolated mode unexpectedly mutated local config!")
	}
	sources, err := mgrC.ListSources(context.Background())
	if err != nil || len(sources) < 3 {
		t.Fatalf("expected unified + multiple device sources, got %d err=%v", len(sources), err)
	}
	prev, err := mgrC.PreviewPull(context.Background(), "shared")
	if err != nil || prev.LocalOnlyRules != 1 || prev.RemoteRules != 3 {
		t.Fatalf("unexpected PullPreview: %+v err=%v", prev, err)
	}
	// Pull overwrite from shared -> creates pre-sync backup, then RestoreBackup restores r-iso!
	if _, err := mgrC.PullApply(context.Background(), "shared", "overwrite"); err != nil {
		t.Fatalf("PullApply overwrite: %v", err)
	}
	if len(stC.Get().CustomRoutes) != 3 {
		t.Fatalf("expected 3 rules after overwrite, got %d", len(stC.Get().CustomRoutes))
	}
	backups := ListBackups(stC)
	if len(backups) == 0 {
		t.Fatalf("expected automatic pre-sync backup")
	}
	if err := mgrC.RestoreBackup(backups[0].Name); err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	if len(stC.Get().CustomRoutes) != 1 || stC.Get().CustomRoutes[0].ID != "r-iso" {
		t.Fatalf("RestoreBackup failed to restore local-only rule")
	}
}

func TestS3ProviderSigV4(t *testing.T) {
	srv := newMockS3(t)
	defer srv.Close()

	p, err := NewS3Provider(srv.URL, "mybucket", "auto", "ferry", "AKID", "SECRET")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := p.Test(ctx); err != nil {
		t.Fatalf("S3 Test: %v", err)
	}
	if err := p.Put(ctx, "devices/d1/meta.json", []byte(`{"ok":true}`)); err != nil {
		t.Fatalf("S3 Put: %v", err)
	}
	got, err := p.Get(ctx, "devices/d1/meta.json")
	if err != nil || string(got) != `{"ok":true}` {
		t.Fatalf("S3 Get: %q err=%v", got, err)
	}
	list, err := p.List(ctx, "devices")
	if err != nil || len(list) != 1 || list[0] != "devices/d1/meta.json" {
		t.Fatalf("S3 List: %v err=%v", list, err)
	}
}


func TestPinboardsThreeWayCloudSync(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	storeA, err := config.OpenStore(dirA)
	if err != nil {
		t.Fatal(err)
	}
	storeB, err := config.OpenStore(dirB)
	if err != nil {
		t.Fatal(err)
	}

	// Device A creates Pinboard "命令行" + 1 snippet
	if err := applyPinboardsToStore(storeA,
		[]SyncPinboard{{ID: "pb-cmd", Name: "命令行", Color: "orange", Order: 0, CreatedAt: 1000}},
		[]SyncPinnedItem{{ID: "qpin-1", Kind: "text", Title: "SSH Prod", Text: "ssh root@10.0.0.1", PinboardID: "pb-cmd", ContentHash: "h1", CreatedAt: 1001}},
		true,
	); err != nil {
		t.Fatal(err)
	}

	snapA1 := CaptureSnapshot(storeA)
	if len(snapA1.Pinboards) != 1 || len(snapA1.PinnedItems) != 1 {
		t.Fatalf("expected 1 board + 1 item captured on A, got %d/%d", len(snapA1.Pinboards), len(snapA1.PinnedItems))
	}

	// Device B merges A's snapshot
	if err := ApplySnapshot(storeB, snapA1, "merge"); err != nil {
		t.Fatalf("ApplySnapshot merge on B: %v", err)
	}
	snapB1 := CaptureSnapshot(storeB)
	if len(snapB1.Pinboards) != 1 || len(snapB1.PinnedItems) != 1 {
		t.Fatalf("expected B to receive A's pinboard, got %d/%d", len(snapB1.Pinboards), len(snapB1.PinnedItems))
	}

	// Both devices diverge from base: A adds pb-ai, B adds qpin-2 to pb-cmd
	base := snapB1
	if err := applyPinboardsToStore(storeA,
		[]SyncPinboard{{ID: "pb-ai", Name: "AI规则", Color: "red", Order: 1, CreatedAt: 2000}},
		[]SyncPinnedItem{{ID: "qpin-ai1", Kind: "text", Text: "system prompt", PinboardID: "pb-ai", ContentHash: "h3", CreatedAt: 2001}},
		false,
	); err != nil {
		t.Fatal(err)
	}
	if err := applyPinboardsToStore(storeB,
		nil,
		[]SyncPinnedItem{{ID: "qpin-2", Kind: "link", Title: "Fiddler2", Text: "https:" + "//tools.local/fiddler2", PinboardID: "pb-cmd", ContentHash: "h2", CreatedAt: 2005}},
		false,
	); err != nil {
		t.Fatal(err)
	}

	merged := ThreeWayMerge(&base, CaptureSnapshot(storeB), CaptureSnapshot(storeA))
	if len(merged.Pinboards) != 2 || len(merged.PinnedItems) != 3 {
		t.Fatalf("expected 3-way merge 2 boards + 3 items, got %d boards + %d items", len(merged.Pinboards), len(merged.PinnedItems))
	}

	// Delete pb-ai on A -> 3-way merge with base=merged must tombstone pb-ai and drop its item
	if err := applyPinboardsToStore(storeA,
		[]SyncPinboard{{ID: "pb-cmd", Name: "命令行", Color: "orange", Order: 0, CreatedAt: 1000}},
		[]SyncPinnedItem{
			{ID: "qpin-1", Kind: "text", Title: "SSH Prod", Text: "ssh root@10.0.0.1", PinboardID: "pb-cmd", ContentHash: "h1", CreatedAt: 1001},
			{ID: "qpin-2", Kind: "link", Title: "Fiddler2", Text: "https:" + "//tools.local/fiddler2", PinboardID: "pb-cmd", ContentHash: "h2", CreatedAt: 2005},
		},
		true,
	); err != nil {
		t.Fatal(err)
	}
	afterDel := ThreeWayMerge(&merged, CaptureSnapshot(storeA), merged)
	if len(afterDel.Pinboards) != 1 || len(afterDel.PinnedItems) != 2 {
		t.Fatalf("expected pb-ai tombstoned leaving 1 board + 2 items, got %d/%d", len(afterDel.Pinboards), len(afterDel.PinnedItems))
	}
}


func TestPinboardsKeywordWebDAVAndS3Sync(t *testing.T) {
	ctx := context.Background()
	dav := newMockWebDAV(t)
	defer dav.Close()

	dirMac := t.TempDir()
	dirAndroid := t.TempDir()
	storeMac, err := config.OpenStore(dirMac)
	if err != nil {
		t.Fatal(err)
	}
	storeAndroid, err := config.OpenStore(dirAndroid)
	if err != nil {
		t.Fatal(err)
	}

	mgrMac := NewManager(storeMac, nil, "darwin")
	mgrAndroid := NewManager(storeAndroid, nil, "android")
	var macApplied, androidApplied int
	mgrMac.SetOnApplied(func() { macApplied++ })
	mgrAndroid.SetOnApplied(func() { androidApplied++ })

	saveCfg := func(m *Manager, name string) {
		t.Helper()
		_, err := m.UpdateConfig(config.SyncConfig{
			Enabled:    true,
			Mode:       "unified",
			Provider:   "webdav",
			DeviceName: name,
			Endpoint:   dav.URL,
			Prefix:     "ferry-sync",
			Username:   "tester",
			Password:   "secret",
			Passphrase: "SyncPass#2027",
		})
		if err != nil {
			t.Fatalf("SaveConfig(%s): %v", name, err)
		}
	}
	saveCfg(mgrMac, "MacBook")
	saveCfg(mgrAndroid, "vivo-V2057A")

	// 1. Mac creates Pinboard + snippet with keyword ";mail" and syncs up to WebDAV
	if err := applyPinboardsToStore(storeMac,
		[]SyncPinboard{{ID: "pb-work", Name: "工作", Color: "blue", Order: 0, CreatedAt: 1000}},
		[]SyncPinnedItem{{
			ID:          "qpin-mail",
			Kind:        "text",
			Title:       "公司邮箱",
			Text:        "dev@plinth-lab.com {{date}}",
			Keyword:     ";mail",
			CharCount:   27,
			PinboardID:  "pb-work",
			ContentHash: "txt:mail1",
			CreatedAt:   1001,
		}},
		true,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := mgrMac.SyncNow(ctx); err != nil {
		t.Fatalf("Mac initial SyncNow: %v", err)
	}

	// 2. Android pulls from WebDAV -> must receive exact keyword ";mail" and trigger SetOnApplied
	if _, err := mgrAndroid.SyncNow(ctx); err != nil {
		t.Fatalf("Android initial SyncNow: %v", err)
	}
	if androidApplied == 0 {
		t.Fatalf("expected Android SetOnApplied callback to fire")
	}
	_, andItems := loadPinboardsFromStore(storeAndroid)
	if len(andItems) != 1 || andItems[0].Keyword != ";mail" || andItems[0].Title != "公司邮箱" {
		t.Fatalf("Android synced item mismatch: %+v", andItems)
	}

	// 3. Concurrent field edits:
	//    - Mac edits ONLY Title ("公司邮箱" -> "主工作邮箱")
	//    - Android edits ONLY Keyword (";mail" -> ";work")
	if err := applyPinboardsToStore(storeMac,
		[]SyncPinboard{{ID: "pb-work", Name: "工作", Color: "blue", Order: 0, CreatedAt: 1000}},
		[]SyncPinnedItem{{
			ID:          "qpin-mail",
			Kind:        "text",
			Title:       "主工作邮箱",
			Text:        "dev@plinth-lab.com {{date}}",
			Keyword:     ";mail",
			CharCount:   27,
			PinboardID:  "pb-work",
			ContentHash: "txt:mail1",
			CreatedAt:   1001,
		}},
		true,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := mgrMac.SyncNow(ctx); err != nil {
		t.Fatalf("Mac title edit SyncNow: %v", err)
	}

	if err := applyPinboardsToStore(storeAndroid,
		[]SyncPinboard{{ID: "pb-work", Name: "工作", Color: "blue", Order: 0, CreatedAt: 1000}},
		[]SyncPinnedItem{{
			ID:          "qpin-mail",
			Kind:        "text",
			Title:       "公司邮箱",
			Text:        "dev@plinth-lab.com {{date}}",
			Keyword:     ";work",
			CharCount:   27,
			PinboardID:  "pb-work",
			ContentHash: "txt:mail1",
			CreatedAt:   1001,
		}},
		true,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := mgrAndroid.SyncNow(ctx); err != nil {
		t.Fatalf("Android keyword edit SyncNow: %v", err)
	}

	// 4. Mac pulls merged result -> BOTH Title ("主工作邮箱") and Keyword (";work") MUST be preserved!
	if _, err := mgrMac.SyncNow(ctx); err != nil {
		t.Fatalf("Mac pull merged SyncNow: %v", err)
	}
	if macApplied == 0 {
		t.Fatalf("expected Mac SetOnApplied callback to fire")
	}
	_, macItems := loadPinboardsFromStore(storeMac)
	if len(macItems) != 1 {
		t.Fatalf("expected 1 merged item on Mac, got %d", len(macItems))
	}
	if macItems[0].Title != "主工作邮箱" || macItems[0].Keyword != ";work" {
		t.Fatalf("field-level 3-way merge lost edit: got Title=%q Keyword=%q, want Title=%q Keyword=%q",
			macItems[0].Title, macItems[0].Keyword, "主工作邮箱", ";work")
	}

	// 5. Verify S3 provider also preserves Keyword end-to-end
	s3srv := newMockS3(t)
	defer s3srv.Close()
	dirS3 := t.TempDir()
	storeS3, err := config.OpenStore(dirS3)
	if err != nil {
		t.Fatal(err)
	}
	mgrMacS3 := NewManager(storeMac, nil, "darwin")
	mgrS3Peer := NewManager(storeS3, nil, "android")
	for _, pair := range []struct {
		m    *Manager
		name string
	}{{mgrMacS3, "MacS3"}, {mgrS3Peer, "AndroidS3"}} {
		if _, err := pair.m.UpdateConfig(config.SyncConfig{
			Enabled:    true,
			Mode:       "unified",
			Provider:   "s3",
			DeviceName: pair.name,
			Endpoint:   s3srv.URL,
			Bucket:     "mybucket",
			Region:     "auto",
			Prefix:     "ferry-sync",
			AccessKey:  "AKID",
			SecretKey:  "SECRETKEY",
			Passphrase: "S3Pass#2027",
		}); err != nil {
			t.Fatalf("SaveConfig S3(%s): %v", pair.name, err)
		}
	}
	if _, err := mgrMacS3.SyncNow(ctx); err != nil {
		t.Fatalf("S3 Mac SyncNow: %v", err)
	}
	if _, err := mgrS3Peer.SyncNow(ctx); err != nil {
		t.Fatalf("S3 Peer SyncNow: %v", err)
	}
	_, s3Items := loadPinboardsFromStore(storeS3)
	if len(s3Items) != 1 || s3Items[0].Keyword != ";work" || s3Items[0].Title != "主工作邮箱" {
		t.Fatalf("S3 synced item mismatch: %+v", s3Items)
	}
}
