//go:build darwin

package sysproxy

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

func listTargetServices() ([]string, error) {
	out, err := exec.Command("networksetup", "-listallnetworkservices").Output()
	if err != nil {
		return nil, fmt.Errorf("networksetup list services: %w", err)
	}
	var candidates []string
	lines := strings.Split(string(out), "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if i == 0 || line == "" || strings.HasPrefix(line, "*") {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "tailscale") ||
			strings.Contains(lower, "bluetooth") ||
			strings.Contains(lower, "thunderbolt") ||
			strings.Contains(lower, "preloader") ||
			strings.Contains(lower, "iphone") {
			continue
		}
		candidates = append(candidates, line)
	}

	hasIP := make([]bool, len(candidates))
	var wg sync.WaitGroup
	for idx, svc := range candidates {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			hasIP[i] = serviceHasIP(name)
		}(idx, svc)
	}
	wg.Wait()

	var active []string
	var fallback []string
	for idx, svc := range candidates {
		if hasIP[idx] {
			active = append(active, svc)
		} else {
			lower := strings.ToLower(svc)
			if strings.Contains(lower, "wi-fi") || strings.Contains(lower, "ethernet") || strings.Contains(lower, "lan") {
				fallback = append(fallback, svc)
			}
		}
	}
	if len(active) > 0 {
		return active, nil
	}
	return fallback, nil
}

func serviceHasIP(service string) bool {
	out, err := exec.Command("networksetup", "-getinfo", service).Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "IP address:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "IP address:"))
			if val != "" && !strings.EqualFold(val, "none") {
				return true
			}
		}
	}
	return false
}

// Enable sets macOS HTTP, HTTPS, and SOCKS proxies on active physical network services.
// Note: -setwebproxy / -setsecurewebproxy / -setsocksfirewallproxy already enable the proxy state,
// avoiding 3 redundant SystemConfiguration lock round-trips per service.
func Enable(host string, port int, bypass []string) error {
	services, err := listTargetServices()
	if err != nil {
		return err
	}
	if len(services) == 0 {
		return fmt.Errorf("no active macOS network services found")
	}
	portStr := strconv.Itoa(port)
	var firstErr error
	for _, svc := range services {
		cmds := [][]string{
			{"-setwebproxy", svc, host, portStr},
			{"-setsecurewebproxy", svc, host, portStr},
			{"-setsocksfirewallproxy", svc, host, portStr},
		}
		if len(bypass) > 0 {
			args := append([]string{"-setproxybypassdomains", svc}, bypass...)
			cmds = append(cmds, args)
		}
		for _, args := range cmds {
			if out, err := exec.Command("networksetup", args...).CombinedOutput(); err != nil && firstErr == nil {
				firstErr = fmt.Errorf("networksetup %s (%s): %w: %s", args[0], svc, err, strings.TrimSpace(string(out)))
			}
		}
	}
	return firstErr
}

// Disable clears macOS HTTP, HTTPS, and SOCKS proxies on active physical network services.
func Disable() error {
	services, err := listTargetServices()
	if err != nil {
		return err
	}
	var firstErr error
	for _, svc := range services {
		for _, flag := range []string{"-setwebproxystate", "-setsecurewebproxystate", "-setsocksfirewallproxystate"} {
			if out, err := exec.Command("networksetup", flag, svc, "off").CombinedOutput(); err != nil && firstErr == nil {
				firstErr = fmt.Errorf("networksetup %s (%s): %w: %s", flag, svc, err, strings.TrimSpace(string(out)))
			}
		}
	}
	return firstErr
}

// Status inspects current macOS proxy state via networksetup.
func Status() (State, error) {
	st := State{Supported: true}
	services, err := listTargetServices()
	if err != nil {
		return st, err
	}
	st.Services = services
	for _, svc := range services {
		out, err := exec.Command("networksetup", "-getwebproxy", svc).Output()
		if err != nil {
			continue
		}
		var enabled bool
		var host string
		var port int
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(line, "Enabled:") {
				enabled = strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(line, "Enabled:")), "yes")
			} else if strings.HasPrefix(line, "Server:") {
				host = strings.TrimSpace(strings.TrimPrefix(line, "Server:"))
			} else if strings.HasPrefix(line, "Port:") {
				port, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Port:")))
			}
		}
		if enabled {
			st.Enabled = true
			st.Host = host
			st.Port = port
			st.Detail = fmt.Sprintf("%s -> %s:%d", svc, host, port)
			break
		}
	}
	return st, nil
}
