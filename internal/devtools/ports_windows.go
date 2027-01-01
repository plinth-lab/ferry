//go:build windows

package devtools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func resolvePathOwnerUID(_ string) int {
	return -1
}

func scanPlatformListeningPorts(ctx context.Context) ([]ListeningPort, string, error) {
	scanCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	out, err := exec.CommandContext(scanCtx, "netstat", "-ano", "-p", "tcp").Output()
	if err != nil && len(out) == 0 {
		return nil, "无法执行 netstat 扫描端口", nil
	}

	names := loadWindowsTaskNames(scanCtx)
	var items []ListeningPort
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 5 {
			continue
		}
		if !strings.EqualFold(fields[3], "LISTENING") {
			continue
		}
		addr, port, ok := splitHostPortToken(fields[1])
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(fields[4])
		if err != nil || pid <= 0 {
			continue
		}
		proto := "tcp"
		if strings.Contains(addr, ":") {
			proto = "tcp6"
		}
		items = append(items, ListeningPort{
			Port:     port,
			Protocol: proto,
			Address:  addr,
			PID:      pid,
			Process:  names[pid],
			UID:      -1,
		})
	}
	return items, "", nil
}

func loadWindowsTaskNames(ctx context.Context) map[int]string {
	out, err := exec.CommandContext(ctx, "tasklist", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return nil
	}
	r := csv.NewReader(bytes.NewReader(out))
	rows, err := r.ReadAll()
	if err != nil {
		return nil
	}
	m := make(map[int]string, len(rows))
	for _, row := range rows {
		if len(row) >= 2 {
			if pid, err := strconv.Atoi(strings.TrimSpace(row[1])); err == nil {
				m[pid] = strings.TrimSpace(row[0])
			}
		}
	}
	return m
}

func terminatePlatformProcess(pid int, force bool) error {
	args := []string{"/PID", strconv.Itoa(pid)}
	if force {
		args = append(args, "/F")
	}
	out, err := exec.Command("taskkill", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("终止进程 PID %d 失败: %s", pid, strings.TrimSpace(string(out)))
	}
	return nil
}


type processIdentity struct {
	UID       int
	StartTime string
}

func readProcessIdentity(_ int) (processIdentity, bool) {
	return processIdentity{UID: -1}, false
}
