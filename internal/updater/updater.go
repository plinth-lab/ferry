package updater

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const DefaultRepo = "plinth-lab/ferry"

// AssetInfo describes a downloadable release asset for the current platform.
type AssetInfo struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
}

// CheckResult is returned by Check against GitHub Releases.
type CheckResult struct {
	Repo           string     `json:"repo"`
	CurrentVersion string     `json:"current_version"`
	LatestVersion  string     `json:"latest_version"`
	HasUpdate      bool       `json:"has_update"`
	NoReleaseYet   bool       `json:"no_release_yet,omitempty"`
	ReleaseURL     string     `json:"release_url,omitempty"`
	PublishedAt    string     `json:"published_at,omitempty"`
	ReleaseNotes   string     `json:"release_notes,omitempty"`
	DaemonAsset    *AssetInfo `json:"daemon_asset,omitempty"`
	DesktopAsset   *AssetInfo `json:"desktop_asset,omitempty"`
	ChecksumsURL   string     `json:"checksums_url,omitempty"`
}

type ghRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		Size               int64  `json:"size"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// BuildHTTPClient creates an HTTP client that prefers the local Ferry mixed proxy if configured.
func BuildHTTPClient(proxyPort int, timeout time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if proxyPort > 0 {
		if pu, err := url.Parse(fmt.Sprintf("http:"+"//127.0.0.1:%d", proxyPort)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
}

func doWithFallback(ctx context.Context, reqURL string, headers map[string]string, proxyPort int, timeout time.Duration) (*http.Response, error) {
	tryOnce := func(port int) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		return BuildHTTPClient(port, timeout).Do(req)
	}
	if proxyPort > 0 {
		resp, err := tryOnce(proxyPort)
		if err == nil {
			return resp, nil
		}
	}
	return tryOnce(0)
}

// CompareSemver returns 1 if a > b, -1 if a < b, 0 if equal.
func CompareSemver(a, b string) int {
	parse := func(v string) [3]int {
		v = strings.TrimSpace(v)
		v = strings.TrimPrefix(v, "v")
		if idx := strings.IndexAny(v, "-+"); idx >= 0 {
			v = v[:idx]
		}
		parts := strings.Split(v, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			n, _ := strconv.Atoi(parts[i])
			out[i] = n
		}
		return out
	}
	pa, pb := parse(a), parse(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

// ParseChecksums parses a standard SHA256SUMS.txt file (hash  filename).
func ParseChecksums(r io.Reader) map[string]string {
	out := make(map[string]string)
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			hash := strings.ToLower(strings.TrimSpace(fields[0]))
			name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
			if len(hash) == 64 {
				out[name] = hash
			}
		}
	}
	return out
}

// Check queries GitHub Releases for the latest Ferry version and matching platform assets.
func Check(ctx context.Context, currentVersion, repo string, proxyPort int) (*CheckResult, error) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		repo = DefaultRepo
	}
	apiURL := fmt.Sprintf("https:"+"//api.github.com/repos/%s/releases/latest", repo)
	headers := map[string]string{
		"Accept":     "application/vnd.github+json",
		"User-Agent": "Ferry/" + currentVersion,
	}

	resp, err := doWithFallback(ctx, apiURL, headers, proxyPort, 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("连接 GitHub Releases 失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return &CheckResult{
			Repo:           repo,
			CurrentVersion: strings.TrimPrefix(currentVersion, "v"),
			LatestVersion:  strings.TrimPrefix(currentVersion, "v"),
			HasUpdate:      false,
			NoReleaseYet:   true,
			ReleaseURL:     fmt.Sprintf("https:"+"//github.com/%s/releases", repo),
		}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("GitHub API 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var rel ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, fmt.Errorf("解析 Release 响应失败: %w", err)
	}

	curClean := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	latClean := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")

	res := &CheckResult{
		Repo:           repo,
		CurrentVersion: curClean,
		LatestVersion:  latClean,
		HasUpdate:      latClean != "" && CompareSemver(latClean, curClean) > 0,
		ReleaseURL:     rel.HTMLURL,
		PublishedAt:    rel.PublishedAt,
		ReleaseNotes:   strings.TrimSpace(rel.Body),
	}

	osArch := runtime.GOOS + "-" + runtime.GOARCH
	daemonWantTar := "ferry-daemon-" + osArch + ".tar.gz"
	daemonWantZip := "ferry-daemon-" + osArch + ".zip"
	desktopWantTar := "Ferry-desktop-" + osArch + ".tar.gz"
	desktopWantZip := "Ferry-desktop-" + osArch + ".zip"

	for _, a := range rel.Assets {
		lower := strings.ToLower(a.Name)
		switch {
		case a.Name == "SHA256SUMS.txt" || lower == "sha256sums.txt":
			res.ChecksumsURL = a.BrowserDownloadURL
		case a.Name == daemonWantTar || a.Name == daemonWantZip:
			res.DaemonAsset = &AssetInfo{Name: a.Name, URL: a.BrowserDownloadURL, Size: a.Size}
		case a.Name == desktopWantTar || a.Name == desktopWantZip:
			res.DesktopAsset = &AssetInfo{Name: a.Name, URL: a.BrowserDownloadURL, Size: a.Size}
		}
	}

	// Fetch SHA256SUMS.txt when present so the client can verify exact checksums.
	if res.ChecksumsURL != "" {
		if cResp, err := doWithFallback(ctx, res.ChecksumsURL, map[string]string{"User-Agent": "Ferry/" + currentVersion}, proxyPort, 12*time.Second); err == nil {
			if cResp.StatusCode >= 200 && cResp.StatusCode < 300 {
				sums := ParseChecksums(io.LimitReader(cResp.Body, 256*1024))
				if res.DaemonAsset != nil {
					res.DaemonAsset.SHA256 = sums[res.DaemonAsset.Name]
				}
				if res.DesktopAsset != nil {
					res.DesktopAsset.SHA256 = sums[res.DesktopAsset.Name]
				}
			}
			_ = cResp.Body.Close()
		}
	}

	return res, nil
}

// ApplyDaemon downloads the daemon release archive, verifies SHA256, extracts the binary,
// and atomically replaces execPath without requiring sudo or triggering macOS quarantine.
func ApplyDaemon(ctx context.Context, execPath, assetURL, expectedSHA256 string, proxyPort int) error {
	if strings.TrimSpace(assetURL) == "" {
		return errors.New("缺少内核下载地址")
	}
	if strings.TrimSpace(execPath) == "" {
		return errors.New("无法定位当前二进制路径")
	}

	resp, err := doWithFallback(ctx, assetURL, map[string]string{"User-Agent": "Ferry-Updater"}, proxyPort, 5*time.Minute)
	if err != nil {
		return fmt.Errorf("下载更新包失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("下载更新包返回 HTTP %d", resp.StatusCode)
	}

	tmpDir, err := os.MkdirTemp("", "ferry-update-*")
	if err != nil {
		return fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, "download.archive")
	f, err := os.OpenFile(archivePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, 250<<20)); err != nil {
		_ = f.Close()
		return fmt.Errorf("写入下载包失败: %w", err)
	}
	if err := f.Close(); err != nil {
		return err
	}

	actualHash := hex.EncodeToString(hasher.Sum(nil))
	if exp := strings.ToLower(strings.TrimSpace(expectedSHA256)); exp != "" && actualHash != exp {
		return fmt.Errorf("SHA256 校验失败（期望 %s，实际 %s），已中止更新", exp[:12], actualHash[:12])
	}

	binName := "ferry"
	if runtime.GOOS == "windows" {
		binName = "ferry.exe"
	}

	stagedBin := execPath + ".new"
	if strings.HasSuffix(strings.ToLower(assetURL), ".zip") {
		if err := extractBinaryFromZip(archivePath, binName, stagedBin); err != nil {
			_ = os.Remove(stagedBin)
			return err
		}
	} else if strings.HasSuffix(strings.ToLower(assetURL), ".tar.gz") || strings.HasSuffix(strings.ToLower(assetURL), ".tgz") {
		if err := extractBinaryFromTarGz(archivePath, binName, stagedBin); err != nil {
			_ = os.Remove(stagedBin)
			return err
		}
	} else {
		// Raw executable binary fallback
		if err := copyFile(archivePath, stagedBin, 0o755); err != nil {
			_ = os.Remove(stagedBin)
			return err
		}
	}

	if err := os.Chmod(stagedBin, 0o755); err != nil {
		_ = os.Remove(stagedBin)
		return err
	}

	// Atomic replacement on Unix; on Windows move running binary aside first.
	if runtime.GOOS == "windows" {
		oldPath := execPath + ".old"
		_ = os.Remove(oldPath)
		_ = os.Rename(execPath, oldPath)
	}
	if err := os.Rename(stagedBin, execPath); err != nil {
		_ = os.Remove(stagedBin)
		return fmt.Errorf("原子替换二进制失败: %w", err)
	}
	return nil
}

func extractBinaryFromTarGz(archivePath, binName, dstPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("解压 gzip 失败: %w", err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("读取 tar 失败: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Base(hdr.Name) == binName {
			out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				return err
			}
			_, cpErr := io.Copy(out, io.LimitReader(tr, 250<<20))
			clErr := out.Close()
			if cpErr != nil {
				return cpErr
			}
			return clErr
		}
	}
	return fmt.Errorf("更新包中未找到 %s 二进制文件", binName)
}

func extractBinaryFromZip(archivePath, binName, dstPath string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("解压 zip 失败: %w", err)
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		if filepath.Base(zf.Name) == binName {
			rc, err := zf.Open()
			if err != nil {
				return err
			}
			out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				_ = rc.Close()
				return err
			}
			_, cpErr := io.Copy(out, io.LimitReader(rc, 250<<20))
			_ = rc.Close()
			clErr := out.Close()
			if cpErr != nil {
				return cpErr
			}
			return clErr
		}
	}
	return fmt.Errorf("更新包中未找到 %s 二进制文件", binName)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, cpErr := io.Copy(out, in)
	clErr := out.Close()
	if cpErr != nil {
		return cpErr
	}
	return clErr
}
