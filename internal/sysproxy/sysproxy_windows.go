//go:build windows

package sysproxy

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

const regKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`

func notifyWinINet() {
	wininet := syscall.NewLazyDLL("wininet.dll")
	proc := wininet.NewProc("InternetSetOptionW")
	const (
		internetOptionSettingsChanged = 39
		internetOptionRefresh         = 37
	)
	_, _, _ = proc.Call(0, internetOptionSettingsChanged, 0, 0)
	_, _, _ = proc.Call(0, internetOptionRefresh, 0, 0)
}

func runReg(args ...string) (string, error) {
	cmd := exec.Command("reg", args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Enable sets Windows HKCU Internet Settings proxy without Administrator privileges.
func Enable(host string, port int, bypass []string) error {
	server := fmt.Sprintf("%s:%d", host, port)
	override := strings.Join(bypass, ";")
	if override == "" {
		override = "localhost;127.*;10.*;172.16.*;192.168.*;<local>"
	}
	steps := [][]string{
		{"add", regKey, "/v", "ProxyEnable", "/t", "REG_DWORD", "/d", "1", "/f"},
		{"add", regKey, "/v", "ProxyServer", "/t", "REG_SZ", "/d", server, "/f"},
		{"add", regKey, "/v", "ProxyOverride", "/t", "REG_SZ", "/d", override, "/f"},
	}
	for _, args := range steps {
		if out, err := runReg(args...); err != nil {
			return fmt.Errorf("reg %v: %w: %s", args, err, strings.TrimSpace(out))
		}
	}
	notifyWinINet()
	return nil
}

// Disable turns off Windows HKCU Internet Settings proxy.
func Disable() error {
	if out, err := runReg("add", regKey, "/v", "ProxyEnable", "/t", "REG_DWORD", "/d", "0", "/f"); err != nil {
		return fmt.Errorf("reg disable proxy: %w: %s", err, strings.TrimSpace(out))
	}
	notifyWinINet()
	return nil
}

// Status reads Windows HKCU Internet Settings proxy status.
func Status() (State, error) {
	st := State{Supported: true}
	out, err := runReg("query", regKey, "/v", "ProxyEnable")
	if err != nil {
		return st, nil
	}
	if strings.Contains(out, "0x1") {
		st.Enabled = true
	}
	if srvOut, err := runReg("query", regKey, "/v", "ProxyServer"); err == nil {
		for _, line := range strings.Split(srvOut, "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 3 && fields[0] == "ProxyServer" {
				val := fields[2]
				parts := strings.Split(val, ":")
				if len(parts) == 2 {
					st.Host = parts[0]
					st.Port, _ = strconv.Atoi(parts[1])
				}
				st.Detail = "wininet -> " + val
			}
		}
	}
	return st, nil
}
