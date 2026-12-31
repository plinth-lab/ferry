package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) detectLocalProxyPort() int {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(defaultDaemonBase + "/api/status")
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	var st struct {
		Settings struct {
			MixedPort int `json:"mixed_port"`
		} `json:"settings"`
	}
	if json.NewDecoder(resp.Body).Decode(&st) == nil {
		return st.Settings.MixedPort
	}
	return 0
}

func downloadWithProxyFallback(rawURL string, proxyPort int) (*http.Response, error) {
	tryOnce := func(port int) (*http.Response, error) {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		if port > 0 {
			if pu, err := url.Parse(fmt.Sprintf("http:"+"//127.0.0.1:%d", port)); err == nil {
				tr.Proxy = http.ProxyURL(pu)
			}
		}
		client := &http.Client{Transport: tr, Timeout: 5 * time.Minute}
		req, err := http.NewRequest(http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Ferry-Desktop-Updater")
		return client.Do(req)
	}
	if proxyPort > 0 {
		if resp, err := tryOnce(proxyPort); err == nil {
			return resp, nil
		}
	}
	return tryOnce(0)
}

// ApplyDesktopUpdate downloads Ferry-desktop-darwin-<arch>.tar.gz from GitHub Releases via local proxy,
// verifies SHA256, strips any macOS quarantine xattr, atomically swaps Ferry.app, and relaunches itself.
func (a *App) ApplyDesktopUpdate(downloadURL, expectedSHA256 string) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", fmt.Errorf("当前平台请从 GitHub Releases 页面手动更新桌面端")
	}
	downloadURL = strings.TrimSpace(downloadURL)
	if downloadURL == "" {
		return "", fmt.Errorf("缺少桌面端下载地址")
	}

	proxyPort := a.detectLocalProxyPort()
	resp, err := downloadWithProxyFallback(downloadURL, proxyPort)
	if err != nil {
		return "", fmt.Errorf("下载桌面端更新包失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("下载桌面端更新包返回 HTTP %d", resp.StatusCode)
	}

	tmpDir, err := os.MkdirTemp("", "ferry-app-update-*")
	if err != nil {
		return "", err
	}
	archivePath := filepath.Join(tmpDir, "Ferry.app.tar.gz")
	f, err := os.OpenFile(archivePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", err
	}
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, 200<<20)); err != nil {
		_ = f.Close()
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("写入桌面端压缩包失败: %w", err)
	}
	_ = f.Close()

	actualHash := hex.EncodeToString(hasher.Sum(nil))
	if exp := strings.ToLower(strings.TrimSpace(expectedSHA256)); exp != "" && actualHash != exp {
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("桌面端 SHA256 校验失败（期望 %s，实际 %s）", exp[:12], actualHash[:12])
	}

	extractDir := filepath.Join(tmpDir, "extracted")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", err
	}
	if out, err := exec.Command("tar", "-xzf", archivePath, "-C", extractDir).CombinedOutput(); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("解压 Ferry.app 失败: %w: %s", err, strings.TrimSpace(string(out)))
	}

	stagedApp := filepath.Join(extractDir, "Ferry.app")
	if _, err := os.Stat(stagedApp); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("更新包中未找到 Ferry.app")
	}

	_ = exec.Command("xattr", "-dr", "com.apple.quarantine", stagedApp).Run()

	targetApp := "/Applications/Ferry.app"
	if exe, err := os.Executable(); err == nil {
		if idx := strings.Index(exe, ".app/"); idx > 0 {
			cand := exe[:idx+4]
			if strings.HasSuffix(cand, "Ferry.app") {
				targetApp = cand
			}
		}
	}

	backupApp := targetApp + ".old"
	_ = os.RemoveAll(backupApp)
	if _, err := os.Stat(targetApp); err == nil {
		if err := os.Rename(targetApp, backupApp); err != nil {
			_ = os.RemoveAll(tmpDir)
			return "", fmt.Errorf("无权替换 %s: %w", targetApp, err)
		}
	}
	if err := os.Rename(stagedApp, targetApp); err != nil {
		if out, cpErr := exec.Command("ditto", stagedApp, targetApp).CombinedOutput(); cpErr != nil {
			_ = os.Rename(backupApp, targetApp)
			_ = os.RemoveAll(tmpDir)
			return "", fmt.Errorf("安装新版 Ferry.app 失败: %w: %s", cpErr, strings.TrimSpace(string(out)))
		}
	}
	_ = exec.Command("xattr", "-dr", "com.apple.quarantine", targetApp).Run()
	_ = os.RemoveAll(backupApp)
	_ = os.RemoveAll(tmpDir)

	relaunchScript := fmt.Sprintf("sleep 1; open -n %q", targetApp)
	_ = exec.Command("/bin/sh", "-c", relaunchScript).Start()
	go func() {
		time.Sleep(300 * time.Millisecond)
		a.forceQuit.Store(true)
		if a.ctx != nil {
			wailsruntime.Quit(a.ctx)
		}
	}()
	return "桌面端已校验替换，正在自动重启 Ferry.app...", nil
}
