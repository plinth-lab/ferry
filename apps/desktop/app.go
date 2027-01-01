package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"ferry-desktop/internal/quickpanel"
	"ferry-desktop/internal/tray"
)

const defaultDaemonBase = "http:" + "//127.0.0.1:19090"

type desktopPrefs struct {
	CloseToTray bool `json:"close_to_tray"`
}

type App struct {
	ctx         context.Context
	forceQuit   atomic.Bool
	closeToTray atomic.Bool
}

func NewApp() *App {
	a := &App{}
	a.closeToTray.Store(loadDesktopPrefs().CloseToTray)
	return a
}

func desktopPrefsPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "ferry", "desktop.json")
}

func loadDesktopPrefs() desktopPrefs {
	prefs := desktopPrefs{CloseToTray: true}
	p := desktopPrefsPath()
	if p == "" {
		return prefs
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return prefs
	}
	_ = json.Unmarshal(raw, &prefs)
	return prefs
}

func saveDesktopPrefs(prefs desktopPrefs) error {
	p := desktopPrefsPath()
	if p == "" {
		return nil
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	raw, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(raw, '\n'), 0o644)
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	tray.Start(tray.Callbacks{
		OnShow: func() {
			a.ShowWindow()
		},
		OnToggleQuickPanel: func() {
			quickpanel.Toggle()
		},
		OnToggleSysProxy: func() {
			go a.toggleSysProxyQuick()
		},
		OnOpenWeb: func() {
			a.OpenExternal("http:" + "//ferry.hub.localhost")
		},
		OnQuit: func() {
			a.forceQuit.Store(true)
			wailsruntime.Quit(a.ctx)
		},
		OnVisibility: func(visible bool) {
			if a.ctx != nil {
				wailsruntime.EventsEmit(a.ctx, "ferry:visibility", visible)
			}
		},
	})
	quickpanel.Start(defaultDaemonBase)
}

func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	// On macOS, clicking the red close button is handled natively by Wails HideWindowOnClose
	// (WindowDelegate.windowShouldClose), whereas OnBeforeClose fires on Cmd+Q / Dock Quit.
	// Returning false on darwin ensures Cmd+Q and Dock Quit always terminate Ferry.app cleanly.
	if runtime.GOOS == "darwin" {
		return false
	}
	if a.forceQuit.Load() || !a.closeToTray.Load() {
		return false
	}
	wailsruntime.WindowHide(ctx)
	return true
}

func (a *App) GetCloseToTray() bool {
	return a.closeToTray.Load()
}

func (a *App) SetCloseToTray(val bool) error {
	a.closeToTray.Store(val)
	tray.SetHideOnClose(val)
	return saveDesktopPrefs(desktopPrefs{CloseToTray: val})
}

func (a *App) shutdown(ctx context.Context) {
	quickpanel.Stop()
	tray.Quit()
}

func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	wailsruntime.WindowShow(a.ctx)
	wailsruntime.WindowUnminimise(a.ctx)
	tray.ActivateApp()
	wailsruntime.EventsEmit(a.ctx, "ferry:visibility", true)
}

func (a *App) QuitApp() {
	a.forceQuit.Store(true)
	if a.ctx != nil {
		wailsruntime.Quit(a.ctx)
	}
}

func (a *App) GetDaemonURL() string {
	return defaultDaemonBase
}

func (a *App) OpenExternal(targetURL string) error {
	if a.ctx != nil {
		wailsruntime.BrowserOpenURL(a.ctx, targetURL)
		return nil
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", targetURL).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", targetURL).Start()
	default:
		return exec.Command("xdg-open", targetURL).Start()
	}
}

func (a *App) InstallTunService() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", fmt.Errorf("当前平台请以管理员权限启动 ferry serve --tun")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	ferryBin := filepath.Join(home, ".local", "ferry", "bin", "ferry")
	dataDir := filepath.Join(home, ".config", "ferry")
	if _, err := os.Stat(ferryBin); err != nil {
		return "", fmt.Errorf("未找到守护程序二进制 %s", ferryBin)
	}
	curUser := ""
	if u, err := user.Current(); err == nil {
		curUser = u.Username
	}
	shellCmd := fmt.Sprintf("'%s' service install --data-dir '%s' --user '%s'", ferryBin, dataDir, curUser)
	script := fmt.Sprintf("do shell script %q with administrator privileges", shellCmd)
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(msg, "User canceled") || strings.Contains(msg, "-128") {
			return "", fmt.Errorf("已取消管理员授权")
		}
		return "", fmt.Errorf("安装系统服务失败: %s", msg)
	}
	a.waitDaemonReady(true)
	return "系统服务已安装并启动（TUN 已解锁）", nil
}

func (a *App) UninstallTunService() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", fmt.Errorf("当前平台无需卸载 macOS LaunchDaemon")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	ferryBin := filepath.Join(home, ".local", "ferry", "bin", "ferry")
	dataDir := filepath.Join(home, ".config", "ferry")
	curUser := ""
	if u, err := user.Current(); err == nil {
		curUser = u.Username
	}
	shellCmd := fmt.Sprintf("'%s' service uninstall --data-dir '%s' --user '%s'", ferryBin, dataDir, curUser)
	script := fmt.Sprintf("do shell script %q with administrator privileges", shellCmd)
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(msg, "User canceled") || strings.Contains(msg, "-128") {
			return "", fmt.Errorf("已取消管理员授权")
		}
		return "", fmt.Errorf("卸载系统服务失败: %s", msg)
	}
	a.waitDaemonReady(false)
	return "已切换回用户态 LaunchAgent", nil
}

func (a *App) waitDaemonReady(wantPriv bool) {
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	for i := 0; i < 16; i++ {
		time.Sleep(300 * time.Millisecond)
		resp, err := client.Get(defaultDaemonBase + "/api/status")
		if err != nil {
			continue
		}
		var st struct {
			Engine struct {
				TunPrivileged bool `json:"tun_privileged"`
			} `json:"engine"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&st)
		_ = resp.Body.Close()
		if st.Engine.TunPrivileged == wantPriv {
			return
		}
	}
}

func (a *App) toggleSysProxyQuick() {
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get(defaultDaemonBase + "/api/status")
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var st struct {
		Settings struct {
			SysProxyEnabled bool `json:"sysproxy_enabled"`
		} `json:"settings"`
	}
	if json.NewDecoder(resp.Body).Decode(&st) != nil {
		return
	}
	body, _ := json.Marshal(map[string]any{"enabled": !st.Settings.SysProxyEnabled})
	req, _ := http.NewRequest(http.MethodPost, defaultDaemonBase+"/api/sysproxy", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if r2, err := client.Do(req); err == nil {
		_ = r2.Body.Close()
	}
}


func (a *App) ToggleQuickPanel() {
	quickpanel.Toggle()
}

func (a *App) CopyQuickImage(imageID string) {
	quickpanel.CopyImageByID(imageID)
}
