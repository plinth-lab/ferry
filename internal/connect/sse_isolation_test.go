package connect

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ferry/internal/config"
)

func TestMobileSSEGroupIsolationAndNoSecretBroadcast(t *testing.T) {
	store, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(store, nil)
	if err != nil {
		t.Fatal(err)
	}

	grpB, err := mgr.CreateGroupWithNote("Work Team", "isolated")
	if err != nil {
		t.Fatal(err)
	}
	clipOn := true
	if _, err := mgr.UpdateGroup(PersonalGroupID, nil, &clipOn, nil, nil, false); err != nil {
		t.Fatal(err)
	}
	clipOff := false
	if _, err := mgr.UpdateGroup(grpB.ID, nil, &clipOff, &clipOff, &clipOff, false); err != nil {
		t.Fatal(err)
	}

	devB := &Device{
		ID:       "dev-b",
		Name:     "Phone B",
		Platform: "android",
		Token:    "tok-dev-b",
		GroupID:  grpB.ID,
		PairedAt: time.Now().Unix(),
		LastSeen: time.Now().Unix(),
	}
	mgr.mu.Lock()
	mgr.devices[devB.ID] = devB
	mgr.tokenIndex[devB.Token] = devB.ID
	mgr.groups[grpB.ID].MemberIDs = append(mgr.groups[grpB.ID].MemberIDs, devB.ID)
	pairPin := mgr.pairPIN
	pairToken := mgr.pairToken
	mgr.mu.Unlock()

	ts := httptest.NewServer(http.HandlerFunc(mgr.handleMobileEvents))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL, nil)
	req.Header.Set("X-Ferry-Device-Token", devB.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open mobile SSE failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for mobile SSE, got %d", resp.StatusCode)
	}

	linesCh := make(chan string, 32)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "data:") {
				linesCh <- line
			}
		}
		close(linesCh)
	}()

	<-linesCh

	if _, err := mgr.PushClipboardToGroup(PersonalGroupID, "TOP_SECRET_PERSONAL_CLIPBOARD", "host", "Mac", false); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.SendChatText(grpB.ID, "HELLO_GROUP_B", "host", "Mac", false, false); err != nil {
		t.Fatal(err)
	}

	gotGroupB := false
	deadline := time.After(2 * time.Second)
	for !gotGroupB {
		select {
		case line, ok := <-linesCh:
			if !ok {
				t.Fatalf("SSE stream closed prematurely")
			}
			if strings.Contains(line, "TOP_SECRET_PERSONAL_CLIPBOARD") {
				t.Fatalf("Group A clipboard/message leaked into Group B mobile SSE: %s", line)
			}
			if pairPin != "" && strings.Contains(line, pairPin) {
				t.Fatalf("pairPIN leaked in mobile SSE: %s", line)
			}
			if pairToken != "" && strings.Contains(line, pairToken) {
				t.Fatalf("pairToken leaked in mobile SSE: %s", line)
			}
			if strings.Contains(line, "HELLO_GROUP_B") {
				gotGroupB = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for Group B message on mobile SSE")
		}
	}
}
