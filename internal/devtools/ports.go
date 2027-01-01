package devtools

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ListeningPort describes a single local TCP listening socket and its owning process.
type ListeningPort struct {
	Port          int    `json:"port"`
	Protocol      string `json:"protocol"` // "tcp" | "tcp6"
	Address       string `json:"address"`
	Exposed       bool   `json:"exposed"`
	PID           int    `json:"pid"`
	PPID          int    `json:"ppid,omitempty"`
	Process       string `json:"process"`
	User          string `json:"user,omitempty"`
	UID           int    `json:"uid"`
	Command       string `json:"command,omitempty"`
	Category      string `json:"category"` // "ferry" | "web" | "database" | "dev" | "system" | "other"
	IsFerry       bool   `json:"is_ferry"`
	Protected     bool   `json:"protected"`
	ProtectReason string `json:"protect_reason,omitempty"`
	Watched       bool   `json:"watched"`
}

// SentinelSlot represents one user-watched port and its live occupation state.
type SentinelSlot struct {
	Port      int             `json:"port"`
	Status    string          `json:"status"` // "occupied" | "free"
	Listeners []ListeningPort `json:"listeners,omitempty"`
}

// PortSnapshot is returned by GET /api/devtools/ports.
type PortSnapshot struct {
	ScannedAt    int64           `json:"scanned_at"`
	HostOS       string          `json:"host_os"`
	Listeners    []ListeningPort `json:"listeners"`
	Sentinel     []SentinelSlot  `json:"sentinel"`
	FerryPorts   []int           `json:"ferry_ports"`
	TotalCount   int             `json:"total_count"`
	ExposedCount int             `json:"exposed_count"`
	Warning      string          `json:"warning,omitempty"`
}

// ScanOptions configures port scanning and stop-process safety guardrails.
type ScanOptions struct {
	FerryPorts    []int
	SentinelPorts []int
	SelfPID       int
	AllowedUID    int // >= 0: when running as root, only allow stopping processes with this UID
	RunningAsRoot bool
}

// ScanListeningPorts enumerates active local TCP LISTEN sockets and matches SentinelPorts.
func ScanListeningPorts(ctx context.Context, opts ScanOptions) (PortSnapshot, error) {
	if opts.SelfPID <= 0 {
		opts.SelfPID = os.Getpid()
	}
	raw, warn, err := scanPlatformListeningPorts(ctx)
	snap := PortSnapshot{
		ScannedAt:  time.Now().UnixMilli(),
		HostOS:     runtime.GOOS,
		Listeners:  []ListeningPort{},
		Sentinel:   []SentinelSlot{},
		FerryPorts: dedupSortedInts(opts.FerryPorts),
		Warning:    warn,
	}
	if err != nil {
		return snap, err
	}

	ferryPortSet := make(map[int]bool, len(opts.FerryPorts))
	for _, p := range opts.FerryPorts {
		if p > 0 {
			ferryPortSet[p] = true
		}
	}
	watchSet := make(map[int]bool, len(opts.SentinelPorts))
	for _, p := range opts.SentinelPorts {
		if p > 0 && p <= 65535 {
			watchSet[p] = true
		}
	}

	seen := make(map[string]bool, len(raw))
	out := make([]ListeningPort, 0, len(raw))
	byPort := make(map[int][]ListeningPort)

	for _, item := range raw {
		if item.Port <= 0 || item.Port > 65535 {
			continue
		}
		key := fmt.Sprintf("%d|%s|%s|%d", item.Port, item.Protocol, item.Address, item.PID)
		if seen[key] {
			continue
		}
		seen[key] = true

		item.Exposed = isExposedAddress(item.Address)
		item.Watched = watchSet[item.Port]
		annotatePortSafety(&item, ferryPortSet, opts)
		if item.Exposed {
			snap.ExposedCount++
		}
		out = append(out, item)
		byPort[item.Port] = append(byPort[item.Port], item)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Watched != out[j].Watched {
			return out[i].Watched
		}
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		if out[i].PID != out[j].PID {
			return out[i].PID < out[j].PID
		}
		return out[i].Address < out[j].Address
	})

	snap.Listeners = out
	snap.TotalCount = len(out)

	watchedPorts := dedupSortedInts(opts.SentinelPorts)
	for _, wp := range watchedPorts {
		listeners := byPort[wp]
		status := "free"
		if len(listeners) > 0 {
			status = "occupied"
		}
		snap.Sentinel = append(snap.Sentinel, SentinelSlot{
			Port:      wp,
			Status:    status,
			Listeners: listeners,
		})
	}
	return snap, nil
}

