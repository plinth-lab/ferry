package ferrycore

import (
	"errors"
	"runtime"
	"runtime/debug"
)

// RuntimePlatform returns the Go runtime GOOS/GOARCH pair (e.g. "ios/arm64", "android/arm64").
func RuntimePlatform() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}

// SetMemoryLimitMB tunes Go's soft memory limit and GC target for constrained environments
// such as iOS NetworkExtension (PacketTunnelProvider has a 50 MB hard ceiling; pass 32 MB).
func SetMemoryLimitMB(limitMB int32) {
	if limitMB < 16 {
		limitMB = 16
	}
	if limitMB > 512 {
		limitMB = 512
	}
	debug.SetMemoryLimit(int64(limitMB) << 20)
	if limitMB <= 40 {
		debug.SetGCPercent(20)
	} else {
		debug.SetGCPercent(40)
	}
}

// ReloadSettings refreshes settings.json from the shared App Group container (for iOS Extension <-> App sync)
// and reloads the embedded Mihomo kernel if it is currently active.
func ReloadSettings() error {
	mu.Lock()
	defer mu.Unlock()

	if store == nil {
		return errors.New("ferrycore not initialized")
	}
	if err := store.ReloadFromDisk(); err != nil {
		return err
	}
	if engine != nil && runningMode != "" && runningMode != "desktop_mitm" && runningMode != "desktop_proxy" {
		if err := engine.Reload(); err != nil {
			lastError = err.Error()
			return err
		}
		lastError = ""
	}
	return nil
}

// StartLocalProxy starts the embedded Mihomo kernel in loopback HTTP/SOCKS5 mixed-port mode
// without attaching a TUN fd. Useful for iOS Simulator previews and NEProxySettings fallback.
// Returns the active local mixed_port.
func StartLocalProxy() (int32, error) {
	mu.Lock()
	defer mu.Unlock()

	if engine == nil || store == nil {
		return 0, errors.New("ferrycore not initialized")
	}
	_ = store.ReloadFromDisk()
	if mitmMgr != nil {
		mitmMgr.Stop()
	}
	engine.SetTunLocalMitmPort(0)
	engine.SetTunFD(0)
	if err := engine.Start(); err != nil {
		lastError = err.Error()
		return 0, err
	}
	activeTunFD = 0
	runningMode = "local_proxy"
	lastError = ""
	return int32(store.Get().MixedPort), nil
}

// StopLocalProxy stops the embedded proxy core cleanly (alias for StopVPN).
func StopLocalProxy() error {
	return StopVPN()
}
