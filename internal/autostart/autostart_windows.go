//go:build windows

package autostart

import (
	"fmt"
	"os/exec"
	"strings"
)

const (
	runRegKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	runVal    = "Ferry"
)

// Enable registers Ferry in HKCU Run key (zero UAC / zero Windows Service).
func Enable(execPath, dataDir string) error {
	cmdVal := fmt.Sprintf(`"%s" serve --data-dir "%s"`, execPath, dataDir)
	out, err := exec.Command("reg", "add", runRegKey, "/v", runVal, "/t", "REG_SZ", "/d", cmdVal, "/f").CombinedOutput()
	if err != nil {
		return fmt.Errorf("reg add autostart: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Disable removes Ferry from HKCU Run key.
func Disable() error {
	out, err := exec.Command("reg", "delete", runRegKey, "/v", runVal, "/f").CombinedOutput()
	if err != nil && !strings.Contains(strings.ToLower(string(out)), "unable to find") {
		return fmt.Errorf("reg delete autostart: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Status checks whether the HKCU Run entry exists.
func Status() (State, error) {
	out, err := exec.Command("reg", "query", runRegKey, "/v", runVal).CombinedOutput()
	enabled := err == nil && strings.Contains(string(out), runVal)
	detail := "HKCU Run 未启用"
	if enabled {
		detail = "HKCU Run 已启用（用户态免管理员自启）"
	}
	return State{
		Supported: true,
		Enabled:   enabled,
		Path:      runRegKey + `\` + runVal,
		Detail:    detail,
	}, nil
}
