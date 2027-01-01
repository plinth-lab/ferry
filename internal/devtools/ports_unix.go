//go:build !windows

package devtools

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type psProcInfo struct {
	PPID    int
	UID     int
	User    string
	Command string
}

func resolvePathOwnerUID(path string) int {
	info, err := os.Stat(path)
	if err != nil {
		return -1
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return -1
	}
	return int(st.Uid)
}

func scanPlatformListeningPorts(ctx context.Context) ([]ListeningPort, string, error) {
	scanCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	// Primary: lsof machine-readable field mode (available natively on macOS and common Linux hosts)
	if lsofBin, err := exec.LookPath("lsof"); err == nil {
		cmd := exec.CommandContext(scanCtx, lsofBin, "-nP", "-iTCP", "-sTCP:LISTEN", "-F", "pcuLntP")
		out, runErr := cmd.Output()
		// Note: lsof exits with code 1 when there are 0 listening sockets or partial permission skips
		if len(out) > 0 || runErr == nil {
			items := parseLsofMachineOutput(out)
			enrichWithPS(scanCtx, items)
			return items, "", nil
		}
	}

	// Fallback on Linux: ss -H -ltnp
	if ssBin, err := exec.LookPath("ss"); err == nil {
		cmd := exec.CommandContext(scanCtx, ssBin, "-H", "-ltnp")
		out, runErr := cmd.Output()
		if len(out) > 0 || runErr == nil {
			items := parseSSOutput(out)
			enrichWithPS(scanCtx, items)
			return items, "", nil
		}
	}

	return nil, "系统未找到 lsof 或 ss 命令，无法扫描监听端口", nil
}

// parseLsofMachineOutput parses `lsof -nP -iTCP -sTCP:LISTEN -F pcuLntP`.
func parseLsofMachineOutput(data []byte) []ListeningPort {
	var out []ListeningPort
	var curPID int
	var curProc string
	var curUser string
	var curUID = -1
	var curType string
	var curProto string

	flushFD := func(addrToken string) {
		addr, port, ok := splitHostPortToken(addrToken)
		if !ok || curPID <= 0 {
			return
		}
		proto := "tcp"
		if strings.EqualFold(curType, "IPv6") || strings.Contains(addr, ":") {
			proto = "tcp6"
		}
		if curProto != "" && !strings.EqualFold(curProto, "TCP") {
			return
		}
		out = append(out, ListeningPort{
			Port:     port,
			Protocol: proto,
			Address:  addr,
			PID:      curPID,
			Process:  curProc,
			User:     curUser,
			UID:      curUID,
		})
	}

	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := sc.Text()
		if len(line) < 2 {
			continue
		}
		tag := line[0]
		val := line[1:]
		switch tag {
		case 'p':
			curPID, _ = strconv.Atoi(val)
			curProc = ""
			curUser = ""
			curUID = -1
			curType = ""
			curProto = ""
		case 'c':
			curProc = val
		case 'u':
			if uid, err := strconv.Atoi(val); err == nil {
				curUID = uid
			}
		case 'L':
			curUser = val
		case 'f':
			curType = ""
			curProto = ""
		case 't':
			curType = val
		case 'P':
			curProto = val
		case 'n':
			flushFD(val)
		}
	}
	return out
}

// parseSSOutput parses `ss -H -ltnp` on Linux.
func parseSSOutput(data []byte) []ListeningPort {
	var out []ListeningPort
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		localToken := fields[3]
		addr, port, ok := splitHostPortToken(localToken)
		if !ok {
			continue
		}
		proto := "tcp"
		if strings.Contains(addr, ":") {
			proto = "tcp6"
		}
		pid := 0
		proc := ""
		if len(fields) >= 6 {
			usersPart := strings.Join(fields[5:], " ")
			if i1 := strings.Index(usersPart, `("`); i1 >= 0 {
				rest := usersPart[i1+2:]
				if i2 := strings.IndexByte(rest, '"'); i2 >= 0 {
					proc = rest[:i2]
				}
			}
			if idx := strings.Index(usersPart, "pid="); idx >= 0 {
				rest := usersPart[idx+4:]
				end := 0
				for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
					end++
				}
				pid, _ = strconv.Atoi(rest[:end])
			}
		}
		out = append(out, ListeningPort{
			Port:     port,
			Protocol: proto,
			Address:  addr,
			PID:      pid,
			Process:  proc,
			UID:      -1,
		})
	}
	return out
}

