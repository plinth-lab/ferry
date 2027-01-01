package devtools

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const (
	maxHostsEntries    = 2000
	maxSystemHostsSize = 256 * 1024 // 256 KiB read-only preview cap
)

// ParseHostsText parses standard /etc/hosts syntax (IP domain1 domain2 # comment)
// as well as Mihomo wildcard host patterns (*.dev.local, +.localhost, .internal).
// Returns domain->IP map, normalized entry count, or a line-numbered validation error.
func ParseHostsText(raw string) (map[string]string, error) {
	entries := make(map[string]string)
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for idx, line := range lines {
		lineNo := idx + 1
		if pos := strings.IndexByte(line, '#'); pos >= 0 {
			line = line[:pos]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil, fmt.Errorf("第 %d 行格式无效：需要「IP 域名」（实际：%q）", lineNo, line)
		}
		ipStr := fields[0]
		addr, err := netip.ParseAddr(ipStr)
		if err != nil {
			// Also support "domain IP" shorthand if second field is a valid IP and len==2
			if len(fields) == 2 {
				if addr2, err2 := netip.ParseAddr(fields[1]); err2 == nil {
					host := strings.ToLower(strings.TrimSpace(fields[0]))
					if err := validateHostPattern(host); err != nil {
						return nil, fmt.Errorf("第 %d 行域名无效：%w", lineNo, err)
					}
					entries[host] = addr2.String()
					if len(entries) > maxHostsEntries {
						return nil, fmt.Errorf("Hosts 条目数超过上限（%d）", maxHostsEntries)
					}
					continue
				}
			}
			return nil, fmt.Errorf("第 %d 行 IP 地址无效：%q", lineNo, ipStr)
		}
		normIP := addr.String()
		for _, rawHost := range fields[1:] {
			host := strings.ToLower(strings.TrimSpace(rawHost))
			if err := validateHostPattern(host); err != nil {
				return nil, fmt.Errorf("第 %d 行域名 %q 无效：%w", lineNo, rawHost, err)
			}
			entries[host] = normIP
			if len(entries) > maxHostsEntries {
				return nil, fmt.Errorf("Hosts 条目数超过上限（%d）", maxHostsEntries)
			}
		}
	}
	return entries, nil
}

// ValidateHostsEntries cleans and validates a domain->IP map.
func ValidateHostsEntries(in map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(in))
	for k, v := range in {
		host := strings.ToLower(strings.TrimSpace(k))
		ipStr := strings.TrimSpace(v)
		if host == "" && ipStr == "" {
			continue
		}
		if host == "" || ipStr == "" {
			return nil, fmt.Errorf("Hosts 条目缺少域名或 IP（%q -> %q）", k, v)
		}
		if err := validateHostPattern(host); err != nil {
			return nil, fmt.Errorf("域名 %q 无效：%w", host, err)
		}
		addr, err := netip.ParseAddr(ipStr)
		if err != nil {
			return nil, fmt.Errorf("域名 %q 对应的 IP %q 无效", host, ipStr)
		}
		out[host] = addr.String()
		if len(out) > maxHostsEntries {
			return nil, fmt.Errorf("Hosts 条目数超过上限（%d）", maxHostsEntries)
		}
	}
	return out, nil
}

func validateHostPattern(host string) error {
	if host == "" {
		return fmt.Errorf("不能为空")
	}
	if len(host) > 253 {
		return fmt.Errorf("长度超过 253 字符")
	}
	if strings.ContainsAny(host, " \t\r\n/\\:?#@[]") {
		return fmt.Errorf("包含非法字符")
	}
	// Allow Mihomo wildcard prefixes: "*.", "+.", "."
	trimmed := host
	switch {
	case strings.HasPrefix(trimmed, "*."):
		trimmed = trimmed[2:]
	case strings.HasPrefix(trimmed, "+."):
		trimmed = trimmed[2:]
	case strings.HasPrefix(trimmed, "."):
		trimmed = trimmed[1:]
	}
	if trimmed == "" {
		return fmt.Errorf("通配符缺少根域名")
	}
	labels := strings.Split(trimmed, ".")
	for _, lb := range labels {
		if lb == "" || len(lb) > 63 {
			return fmt.Errorf("标签格式无效")
		}
		if lb == "*" {
			continue
		}
		for i := 0; i < len(lb); i++ {
			c := lb[i]
			isAlphaNum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
			if !isAlphaNum && c != '-' && c != '_' {
				return fmt.Errorf("包含不支持的字符 %q", c)
			}
		}
	}
	return nil
}

// FormatHostsText renders a domain->IP map into clean standard hosts text sorted by domain.
func FormatHostsText(entries map[string]string) string {
	if len(entries) == 0 {
		return ""
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for i, host := range keys {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(entries[host])
		sb.WriteString("  ")
		sb.WriteString(host)
	}
	return sb.String()
}

// SystemHostsInfo holds a read-only preview of the OS hosts file.
type SystemHostsInfo struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	EntryCount int   `json:"entry_count"`
	Truncated bool   `json:"truncated,omitempty"`
	Error     string `json:"error,omitempty"`
}

// SystemHostsPath returns the OS system hosts path.
func SystemHostsPath() string {
	if runtime.GOOS == "windows" {
		root := os.Getenv("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		return filepath.Join(root, "System32", "drivers", "etc", "hosts")
	}
	return "/etc/hosts"
}

// ReadSystemHosts reads the OS hosts file read-only for preview in the console.
func ReadSystemHosts() SystemHostsInfo {
	p := SystemHostsPath()
	info := SystemHostsInfo{Path: p}
	raw, err := os.ReadFile(p)
	if err != nil {
		info.Error = err.Error()
		return info
	}
	if len(raw) > maxSystemHostsSize {
		raw = raw[:maxSystemHostsSize]
		info.Truncated = true
	}
	info.Content = string(raw)
	if parsed, err := ParseHostsText(info.Content); err == nil {
		info.EntryCount = len(parsed)
	} else {
		// Count non-comment lines with >=2 fields on best effort
		cnt := 0
		for _, ln := range strings.Split(info.Content, "\n") {
			if pos := strings.IndexByte(ln, '#'); pos >= 0 {
				ln = ln[:pos]
			}
			if len(strings.Fields(strings.TrimSpace(ln))) >= 2 {
				cnt++
			}
		}
		info.EntryCount = cnt
	}
	return info
}

// NewHostsProfileID generates a compact stable ID for a new HostsProfile.
func NewHostsProfileID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "hp-" + hex.EncodeToString(b[:])
}
