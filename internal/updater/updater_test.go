package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.2.1", "0.2.0", 1},
		{"v0.3.0", "0.2.9", 1},
		{"v0.2.0", "0.2.0", 0},
		{"0.1.9", "0.2.0", -1},
		{"1.0.0-beta.1", "0.9.9", 1},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Fatalf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestParseChecksums(t *testing.T) {
	h1 := strings.Repeat("a", 64)
	h2 := strings.Repeat("b", 64)
	raw := "# comment\n" + h1 + "  ferry-daemon-darwin-arm64.tar.gz\n" + h2 + " *Ferry-desktop-darwin-arm64.tar.gz\n"
	m := ParseChecksums(strings.NewReader(raw))
	if m["ferry-daemon-darwin-arm64.tar.gz"] != h1 {
		t.Fatalf("unexpected daemon hash: %v", m)
	}
	if m["Ferry-desktop-darwin-arm64.tar.gz"] != h2 {
		t.Fatalf("unexpected desktop hash: %v", m)
	}
}

func TestApplyDaemonAtomicReplaceAndSHA256(t *testing.T) {
	// Build an in-memory .tar.gz containing a fake "ferry" binary
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	payload := []byte("#!/bin/sh\necho ferry-v0.2.1\n")
	if err := tw.WriteHeader(&tar.Header{Name: "ferry", Mode: 0o755, Size: int64(len(payload))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gw.Close()
	archiveBytes := buf.Bytes()
	sum := sha256.Sum256(archiveBytes)
	goodHash := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archiveBytes)
	}))
	defer srv.Close()

	dir := t.TempDir()
	targetBin := filepath.Join(dir, "ferry")
	if err := os.WriteFile(targetBin, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Bad SHA256 must fail and leave original binary untouched
	if err := ApplyDaemon(context.Background(), targetBin, srv.URL+"/ferry-daemon.tar.gz", strings.Repeat("0", 64), 0); err == nil {
		t.Fatalf("expected sha256 mismatch error")
	}
	gotOld, _ := os.ReadFile(targetBin)
	if string(gotOld) != "old-binary" {
		t.Fatalf("binary modified despite sha256 failure: %q", string(gotOld))
	}

	// Good SHA256 must atomically replace binary
	if err := ApplyDaemon(context.Background(), targetBin, srv.URL+"/ferry-daemon.tar.gz", goodHash, 0); err != nil {
		t.Fatalf("ApplyDaemon failed: %v", err)
	}
	gotNew, _ := os.ReadFile(targetBin)
	if string(gotNew) != string(payload) {
		t.Fatalf("unexpected replaced content: %q", string(gotNew))
	}
}