// StopProcessOnPort gracefully (or forcefully) stops the process listening on (pid, port)
// after re-verifying live ownership and strict protection boundaries to prevent TOCTOU or
// accidental termination of Ferry or system daemons.
func StopProcessOnPort(ctx context.Context, pid int, port int, force bool, opts ScanOptions) (ListeningPort, error) {
	var zero ListeningPort
	if pid <= 1 {
		return zero, fmt.Errorf("拒绝终止系统核心进程 (PID %d)", pid)
	}
	if port <= 0 || port > 65535 {
		return zero, fmt.Errorf("无效端口号: %d", port)
	}
	if opts.SelfPID <= 0 {
		opts.SelfPID = os.Getpid()
	}
	if pid == opts.SelfPID || pid == os.Getpid() {
		return zero, fmt.Errorf("拒绝终止 Ferry 自身进程")
	}

	snap, err := ScanListeningPorts(ctx, opts)
	if err != nil {
		return zero, fmt.Errorf("校验进程监听状态失败: %w", err)
	}

	var matched *ListeningPort
	for i := range snap.Listeners {
		l := &snap.Listeners[i]
		if l.PID == pid && l.Port == port {
			matched = l
			break
		}
	}
	if matched == nil {
		return zero, fmt.Errorf("进程 PID %d 当前未监听端口 :%d（可能已退出或变更）", pid, port)
	}
	if matched.Protected {
		reason := matched.ProtectReason
		if reason == "" {
			reason = "受保护进程"
		}
		return *matched, fmt.Errorf("已拦截终止操作：%s", reason)
	}
	// Extra defense: also check whether ANY other listener owned by this same PID is protected (e.g. Ferry or system)
	for i := range snap.Listeners {
		l := &snap.Listeners[i]
		if l.PID == pid && l.Protected {
			return *l, fmt.Errorf("已拦截终止操作：PID %d 同时承载受保护端口 :%d（%s）", pid, l.Port, l.ProtectReason)
		}
	}

	// Capture live process identity (UID + start time) and re-verify immediately before signaling to close PID-reuse TOCTOU.
	id1, ok1 := readProcessIdentity(pid)
	if ok1 {
		if opts.RunningAsRoot && (opts.AllowedUID <= 0 || id1.UID <= 0 || id1.UID != opts.AllowedUID) {
			return *matched, fmt.Errorf("已拦截终止操作：进程属主校验未通过 (uid=%d)", id1.UID)
		}
		if matched.UID >= 0 && id1.UID >= 0 && id1.UID != matched.UID {
			return *matched, fmt.Errorf("已拦截终止操作：进程 PID %d 属主发生变化，疑似 PID 复用", pid)
		}
	} else if opts.RunningAsRoot {
		return *matched, fmt.Errorf("已拦截终止操作：无法确认 PID %d 的实时属主与启动时间", pid)
	}

	if id2, ok2 := readProcessIdentity(pid); ok1 && (!ok2 || id2.UID != id1.UID || (id1.StartTime != "" && id2.StartTime != id1.StartTime)) {
		return *matched, fmt.Errorf("已拦截终止操作：PID %d 已退出或被新进程复用", pid)
	}

	if err := terminatePlatformProcess(pid, force); err != nil {
		return *matched, err
	}
	return *matched, nil
}

func isExposedAddress(addr string) bool {
	a := strings.TrimSpace(strings.Trim(addr, "[]"))
	if a == "" || a == "*" || a == "0.0.0.0" || a == "::" {
		return true
	}
	if strings.EqualFold(a, "localhost") {
		return false
	}
	if ip, err := netip.ParseAddr(a); err == nil {
		return !ip.IsLoopback()
	}
	return false
}

var protectedSystemProcesses = map[string]bool{
	"launchd":            true,
	"systemd":            true,
	"init":               true,
	"kernel_task":        true,
	"windowserver":       true,
	"loginwindow":        true,
	"mdnsresponder":      true,
	"configd":            true,
	"controlcenter":      true,
	"systemuiserver":     true,
	"dock":               true,
	"finder":             true,
	"sshd":               true,
	"sharingd":           true,
	"rapportd":           true,
	"airplayxpchelper":   true,
	"bluetoothd":         true,
	"coreaudiod":         true,
	"networkd":           true,
	"system":             true,
	"svchost.exe":        true,
	"lsass.exe":          true,
	"services.exe":       true,
	"wininit.exe":        true,
}

