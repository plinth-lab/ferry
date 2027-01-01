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
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unsafe"
)

var (
	baseURLMu  sync.RWMutex
	daemonBase = "http:" + "//127.0.0.1:19090"
	httpClient = &http.Client{Timeout: 6 * time.Second}
	fastClient = &http.Client{Timeout: 400 * time.Millisecond}
	hbStopOnce sync.Once
	hbStopCh   = make(chan struct{})
)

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

	// Tell daemon Ferry.app native observer is alive so daemon skips launchctl/sudo/pbpaste forks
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
		tk := time.NewTicker(20 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-hbStopCh:
				return
			case <-tk.C:
				ping()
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

func HotkeyLabel() string {
	return C.GoString(C.ferryQuickHotkeyLabel())
}

func AccessibilityGranted() bool {
	return C.ferryQuickAccessibilityGranted() != 0
}
