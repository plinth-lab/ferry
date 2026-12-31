//go:build linux

package autostart

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func unitPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "systemd", "user", "liteproxy.service"), nil
}

// Enable writes a systemd --user service unit and enables it if systemctl is available.
func Enable(execPath, dataDir string) error {
	p, err := unitPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return fmt.Errorf("create systemd user dir: %w", err)
	}
	unit := fmt.Sprintf(`[Unit]
Description=Ferry Embedded Mihomo Daemon
After=network-online.target

[Service]
Type=simple
ExecStart="%s" serve --data-dir "%s"
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
`, execPath, dataDir)

	if err := os.WriteFile(p, []byte(unit), 0o644); err != nil {
		return fmt.Errorf("write systemd user unit: %w", err)
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
		_ = exec.Command("systemctl", "--user", "enable", "liteproxy.service").Run()
	}
	return nil
}

// Disable disables and removes the systemd --user unit.
func Disable() error {
	p, err := unitPath()
	if err != nil {
		return err
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.Command("systemctl", "--user", "disable", "liteproxy.service").Run()
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove systemd user unit: %w", err)
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	}
	return nil
}

// Status checks if the systemd --user unit file exists.
func Status() (State, error) {
	p, err := unitPath()
	if err != nil {
		return State{Supported: true}, err
	}
	_, statErr := os.Stat(p)
	enabled := statErr == nil
	detail := "systemd --user 未启用"
	if enabled {
		detail = "systemd --user 已启用"
	}
	return State{
		Supported: true,
		Enabled:   enabled,
		Path:      p,
		Detail:    detail,
	}, nil
}
