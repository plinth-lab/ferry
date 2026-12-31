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
)

const (
	launchLabel      = "com.ferry.daemon"
	systemDaemonPath = "/Library/LaunchDaemons/com.ferry.daemon.plist"
)

func plistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchLabel+".plist"), nil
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

// Enable installs a user-level macOS LaunchAgent (zero root / zero sudo).
func Enable(execPath, dataDir string) error {
	if _, err := os.Stat(systemDaemonPath); err == nil {
		// System LaunchDaemon already manages autostart with TUN privileges.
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
	home, _ := os.UserHomeDir()
	content := buildPlist(execPath, dataDir, home)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write LaunchAgent plist: %w", err)
	}
	return nil
}

// Disable removes the user-level LaunchAgent and unloads it if active.
func Disable() error {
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
		}
	}
	return nil
}

// Status checks whether LaunchDaemon (TUN-capable) or LaunchAgent is installed.
func Status() (State, error) {
	if _, err := os.Stat(systemDaemonPath); err == nil {
		return State{
			Supported: true,
			Enabled:   true,
			Path:      systemDaemonPath,
			Detail:    "LaunchDaemon 系统服务已启用（已解锁 TUN 模式）",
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
		detail = "LaunchAgent 已启用（用户态免密码自启）"
	}
	return State{
		Supported: true,
		Enabled:   enabled,
		Path:      p,
		Detail:    detail,
	}, nil
}
