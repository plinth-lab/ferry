//go:build !windows

package core

import (
	"os"
	"runtime"
	"strconv"
	"strings"
)

// HasTunPrivilege checks whether the current process can create TUN interfaces and modify routes.
func HasTunPrivilege() bool {
	if os.Geteuid() == 0 {
		return true
	}
	if runtime.GOOS == "linux" {
		return linuxHasCapNetAdmin()
	}
	return false
}

// TunPrivilegeHint returns an OS-specific instruction for granting TUN privileges.
func TunPrivilegeHint(execPath string) string {
	if execPath == "" {
		execPath = "ferry"
	}
	switch runtime.GOOS {
	case "linux":
		return "Linux 需 root 或 CAP_NET_ADMIN，可执行一次: sudo setcap cap_net_admin,cap_net_bind_service=+ep " + execPath
	case "darwin":
		return "macOS 开启 TUN 需 root 权限，请使用: sudo " + execPath + " serve --tun"
	default:
		return "开启 TUN 需要 root/管理员权限"
	}
}

func linuxHasCapNetAdmin() bool {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "CapEff:") {
			hexStr := strings.TrimSpace(strings.TrimPrefix(line, "CapEff:"))
			val, err := strconv.ParseUint(hexStr, 16, 64)
			if err == nil {
				const capNetAdminBit = 12
				return (val & (1 << capNetAdminBit)) != 0
			}
		}
	}
	return false
}
