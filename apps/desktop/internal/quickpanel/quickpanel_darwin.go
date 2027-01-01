//go:build darwin

package quickpanel

/*
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework Carbon -framework ApplicationServices -framework Vision
#include <stdlib.h>
#include "quickpanel_darwin.h"
*/
import "C"

import (
	"bytes"
	"net/http"
	"strings"
	"sync"
	"time"
	"unsafe"
)

var (
	baseURLMu  sync.RWMutex
	daemonBase = "http:" + "//127.0.0.1:19090"
	httpClient = &http.Client{Timeout: 4 * time.Second}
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
}

func Toggle() { C.ferryQuickToggle() }
func Show()   { C.ferryQuickShow() }
func Hide()   { C.ferryQuickHide() }
func Stop()   { C.ferryQuickTeardown() }

func HotkeyLabel() string {
	return C.GoString(C.ferryQuickHotkeyLabel())
}

func AccessibilityGranted() bool {
	return C.ferryQuickAccessibilityGranted() != 0
}
