package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func ferryCACertPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "ferry", "ca", "ferry-ca.crt"), nil
}

func readCertCommonName(certPath string) string {
	raw, err := os.ReadFile(certPath)
	if err != nil {
		return ""
	}
	blk, _ := pem.Decode(raw)
	if blk == nil {
		return ""
	}
	cert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cert.Subject.CommonName)
}

func loginKeychainPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	p := filepath.Join(home, "Library", "Keychains", "login.keychain-db")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return filepath.Join(home, "Library", "Keychains", "login.keychain")
}

// CheckCATrusted checks whether the local Ferry Root CA is trusted by macOS (user or admin trust domain).
func (a *App) CheckCATrusted() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	certPath, err := ferryCACertPath()
	if err != nil {
		return false
	}
	if _, err := os.Stat(certPath); err != nil {
		return false
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Primary check: macOS SSL policy verification against both user & system trust stores
	if exec.CommandContext(ctx, "security", "verify-cert", "-c", certPath, "-p", "ssl").Run() == nil {
		return true
	}

	// Fallback check: inspect user & admin trust settings for the certificate's exact CN
	cn := readCertCommonName(certPath)
	if cn == "" {
		cn = "Ferry Local Root CA"
	}
	for _, args := range [][]string{{"dump-trust-settings"}, {"dump-trust-settings", "-d"}} {
		out, err := exec.CommandContext(ctx, "security", args...).CombinedOutput()
		if err == nil && strings.Contains(string(out), cn) && strings.Contains(string(out), "TrustRoot") {
			return true
		}
	}
	return false
}

// TrustRootCA installs and trusts ~/.config/ferry/ca/ferry-ca.crt into the user's macOS login keychain.
// Importantly, it invokes `security add-trusted-cert` directly (without wrapping in `osascript with administrator
// privileges`) to avoid macOS SecurityAgent / authtrampoline nested-authorization deadlocks.
func (a *App) TrustRootCA() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", fmt.Errorf("请点击「下载证书文件」并在系统证书管理器中设为受信任的根证书颁发机构")
	}
	certPath, err := ferryCACertPath()
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(certPath); err != nil {
		return "", fmt.Errorf("未找到根证书 %s，请先启动一次抓包服务", certPath)
	}
	if a.CheckCATrusted() {
		return "Ferry 根证书已在 macOS 钥匙串中受信任，无需重复安装", nil
	}

	kc := loginKeychainPath()
	if kc == "" {
		return "", fmt.Errorf("无法定位 macOS 登录钥匙串路径")
	}

	// `security add-trusted-cert` (without -d) natively triggers macOS Touch ID / password sheet once and completes immediately.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "security", "add-trusted-cert", "-r", "trustRoot", "-p", "ssl", "-k", kc, certPath)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("等待系统钥匙串授权超时（60 秒），请重试或在弹窗中确认")
	}
	if err != nil {
		msg := strings.TrimSpace(string(out))
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "canceled") || strings.Contains(lower, "cancelled") || strings.Contains(msg, "-128") || strings.Contains(msg, "user canceled") {
			return "", fmt.Errorf("已取消钥匙串授权")
		}
		return "", fmt.Errorf("信任根证书失败: %s", msg)
	}

	return "根证书已安装并设为受信任（登录钥匙串），现在可直接点击域名旁的 🔒 解密 HTTPS", nil
}
