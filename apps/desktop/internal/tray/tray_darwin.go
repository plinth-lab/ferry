//go:build darwin

package tray

/*
#cgo LDFLAGS: -framework Cocoa
#include "tray_darwin.h"
*/
import "C"

import (
	_ "embed"
	"sync"
	"unsafe"
)

//go:embed icon_mac.png
var iconMac []byte

var (
	startOnce sync.Once
	cbMu      sync.RWMutex
	activeCB  Callbacks
)

//export ferryTrayOnToggleQuickPanel
func ferryTrayOnToggleQuickPanel() {
	cbMu.RLock()
	fn := activeCB.OnToggleQuickPanel
	cbMu.RUnlock()
	if fn != nil {
		go fn()
	}
}

//export ferryTrayOnShow
func ferryTrayOnShow() {
	cbMu.RLock()
	fn := activeCB.OnShow
	cbMu.RUnlock()
	if fn != nil {
		go fn()
	}
}

//export ferryTrayOnToggleSysProxy
func ferryTrayOnToggleSysProxy() {
	cbMu.RLock()
	fn := activeCB.OnToggleSysProxy
	cbMu.RUnlock()
	if fn != nil {
		go fn()
	}
}

//export ferryTrayOnOpenWeb
func ferryTrayOnOpenWeb() {
	cbMu.RLock()
	fn := activeCB.OnOpenWeb
	cbMu.RUnlock()
	if fn != nil {
		go fn()
	}
}

//export ferryTrayOnQuit
func ferryTrayOnQuit() {
	cbMu.RLock()
	fn := activeCB.OnQuit
	cbMu.RUnlock()
	if fn != nil {
		go fn()
	}
}

//export ferryTrayOnVisibility
func ferryTrayOnVisibility(visible C.int) {
	cbMu.RLock()
	fn := activeCB.OnVisibility
	cbMu.RUnlock()
	if fn != nil {
		go fn(visible != 0)
	}
}

func Start(cb Callbacks) {
	cbMu.Lock()
	activeCB = cb
	cbMu.Unlock()
	startOnce.Do(func() {
		var ptr unsafe.Pointer
		if len(iconMac) > 0 {
			ptr = unsafe.Pointer(&iconMac[0])
		}
		C.ferryTraySetup(ptr, C.int(len(iconMac)))
	})
}

func ActivateApp() {
	C.ferryTrayActivateApp()
}

func Quit() {
	C.ferryTrayTeardown()
}

func SetHideOnClose(hide bool) {
	v := C.int(0)
	if hide {
		v = 1
	}
	C.ferryTraySetHideOnClose(v)
}
