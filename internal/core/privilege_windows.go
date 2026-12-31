//go:build windows

package core

import "syscall"

// HasTunPrivilege checks whether the current Windows process has Administrator privileges.
func HasTunPrivilege() bool {
	shell32 := syscall.NewLazyDLL("shell32.dll")
	proc := shell32.NewProc("IsUserAnAdmin")
	r, _, _ := proc.Call()
	return r != 0
}

// TunPrivilegeHint returns a Windows-specific instruction for granting TUN privileges.
func TunPrivilegeHint(execPath string) string {
	return "Windows 开启 TUN 需以管理员身份运行（或在任务计划程序中勾选最高权限）"
}
