//go:build darwin

package autostart

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
)

const (
	launchLabel      = "com.ferry.daemon"
	appLaunchLabel   = "com.ferry.app"
	systemDaemonPath = "/Library/LaunchDaemons/com.ferry.daemon.plist"
)

func plistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchLabel+".plist"), nil
}

func desktopAppPlistPathForHome(home string) string {
	return filepath.Join(home, "Library", "LaunchAgents", appLaunchLabel+".plist")
}

func desktopAppBinaryForHome(home string) string {
	candidates := []string{
		"/Applications/Ferry.app/Contents/MacOS/Ferry",
		filepath.Join(home, "Applications", "Ferry.app", "Contents", "MacOS", "Ferry"),
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func resolveHomeOwner(home string) (uid int, gid int, ok bool) {
	info, err := os.Stat(home)
	if err != nil {
		return 0, 0, false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(st.Uid), int(st.Gid), true
}

func escapeXML(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func buildPlist(execPath, dataDir, homeDir string) string {
	logPath := filepath.Join(dataDir, "logs", "launchd.log")
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>serve</string>
		<string>--data-dir</string>
		<string>%s</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>HOME</key>
		<string>%s</string>
		<key>PATH</key>
		<string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
		<key>GOMEMLIMIT</key>
		<string>192MiB</string>
		<key>GOGC</key>
		<string>50</string>
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>ThrottleInterval</key>
	<integer>2</integer>
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, launchLabel, escapeXML(execPath), escapeXML(dataDir), escapeXML(homeDir), escapeXML(logPath), escapeXML(logPath))
}

func buildDesktopAppPlist(appBinary string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>--hidden</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<false/>
	<key>ProcessType</key>
	<string>Interactive</string>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
</dict>
</plist>
`, appLaunchLabel, escapeXML(appBinary))
}

// ensureDesktopAppAgent writes ~/Library/LaunchAgents/com.ferry.app.plist when Ferry.app is installed
// so the menu bar tray, QuickPanel hotkey, and global text expander start silently on macOS login.
func ensureDesktopAppAgent(homeDir string) error {
	if homeDir == "" {
		return nil
	}
	appBin := desktopAppBinaryForHome(homeDir)
	if appBin == "" {
		return nil
	}
	p := desktopAppPlistPathForHome(homeDir)
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create LaunchAgents dir: %w", err)
	}
	content := buildDesktopAppPlist(appBin)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write desktop LaunchAgent plist: %w", err)
	}
	if os.Geteuid() == 0 {
		if uid, gid, ok := resolveHomeOwner(homeDir); ok {
			_ = os.Chown(dir, uid, gid)
			_ = os.Chown(p, uid, gid)
		}
	}
	return nil
}

func removeDesktopAppAgent(homeDir string) {
	if homeDir == "" {
		return
	}
	p := desktopAppPlistPathForHome(homeDir)
	uid := strconv.Itoa(os.Getuid())
	if os.Geteuid() == 0 {
		if ownerUID, _, ok := resolveHomeOwner(homeDir); ok {
			uid = strconv.Itoa(ownerUID)
		}
	}
	_ = exec.Command("launchctl", "bootout", "gui/"+uid+"/"+appLaunchLabel).Run()
	_ = os.Remove(p)
}

// Enable installs user-level macOS LaunchAgents for the daemon (unless LaunchDaemon is active)
// and the desktop menu bar app (Ferry.app --hidden).
func Enable(execPath, dataDir string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if err := ensureDesktopAppAgent(home); err != nil {
		return err
	}
	if _, err := os.Stat(systemDaemonPath); err == nil {
		// System LaunchDaemon already manages daemon autostart with TUN privileges.
		return nil
	}
	p, err := plistPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return fmt.Errorf("create LaunchAgents dir: %w", err)
	}
	_ = os.MkdirAll(filepath.Join(dataDir, "logs"), 0o755)
	content := buildPlist(execPath, dataDir, home)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write LaunchAgent plist: %w", err)
	}
	return nil
}

// Disable removes the user-level LaunchAgents (daemon & desktop app) and unloads them if active.
func Disable() error {
	home, _ := os.UserHomeDir()
	removeDesktopAppAgent(home)

	p, err := plistPath()
	if err != nil {
		return err
	}
	uid := strconv.Itoa(os.Getuid())
	_ = exec.Command("launchctl", "bootout", "gui/"+uid, p).Run()
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove LaunchAgent plist: %w", err)
	}
	return nil
}

// InstallSystemService installs a root LaunchDaemon so TUN mode works persistently without future password prompts.
// Must be executed as root (e.g. via sudo or macOS administrator privileges prompt).
func InstallSystemService(execPath, dataDir, ownerUser string) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("安装系统服务需要管理员权限，请使用 sudo 运行")
	}
	homeDir := filepath.Dir(filepath.Dir(dataDir))
	uidStr := ""
	if ownerUser != "" {
		if u, err := user.Lookup(ownerUser); err == nil {
			homeDir = u.HomeDir
			uidStr = u.Uid
		}
	}
	if uidStr != "" {
		userAgent := filepath.Join(homeDir, "Library", "LaunchAgents", launchLabel+".plist")
		_ = exec.Command("launchctl", "bootout", "gui/"+uidStr+"/"+launchLabel).Run()
		_ = os.Remove(userAgent)
	}

	_ = os.MkdirAll(filepath.Join(dataDir, "logs"), 0o755)
	content := buildPlist(execPath, dataDir, homeDir)
	if err := os.WriteFile(systemDaemonPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write LaunchDaemon plist: %w", err)
	}
	_ = os.Chown(systemDaemonPath, 0, 0)
	_ = ensureDesktopAppAgent(homeDir)

	if exec.Command("launchctl", "print", "system/"+launchLabel).Run() == nil {
		if out, err := exec.Command("launchctl", "kickstart", "-k", "system/"+launchLabel).CombinedOutput(); err != nil {
			return fmt.Errorf("kickstart system daemon: %w: %s", err, string(out))
		}
	} else {
		if out, err := exec.Command("launchctl", "bootstrap", "system", systemDaemonPath).CombinedOutput(); err != nil {
			return fmt.Errorf("bootstrap system daemon: %w: %s", err, string(out))
		}
		_ = exec.Command("launchctl", "kickstart", "-k", "system/"+launchLabel).Run()
	}
	return nil
}

// UninstallSystemService removes the root LaunchDaemon and restores the user-level LaunchAgent.
func UninstallSystemService(execPath, dataDir, ownerUser string) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("卸载系统服务需要管理员权限，请使用 sudo 运行")
	}
	_ = exec.Command("launchctl", "bootout", "system/"+launchLabel).Run()
	if err := os.Remove(systemDaemonPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove LaunchDaemon plist: %w", err)
	}
	if ownerUser != "" {
		if u, err := user.Lookup(ownerUser); err == nil {
			userAgent := filepath.Join(u.HomeDir, "Library", "LaunchAgents", launchLabel+".plist")
			_ = os.MkdirAll(filepath.Dir(userAgent), 0o755)
			content := buildPlist(execPath, dataDir, u.HomeDir)
			if err := os.WriteFile(userAgent, []byte(content), 0o644); err == nil {
				uid, _ := strconv.Atoi(u.Uid)
				gid, _ := strconv.Atoi(u.Gid)
				_ = os.Chown(userAgent, uid, gid)
				_ = exec.Command("launchctl", "bootstrap", "gui/"+u.Uid, userAgent).Run()
				_ = exec.Command("launchctl", "kickstart", "-k", "gui/"+u.Uid+"/"+launchLabel).Run()
			}
			_ = ensureDesktopAppAgent(u.HomeDir)
		}
	}
	return nil
}

// Status checks whether LaunchDaemon (TUN-capable) or LaunchAgent and desktop app agent are installed.
func Status() (State, error) {
	home, _ := os.UserHomeDir()
	desktopAgentEnabled := false
	if home != "" {
		_, err := os.Stat(desktopAppPlistPathForHome(home))
		desktopAgentEnabled = err == nil
	}

	if _, err := os.Stat(systemDaemonPath); err == nil {
		detail := "LaunchDaemon 系统服务已启用（已解锁 TUN 模式）"
		if desktopAgentEnabled {
			detail = "LaunchDaemon + 桌面托盘静默自启已启用（已解锁 TUN）"
		}
		return State{
			Supported: true,
			Enabled:   true,
			Path:      systemDaemonPath,
			Detail:    detail,
		}, nil
	}
	p, err := plistPath()
	if err != nil {
		return State{Supported: true}, err
	}
	_, statErr := os.Stat(p)
	enabled := statErr == nil
	detail := "LaunchAgent 未启用"
	if enabled {
		if desktopAgentEnabled {
			detail = "LaunchAgent + 桌面托盘静默自启已启用（免密码）"
		} else {
			detail = "LaunchAgent 已启用（用户态免密码自启）"
		}
	}
	return State{
		Supported: true,
		Enabled:   enabled,
		Path:      p,
		Detail:    detail,
	}, nil
}
