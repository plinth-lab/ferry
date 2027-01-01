//go:build darwin

package autostart

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestBuildDesktopAppPlist(t *testing.T) {
	plist := buildDesktopAppPlist("/Applications/Ferry.app/Contents/MacOS/Ferry")
	if err := xml.Unmarshal([]byte(plist), new(any)); err != nil {
		t.Fatalf("invalid plist XML: %v", err)
	}
	for _, want := range []string{
		"<string>com.ferry.app</string>",
		"<string>/Applications/Ferry.app/Contents/MacOS/Ferry</string>",
		"<string>--hidden</string>",
		"<key>RunAtLoad</key>",
		"<true/>",
		"<key>KeepAlive</key>",
		"<false/>",
		"<string>Interactive</string>",
		"<string>Aqua</string>",
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("desktop app plist missing %q:\n%s", want, plist)
		}
	}
}
