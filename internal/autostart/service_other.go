//go:build !darwin

package autostart

import "fmt"

func InstallSystemService(execPath, dataDir, ownerUser string) error {
	return fmt.Errorf("当前平台请以管理员权限启动 ferry serve --tun")
}

func UninstallSystemService(execPath, dataDir, ownerUser string) error {
	return fmt.Errorf("当前平台无需卸载 macOS LaunchDaemon")
}