func annotatePortSafety(item *ListeningPort, ferryPorts map[int]bool, opts ScanOptions) {
	procLower := strings.ToLower(strings.TrimSpace(item.Process))
	cmdLower := strings.ToLower(strings.TrimSpace(item.Command))

	isFerryProc := item.PID == opts.SelfPID ||
		item.PID == os.Getpid() ||
		procLower == "ferry" ||
		strings.Contains(cmdLower, "ferry.app/contents/macos/ferry") ||
		strings.Contains(cmdLower, "/ferry serve") ||
		ferryPorts[item.Port]

	item.IsFerry = isFerryProc
	item.Category = classifyPort(item.Port, procLower, cmdLower, isFerryProc)

	switch {
	case isFerryProc:
		item.Protected = true
		item.ProtectReason = "Ferry 核心代理或工作台进程"
	case item.PID <= 1:
		item.Protected = true
		item.ProtectReason = "系统根进程"
	case protectedSystemProcesses[procLower]:
		item.Protected = true
		item.ProtectReason = "操作系统关键守护进程"
	case strings.HasPrefix(cmdLower, "/system/") ||
		strings.HasPrefix(cmdLower, "/usr/libexec/") ||
		strings.HasPrefix(cmdLower, "/sbin/") ||
		strings.HasPrefix(cmdLower, "/usr/sbin/"):
		item.Protected = true
		item.ProtectReason = "系统目录核心服务"
	case opts.RunningAsRoot:
		// Strict privilege isolation (fail-closed): when Ferry LaunchDaemon runs as root,
		// NEVER kill UID 0, another OS user, or any process when AllowedUID cannot be verified.
		if opts.AllowedUID <= 0 {
			item.Protected = true
			item.ProtectReason = "无法确认当前桌面用户身份，已拒绝 root 权限下的进程终止"
		} else if item.UID == 0 || strings.EqualFold(item.User, "root") || strings.HasPrefix(item.User, "_") {
			item.Protected = true
			item.ProtectReason = "系统/root 权限进程，禁止从面板直接终止"
		} else if item.UID < 0 {
			item.Protected = true
			item.ProtectReason = "无法确认进程所属用户"
		} else if item.UID != opts.AllowedUID {
			item.Protected = true
			item.ProtectReason = "非当前桌面用户所属进程"
		}
	}
}

func classifyPort(port int, procLower, cmdLower string, isFerry bool) string {
	if isFerry {
		return "ferry"
	}
	if protectedSystemProcesses[procLower] ||
		strings.HasPrefix(cmdLower, "/system/") ||
		strings.HasPrefix(cmdLower, "/usr/libexec/") {
		return "system"
	}
	switch {
	case strings.Contains(procLower, "mysql") ||
		strings.Contains(procLower, "postgres") ||
		strings.Contains(procLower, "redis") ||
		strings.Contains(procLower, "mongo") ||
		strings.Contains(procLower, "mariadb") ||
		strings.Contains(procLower, "starrocks") ||
		strings.Contains(procLower, "clickhouse") ||
		port == 3306 || port == 5432 || port == 6379 || port == 27017 || port == 9030:
		return "database"
	case strings.Contains(procLower, "nginx") ||
		strings.Contains(procLower, "caddy") ||
		strings.Contains(procLower, "httpd") ||
		strings.Contains(procLower, "apache") ||
		strings.Contains(procLower, "traefik") ||
		strings.Contains(procLower, "envoy") ||
		port == 80 || port == 443:
		return "web"
	case strings.Contains(procLower, "node") ||
		strings.Contains(procLower, "vite") ||
		strings.Contains(procLower, "bun") ||
		strings.Contains(procLower, "deno") ||
		strings.Contains(procLower, "python") ||
		strings.Contains(procLower, "ruby") ||
		strings.Contains(procLower, "java") ||
		strings.Contains(procLower, "go") ||
		strings.Contains(procLower, "php") ||
		strings.Contains(procLower, "uvicorn") ||
		strings.Contains(procLower, "gunicorn") ||
		strings.Contains(procLower, "docker") ||
		strings.Contains(procLower, "orbstack") ||
		strings.Contains(procLower, "qemu") ||
		(port >= 3000 && port <= 9999):
		return "dev"
	default:
		return "other"
	}
}

func dedupSortedInts(in []int) []int {
	if len(in) == 0 {
		return []int{}
	}
	seen := make(map[int]bool, len(in))
	out := make([]int, 0, len(in))
	for _, v := range in {
		if v > 0 && v <= 65535 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Ints(out)
	return out
}

func splitHostPortToken(raw string) (addr string, port int, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0, false
	}
	// lsof may format as "127.0.0.1:8080", "*:3000", "[::1]:5173", "[::]:80", "127.0.0.1:80->..."
	if arrow := strings.Index(s, "->"); arrow >= 0 {
		s = s[:arrow]
	}
	lastColon := strings.LastIndexByte(s, ':')
	if lastColon < 0 || lastColon == len(s)-1 {
		return "", 0, false
	}
	p, err := strconv.Atoi(s[lastColon+1:])
	if err != nil || p <= 0 || p > 65535 {
		return "", 0, false
	}
	a := strings.Trim(s[:lastColon], "[]")
	if a == "" {
		a = "*"
	}
	return a, p, true
}

func truncateCommand(cmd string, maxLen int) string {
	cmd = strings.TrimSpace(cmd)
	if len(cmd) <= maxLen {
		return cmd
	}
	return cmd[:maxLen] + "…"
}

// ResolveOwnerUID returns the POSIX UID owning path (or -1 on non-Unix / error).
func ResolveOwnerUID(dirPath string) int {
	return resolvePathOwnerUID(filepath.Clean(dirPath))
}
