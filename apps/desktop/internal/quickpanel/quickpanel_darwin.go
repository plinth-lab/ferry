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
	ocrSem     = make(chan struct{}, 2) // cap concurrent Vision OCR jobs to keep CPU cool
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

//export ferryQuickOnImageCaptured
func ferryQuickOnImageCaptured(jsonStr *C.char, imgPtr unsafe.Pointer, imgLen C.size_t) {
	if jsonStr == nil {
		return
	}
	raw := C.GoString(jsonStr)
	if strings.TrimSpace(raw) == "" {
		return
	}
	var pngBytes []byte
	if imgPtr != nil && imgLen > 0 {
		pngBytes = C.GoBytes(imgPtr, C.int(imgLen))
	}

	// Stage 1: Ingest image IMMEDIATELY (zero OCR wait!) so it appears in QuickPanel within ~50ms
	go func(body string, png []byte) {
		baseURLMu.RLock()
		base := daemonBase
		baseURLMu.RUnlock()
		resp, err := httpClient.Post(base+"/api/connect/quick/ingest", "application/json", bytes.NewBufferString(body))
		if err != nil || resp == nil {
			return
		}
		var out struct {
			OK   bool `json:"ok"`
			Item struct {
				ID      string `json:"id"`
				OCRText string `json:"ocr_text"`
			} `json:"item"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()

		if !out.OK || out.Item.ID == "" || out.Item.OCRText != "" || len(png) == 0 {
			return
		}

		// Stage 2: Run macOS Vision OCR asynchronously in background & PATCH item.ocr_text
		go func(itemID string, data []byte) {
			ocrSem <- struct{}{}
			defer func() { <-ocrSem }()

			cOCR := C.ferryQuickRecognizeOCRBytes(unsafe.Pointer(&data[0]), C.size_t(len(data)))
			if cOCR == nil {
				return
			}
			ocrText := strings.TrimSpace(C.GoString(cOCR))
			C.free(unsafe.Pointer(cOCR))
			if ocrText == "" {
				return
			}
			patchBody, err := json.Marshal(map[string]string{"ocr_text": ocrText})
			if err != nil {
				return
			}
			req, err := http.NewRequest(http.MethodPatch, base+"/api/connect/quick/items/"+url.PathEscape(itemID), bytes.NewReader(patchBody))
			if err != nil {
				return
			}
			req.Header.Set("Content-Type", "application/json")
			pr, err := httpClient.Do(req)
			if err == nil && pr != nil {
				_ = pr.Body.Close()
			}
		}(out.Item.ID, png)
	}(raw, pngBytes)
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
