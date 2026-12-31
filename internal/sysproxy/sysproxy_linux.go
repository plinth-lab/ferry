//go:build linux

package sysproxy

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func hasCmd(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// Enable sets GNOME system proxy when gsettings is available.
func Enable(host string, port int, bypass []string) error {
	if !hasCmd("gsettings") {
		return fmt.Errorf("gsettings not found; on headless Linux use HTTP_PROXY/HTTPS_PROXY env vars")
	}
	portStr := strconv.Itoa(port)
	cmds := [][]string{
		{"set", "org.gnome.system.proxy", "mode", "manual"},
		{"set", "org.gnome.system.proxy.http", "host", host},
		{"set", "org.gnome.system.proxy.http", "port", portStr},
		{"set", "org.gnome.system.proxy.https", "host", host},
		{"set", "org.gnome.system.proxy.https", "port", portStr},
		{"set", "org.gnome.system.proxy.socks", "host", host},
		{"set", "org.gnome.system.proxy.socks", "port", portStr},
	}
	if len(bypass) > 0 {
		quoted := make([]string, 0, len(bypass))
		for _, b := range bypass {
			if b == "<local>" {
				continue
			}
			quoted = append(quoted, "'"+strings.ReplaceAll(b, "'", "")+"'")
		}
		if len(quoted) > 0 {
			cmds = append(cmds, []string{"set", "org.gnome.system.proxy", "ignore-hosts", "[" + strings.Join(quoted, ", ") + "]"})
		}
	}
	for _, args := range cmds {
		if out, err := exec.Command("gsettings", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("gsettings %v: %w: %s", args, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// Disable turns off GNOME system proxy.
func Disable() error {
	if !hasCmd("gsettings") {
		return nil
	}
	if out, err := exec.Command("gsettings", "set", "org.gnome.system.proxy", "mode", "none").CombinedOutput(); err != nil {
		return fmt.Errorf("gsettings disable: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Status checks GNOME system proxy state if gsettings is installed.
func Status() (State, error) {
	if !hasCmd("gsettings") {
		return State{Supported: false, Detail: "headless linux (use env HTTP_PROXY/HTTPS_PROXY)"}, nil
	}
	st := State{Supported: true}
	modeOut, err := exec.Command("gsettings", "get", "org.gnome.system.proxy", "mode").Output()
	if err != nil {
		return st, nil
	}
	mode := strings.Trim(strings.TrimSpace(string(modeOut)), "'\"")
	if mode != "manual" {
		return st, nil
	}
	st.Enabled = true
	if h, err := exec.Command("gsettings", "get", "org.gnome.system.proxy.http", "host").Output(); err == nil {
		st.Host = strings.Trim(strings.TrimSpace(string(h)), "'\"")
	}
	if p, err := exec.Command("gsettings", "get", "org.gnome.system.proxy.http", "port").Output(); err == nil {
		st.Port, _ = strconv.Atoi(strings.TrimSpace(string(p)))
	}
	st.Detail = fmt.Sprintf("gnome -> %s:%d", st.Host, st.Port)
	return st, nil
}