func enrichWithPS(ctx context.Context, items []ListeningPort) {
	if len(items) == 0 {
		return
	}
	pidSet := make(map[int]struct{}, len(items))
	pidArgs := make([]string, 0, len(items))
	for _, it := range items {
		if it.PID > 0 {
			if _, ok := pidSet[it.PID]; !ok {
				pidSet[it.PID] = struct{}{}
				pidArgs = append(pidArgs, strconv.Itoa(it.PID))
			}
		}
	}
	if len(pidArgs) == 0 {
		return
	}
	cmd := exec.CommandContext(ctx, "ps", "-o", "pid=,ppid=,uid=,user=,args=", "-p", strings.Join(pidArgs, ","))
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return
	}
	infoMap := parsePSOutput(out)
	for i := range items {
		if pi, ok := infoMap[items[i].PID]; ok {
			items[i].PPID = pi.PPID
			if items[i].UID < 0 {
				items[i].UID = pi.UID
			}
			if items[i].User == "" {
				items[i].User = pi.User
			}
			items[i].Command = truncateCommand(pi.Command, 240)
			if items[i].Process == "" && pi.Command != "" {
				parts := strings.Fields(pi.Command)
				if len(parts) > 0 {
					tok := parts[0]
					if slash := strings.LastIndexByte(tok, '/'); slash >= 0 {
						tok = tok[slash+1:]
					}
					items[i].Process = tok
				}
			}
		}
	}
}

func parsePSOutput(data []byte) map[int]psProcInfo {
	out := make(map[int]psProcInfo)
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		// Split first 4 whitespace columns: pid ppid uid user <rest of args>
		var cols [4]string
		rest := line
		valid := true
		for i := 0; i < 4; i++ {
			rest = strings.TrimLeft(rest, " \t")
			sp := strings.IndexAny(rest, " \t")
			if sp < 0 {
				valid = false
				break
			}
			cols[i] = rest[:sp]
			rest = rest[sp+1:]
		}
		if !valid {
			continue
		}
		pid, err1 := strconv.Atoi(cols[0])
		ppid, err2 := strconv.Atoi(cols[1])
		uid, err3 := strconv.Atoi(cols[2])
		if err1 != nil || err2 != nil || err3 != nil || pid <= 0 {
			continue
		}
		out[pid] = psProcInfo{
			PPID:    ppid,
			UID:     uid,
			User:    cols[3],
			Command: strings.TrimSpace(rest),
		}
	}
	return out
}

func terminatePlatformProcess(pid int, force bool) error {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	if err := syscall.Kill(pid, sig); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if errors.Is(err, syscall.EPERM) {
			return fmt.Errorf("权限不足，无法终止进程 PID %d", pid)
		}
		return fmt.Errorf("向进程 PID %d 发送信号失败: %w", pid, err)
	}

	// Wait briefly to confirm clean exit (non-blocking if process ignores SIGTERM)
	deadline := time.Now().Add(1200 * time.Millisecond)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return nil
		}
		time.Sleep(60 * time.Millisecond)
	}
	return nil
}


type processIdentity struct {
	UID       int
	StartTime string
}

func readProcessIdentity(pid int) (processIdentity, bool) {
	if pid <= 1 {
		return processIdentity{UID: -1}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-o", "uid=,lstart=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return processIdentity{UID: -1}, false
	}
	line := strings.TrimSpace(string(out))
	if line == "" {
		return processIdentity{UID: -1}, false
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return processIdentity{UID: -1}, false
	}
	uid, err := strconv.Atoi(fields[0])
	if err != nil {
		return processIdentity{UID: -1}, false
	}
	start := ""
	if len(fields) > 1 {
		start = strings.Join(fields[1:], " ")
	}
	return processIdentity{UID: uid, StartTime: start}, true
}
