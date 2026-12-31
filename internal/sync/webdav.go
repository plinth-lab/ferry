package sync

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// WebDAVProvider implements Provider using pure net/http (compatible with Jianguoyun, Nextcloud, Synology, Alist).
type WebDAVProvider struct {
	baseURL  string
	prefix   string
	username string
	password string
	client   *http.Client
}

func NewWebDAVProvider(endpoint, prefix, username, password string) (*WebDAVProvider, error) {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		return nil, errors.New("WebDAV 地址不能为空")
	}
	if _, err := url.ParseRequestURI(endpoint); err != nil {
		return nil, fmt.Errorf("WebDAV 地址格式无效: %w", err)
	}
	prefix = strings.Trim(strings.TrimSpace(prefix), "/")
	return &WebDAVProvider{
		baseURL:  endpoint,
		prefix:   prefix,
		username: username,
		password: password,
		client:   &http.Client{Timeout: 25 * time.Second},
	}, nil
}

func (w *WebDAVProvider) objectURL(key string) string {
	k := cleanKey(key)
	parts := []string{w.baseURL}
	if w.prefix != "" {
		parts = append(parts, w.prefix)
	}
	if k != "" {
		parts = append(parts, k)
	}
	return strings.Join(parts, "/")
}

func (w *WebDAVProvider) do(ctx context.Context, method, fullURL string, body []byte, headers map[string]string) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, r)
	if err != nil {
		return nil, err
	}
	if w.username != "" || w.password != "" {
		req.SetBasicAuth(w.username, w.password)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return w.client.Do(req)
}

func (w *WebDAVProvider) ensureDir(ctx context.Context, dirKey string) error {
	dirKey = strings.Trim(dirKey, "/")
	segments := []string{}
	if w.prefix != "" {
		segments = append(segments, strings.Split(w.prefix, "/")...)
	}
	if dirKey != "" {
		segments = append(segments, strings.Split(dirKey, "/")...)
	}
	cur := w.baseURL
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		cur = cur + "/" + seg
		resp, err := w.do(ctx, "MKCOL", cur+"/", nil, nil)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		// 201 Created, 405 Already Exists, 301/302/409 acceptable for existing parent dirs
		if resp.StatusCode >= 400 && resp.StatusCode != 405 && resp.StatusCode != 409 && resp.StatusCode != 301 {
			return fmt.Errorf("WebDAV MKCOL %s failed: HTTP %d", cur, resp.StatusCode)
		}
	}
	return nil
}

func (w *WebDAVProvider) Get(ctx context.Context, key string) ([]byte, error) {
	resp, err := w.do(ctx, http.MethodGet, w.objectURL(key), nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("WebDAV GET %s failed: HTTP %d %s", key, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

func (w *WebDAVProvider) Put(ctx context.Context, key string, data []byte) error {
	k := cleanKey(key)
	dir := path.Dir(k)
	if dir == "." {
		dir = ""
	}
	_ = w.ensureDir(ctx, dir)
	resp, err := w.do(ctx, http.MethodPut, w.objectURL(k), data, map[string]string{
		"Content-Type": "application/octet-stream",
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("WebDAV PUT %s failed: HTTP %d %s", key, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (w *WebDAVProvider) List(ctx context.Context, prefix string) ([]string, error) {
	p := strings.Trim(cleanKey(prefix), "/")
	targetURL := w.objectURL(p)
	if !strings.HasSuffix(targetURL, "/") {
		targetURL += "/"
	}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>`)
	resp, err := w.do(ctx, "PROPFIND", targetURL, body, map[string]string{
		"Depth":        "1",
		"Content-Type": "application/xml; charset=utf-8",
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != 207 && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		return nil, fmt.Errorf("WebDAV PROPFIND %s failed: HTTP %d", prefix, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}

	type davResp struct {
		Href string `xml:"href"`
	}
	type multiStatus struct {
		Responses []davResp `xml:"response"`
	}
	var ms multiStatus
	if err := xml.Unmarshal(raw, &ms); err != nil {
		return nil, fmt.Errorf("parse WebDAV XML: %w", err)
	}

	uTarget, _ := url.Parse(targetURL)
	basePath := ""
	if uTarget != nil {
		basePath = strings.TrimRight(uTarget.Path, "/")
	}

	var out []string
	for _, r := range ms.Responses {
		href := strings.TrimSpace(r.Href)
		if u, err := url.Parse(href); err == nil {
			href = u.Path
		}
		if decoded, err := url.PathUnescape(href); err == nil {
			href = decoded
		}
		trimmed := strings.TrimRight(href, "/")
		if trimmed == basePath {
			continue
		}
		rel := strings.TrimPrefix(trimmed, basePath+"/")
		if rel == "" || rel == trimmed {
			// Try matching suffix after prefix
			marker := "/" + p + "/"
			if idx := strings.LastIndex(trimmed, marker); idx >= 0 {
				rel = trimmed[idx+len(marker):]
			} else {
				continue
			}
		}
		if p != "" {
			out = append(out, p+"/"+strings.Trim(rel, "/"))
		} else {
			out = append(out, strings.Trim(rel, "/"))
		}
	}
	return out, nil
}

func (w *WebDAVProvider) Test(ctx context.Context) error {
	if err := w.ensureDir(ctx, ""); err != nil {
		return err
	}
	resp, err := w.do(ctx, "PROPFIND", w.objectURL("")+"/", nil, map[string]string{"Depth": "0"})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("WebDAV 认证失败 (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode >= 400 && resp.StatusCode != 405 {
		return fmt.Errorf("WebDAV 连接失败 (HTTP %d)", resp.StatusCode)
	}
	return nil
}
