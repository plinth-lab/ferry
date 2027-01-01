//go:build darwin

package quickpanel

/*
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework Carbon -framework ApplicationServices
#include <stdlib.h>
#include "quickpanel_darwin.h"
*/
import "C"

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"unsafe"
)

var (
	baseURLMu           sync.RWMutex
	daemonBase          = "http:" + "//127.0.0.1:19090"
	httpClient          = &http.Client{Timeout: 6 * time.Second}
	fastClient          = &http.Client{Timeout: 800 * time.Millisecond}
	hbStopOnce          sync.Once
	hbStopCh            = make(chan struct{})
	expandRulesMu       sync.Mutex
	lastExpandRulesJSON string
)

type expandRulePayload struct {
	Keyword string `json:"keyword"`
	Text    string `json:"text"`
}

//export ferryQuickOnClipCaptured
func ferryQuickOnClipCaptured(jsonStr *C.char) {
	if jsonStr == nil {
		return
	}
	raw := C.GoString(jsonStr)
	if strings.TrimSpace(raw) == "" {
		return
	}
	go func(body string) {
		baseURLMu.RLock()
		base := daemonBase
		baseURLMu.RUnlock()
		resp, err := httpClient.Post(base+"/api/connect/quick/ingest", "application/json", bytes.NewBufferString(body))
		if err == nil && resp != nil {
			_ = resp.Body.Close()
		}
	}(raw)
}

//export ferryQuickIgnoreTextHash
func ferryQuickIgnoreTextHash(textStr *C.char) {
	if textStr == nil {
		return
	}
	txt := C.GoString(textStr)
	if len(txt) == 0 {
		return
	}
	baseURLMu.RLock()
	base := daemonBase
	baseURLMu.RUnlock()
	payload, err := json.Marshal(map[string]string{"text": txt})
	if err != nil {
		return
	}
	resp, err := fastClient.Post(base+"/api/connect/quick/ignore-hash", "application/json", bytes.NewReader(payload))
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}

//export ferryQuickBumpItem
func ferryQuickBumpItem(itemIDStr *C.char) {
	if itemIDStr == nil {
		return
	}
	id := strings.TrimSpace(C.GoString(itemIDStr))
	if id == "" {
		return
	}
	baseURLMu.RLock()
	base := daemonBase
	baseURLMu.RUnlock()
	resp, err := fastClient.Post(base+"/api/connect/quick/items/"+url.PathEscape(id)+"/bump", "application/json", nil)
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}

//export ferryQuickRefreshExpandRules
func ferryQuickRefreshExpandRules() {
	go func() {
		cnt, err := syncExpandRulesInternal()
		if err != nil {
			cs := C.CString(err.Error())
			defer C.free(unsafe.Pointer(cs))
			C.ferryQuickNotifySyncResult(0, 0, cs)
			return
		}
		C.ferryQuickNotifySyncResult(1, C.int(cnt), nil)
	}()
}

// SyncExpandRules fetches pinned snippets with trigger keywords from daemon and updates the native CGEventTap matcher.
func SyncExpandRules() {
	_, _ = syncExpandRulesInternal()
}

func syncExpandRulesInternal() (int, error) {
	baseURLMu.RLock()
	base := daemonBase
	baseURLMu.RUnlock()

	resp, err := fastClient.Get(base + "/api/connect/quick/state")
	if err != nil || resp == nil {
		if err == nil {
			err = fmt.Errorf("无法连接本地守护进程")
		}
		return 0, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	_ = resp.Body.Close()
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("守护进程返回 HTTP %d", resp.StatusCode)
	}

	var snap struct {
		Pinned []struct {
			Keyword string `json:"keyword"`
			Text    string `json:"text"`
		} `json:"pinned"`
	}
	if err := json.Unmarshal(body, &snap); err != nil {
		return 0, err
	}

	seen := make(map[string]struct{}, len(snap.Pinned))
	rules := make([]expandRulePayload, 0, len(snap.Pinned))
	for _, it := range snap.Pinned {
		kw := strings.TrimSpace(it.Keyword)
		if utf8.RuneCountInString(kw) < 2 || strings.TrimSpace(it.Text) == "" {
			continue
		}
		if _, dup := seen[kw]; dup {
			continue
		}
		seen[kw] = struct{}{}
		rules = append(rules, expandRulePayload{
			Keyword: kw,
			Text:    it.Text,
		})
	}
	// Longest keyword first so more specific triggers always take precedence
	sort.SliceStable(rules, func(i, j int) bool {
		ri := utf8.RuneCountInString(rules[i].Keyword)
		rj := utf8.RuneCountInString(rules[j].Keyword)
		if ri != rj {
			return ri > rj
		}
		return rules[i].Keyword < rules[j].Keyword
	})

	rawRules, err := json.Marshal(rules)
	if err != nil {
		return 0, err
	}
	nextJSON := string(rawRules)

	expandRulesMu.Lock()
	unchanged := (nextJSON == lastExpandRulesJSON)
	if !unchanged {
		lastExpandRulesJSON = nextJSON
	}
	expandRulesMu.Unlock()

	if !unchanged {
		cs := C.CString(nextJSON)
		defer C.free(unsafe.Pointer(cs))
		C.ferryQuickSetExpandRules(cs)
	}
	return len(rules), nil
}

func Start(daemonURL string) {
	base := strings.TrimRight(strings.TrimSpace(daemonURL), "/")
	if base == "" {
		base = "http:" + "//127.0.0.1:19090"
	}
	baseURLMu.Lock()
	daemonBase = base
	baseURLMu.Unlock()

	panelURL := base + "/#/quick-panel"
	cs := C.CString(panelURL)
	defer C.free(unsafe.Pointer(cs))
	C.ferryQuickStart(cs)

	// Tell daemon Ferry.app native observer is alive (zero-fork) & keep CGEventTap expand rules in sync
	go func() {
		ping := func() {
			baseURLMu.RLock()
			b := daemonBase
			baseURLMu.RUnlock()
			resp, err := fastClient.Post(b+"/api/connect/quick/heartbeat", "application/json", nil)
			if err == nil && resp != nil {
				_ = resp.Body.Close()
			}
		}
		ping()
		SyncExpandRules()

		hbTicker := time.NewTicker(20 * time.Second)
		ruleTicker := time.NewTicker(8 * time.Second)
		defer hbTicker.Stop()
		defer ruleTicker.Stop()
		for {
			select {
			case <-hbStopCh:
				return
			case <-hbTicker.C:
				ping()
			case <-ruleTicker.C:
				SyncExpandRules()
			}
		}
	}()
}

func CopyImageByID(imageID string) {
	id := strings.TrimSpace(imageID)
	if id == "" {
		return
	}
	baseURLMu.RLock()
	base := daemonBase
	baseURLMu.RUnlock()
	fullURL := base + "/api/connect/quick/images/" + url.PathEscape(id)
	cs := C.CString(fullURL)
	defer C.free(unsafe.Pointer(cs))
	C.ferryQuickCopyImageURL(cs)
}

func Toggle() { C.ferryQuickToggle() }
func Show()   { C.ferryQuickShow() }
func Hide()   { C.ferryQuickHide() }
func Stop() {
	hbStopOnce.Do(func() { close(hbStopCh) })
	C.ferryQuickTeardown()
}

func ExpandTapActive() bool {
	return C.ferryQuickExpandTapActive() != 0
}

func HotkeyLabel() string {
	return C.GoString(C.ferryQuickHotkeyLabel())
}

func AccessibilityGranted() bool {
	return C.ferryQuickAccessibilityGranted() != 0
}
