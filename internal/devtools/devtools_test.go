package devtools

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"ferry/internal/config"
)

func TestParseAndFormatHostsText(t *testing.T) {
	raw := `
# Local dev services
127.0.0.1 api.dev.local  auth.dev.local # inline comment
::1 ipv6.dev.local
192.168.31.10 *.staging.local +.internal.test
custom.host.local 10.0.0.8
`
	entries, err := ParseHostsText(raw)
	if err != nil {
		t.Fatalf("ParseHostsText failed: %v", err)
	}
	want := map[string]string{
		"api.dev.local":   "127.0.0.1",
		"auth.dev.local":  "127.0.0.1",
		"ipv6.dev.local":  "::1",
		"*.staging.local": "192.168.31.10",
		"+.internal.test": "192.168.31.10",
		"custom.host.local": "10.0.0.8",
	}
	if len(entries) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(entries), len(want), entries)
	}
	for k, v := range want {
		if entries[k] != v {
			t.Fatalf("entries[%q]=%q, want %q", k, entries[k], v)
		}
	}

	formatted := FormatHostsText(entries)
	reparsed, err := ParseHostsText(formatted)
	if err != nil {
		t.Fatalf("roundtrip ParseHostsText failed: %v", err)
	}
	if len(reparsed) != len(want) {
		t.Fatalf("roundtrip len mismatch: %d vs %d", len(reparsed), len(want))
	}

	// Reject malformed inputs with clear errors
	badCases := []string{
		"not-an-ip api.example.com",
		"127.0.0.1",
		"127.0.0.1 bad/host.local",
		"127.0.0.1 *.",
	}
	for _, bad := range badCases {
		if _, err := ParseHostsText(bad); err == nil {
			t.Fatalf("expected error for malformed hosts line %q", bad)
		}
	}
}

func TestConfigEffectiveHostsMultiProfileMerge(t *testing.T) {
	st := config.Settings{
		HostsEnabled: true,
		HostsProfiles: []config.HostsProfile{
			{
				ID:      "p-base",
				Name:    "基础联调",
				Enabled: true,
				Entries: map[string]string{
					"api.app.local": "127.0.0.1",
					"cdn.app.local": "127.0.0.1",
				},
			},
			{
				ID:      "p-disabled",
				Name:    "灰度（未启用）",
				Enabled: false,
				Entries: map[string]string{
					"api.app.local": "10.9.9.9",
				},
			},
			{
				ID:      "p-override",
				Name:    "测试服覆写",
				Enabled: true,
				Entries: map[string]string{
					"api.app.local": "192.168.10.22",
					"ws.app.local":  "192.168.10.23",
				},
			},
		},
	}

	eff := config.EffectiveHosts(st)
	if eff["api.app.local"] != "192.168.10.22" || eff["cdn.app.local"] != "127.0.0.1" || eff["ws.app.local"] != "192.168.10.23" {
		t.Fatalf("unexpected effective hosts: %+v", eff)
	}
	if len(eff) != 3 {
		t.Fatalf("expected 3 merged hosts, got %d", len(eff))
	}

	config.SyncHostsFromProfiles(&st)
	if st.Hosts["api.app.local"] != "192.168.10.22" {
		t.Fatalf("SyncHostsFromProfiles did not materialize merged hosts: %+v", st.Hosts)
	}

	st.HostsEnabled = false
	if len(config.EffectiveHosts(st)) != 0 {
		t.Fatalf("expected empty EffectiveHosts when HostsEnabled=false")
	}
}

func TestParseLsofAndPSSafetyAnnotations(t *testing.T) {
	lsofSample := strings.Join([]string{
		"p1",
		"claunchd",
		"u0",
		"Lroot",
		"f8",
		"tIPv4",
		"PTCP",
		"n*:22",
		"p4200",
		"cnode",
		"u501",
		"Ldevuser",
		"f15",
		"tIPv4",
		"PTCP",
		"n127.0.0.1:3000",
		"f16",
		"tIPv6",
		"PTCP",
		"n[::]:5173",
		"p8888",
		"cferry",
		"u0",
		"Lroot",
		"f9",
		"tIPv4",
		"PTCP",
		"n127.0.0.1:19090",
		"p9999",
		"cnginx",
		"u502",
		"Lotheruser",
		"f10",
		"tIPv4",
		"PTCP",
		"n0.0.0.0:8080",
	}, "\n")

	items := parseLsofMachineOutput([]byte(lsofSample))
	if len(items) != 5 {
		t.Fatalf("expected 5 parsed sockets, got %d: %+v", len(items), items)
	}

	psSample := strings.Join([]string{
		"   1    0    0 root     /sbin/launchd",
		"4200  100  501 devuser  /opt/homebrew/bin/node server.js --port 3000",
		"8888    1    0 root     /Users/devuser/.local/ferry/bin/ferry serve",
		"9999    1  502 otheruser nginx: master process",
	}, "\n")
	psMap := parsePSOutput([]byte(psSample))
	if len(psMap) != 4 || !strings.Contains(psMap[4200].Command, "server.js") {
		t.Fatalf("unexpected psMap: %+v", psMap)
	}

	opts := ScanOptions{
		FerryPorts:    []int{19090},
		SelfPID:       8888,
		AllowedUID:    501,
		RunningAsRoot: true,
	}
	ferrySet := map[int]bool{19090: true}
	for i := range items {
		if pi, ok := psMap[items[i].PID]; ok {
			items[i].PPID = pi.PPID
			items[i].Command = pi.Command
		}
		items[i].Exposed = isExposedAddress(items[i].Address)
		annotatePortSafety(&items[i], ferrySet, opts)
	}

	// launchd -> protected
	if !items[0].Protected || !items[0].Exposed {
		t.Fatalf("expected launchd *:22 protected & exposed: %+v", items[0])
	}
	// node 127.0.0.1:3000 owned by AllowedUID 501 -> NOT protected, NOT exposed, category dev
	if items[1].Protected || items[1].Exposed || items[1].Category != "dev" {
		t.Fatalf("expected user node :3000 killable local dev: %+v", items[1])
	}
	// node [::]:5173 -> exposed tcp6
	if !items[2].Exposed || items[2].Protocol != "tcp6" || items[2].Protected {
		t.Fatalf("expected node [::]:5173 exposed tcp6 killable: %+v", items[2])
	}
	// ferry :19090 -> IsFerry & Protected
	if !items[3].IsFerry || !items[3].Protected || items[3].Category != "ferry" {
		t.Fatalf("expected ferry :19090 protected ferry: %+v", items[3])
	}
	// otheruser UID 502 while running as root with AllowedUID 501 -> Protected!
	if !items[4].Protected {
		t.Fatalf("expected other UID process protected under root isolation: %+v", items[4])
	}
}

// TestHelperPortListener is invoked as a subprocess by TestPortSentinelLiveScanAndSafeStop.
func TestHelperPortListener(t *testing.T) {
	if os.Getenv("FERRY_TEST_HELPER_PORT_LISTEN") != "1" {
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("helper listen: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	fmt.Printf("HELPER_PORT=%d\n", port)
	time.Sleep(15 * time.Second)
}

func TestPortSentinelLiveScanAndSafeStop(t *testing.T) {
	// 1. In-process listener: ScanListeningPorts must detect it and protect self PID
	selfLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer selfLn.Close()
	selfPort := selfLn.Addr().(*net.TCPAddr).Port

	// 2. Spawn harmless helper child listening on an ephemeral loopback port
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperPortListener$", "-test.v")
	cmd.Env = append(os.Environ(), "FERRY_TEST_HELPER_PORT_LISTEN=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	var childPort int
	buf := make([]byte, 2048)
	var acc strings.Builder
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		n, rerr := stdout.Read(buf)
		if n > 0 {
			acc.Write(buf[:n])
			for _, ln := range strings.Split(acc.String(), "\n") {
				if strings.HasPrefix(ln, "HELPER_PORT=") {
					childPort, _ = strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(ln), "HELPER_PORT="))
					break
				}
			}
			if childPort > 0 {
				break
			}
		}
		if rerr != nil {
			break
		}
	}
	if childPort <= 0 {
		t.Fatalf("helper process did not report listening port, output=%q", acc.String())
	}

	opts := ScanOptions{
		FerryPorts:    []int{selfPort},
		SentinelPorts: []int{childPort, 65432},
		SelfPID:       os.Getpid(),
		AllowedUID:    os.Getuid(),
		RunningAsRoot: os.Geteuid() == 0,
	}

	snap, err := ScanListeningPorts(context.Background(), opts)
	if err != nil {
		t.Fatalf("ScanListeningPorts failed: %v", err)
	}
	if snap.Warning != "" {
		t.Skipf("platform port scanner unavailable: %s", snap.Warning)
	}

	// Verify sentinel slot reports childPort occupied and 65432 free
	foundChild := false
	foundSelf := false
	for _, l := range snap.Listeners {
		if l.PID == cmd.Process.Pid && l.Port == childPort {
			foundChild = true
			if !l.Watched || l.Protected {
				t.Fatalf("expected helper child listener watched & killable: %+v", l)
			}
		}
		if l.PID == os.Getpid() && l.Port == selfPort {
			foundSelf = true
			if !l.IsFerry || !l.Protected {
				t.Fatalf("expected self listener protected: %+v", l)
			}
		}
	}
	if !foundChild {
		t.Fatalf("ScanListeningPorts did not find helper child pid=%d port=%d", cmd.Process.Pid, childPort)
	}
	if !foundSelf {
		t.Fatalf("ScanListeningPorts did not find self listener pid=%d port=%d", os.Getpid(), selfPort)
	}

	// Safety check 1: Must refuse killing self
	if _, err := StopProcessOnPort(context.Background(), os.Getpid(), selfPort, false, opts); err == nil {
		t.Fatalf("expected refusal when stopping self PID")
	}
	// Safety check 2: TOCTOU port mismatch must be refused
	if _, err := StopProcessOnPort(context.Background(), cmd.Process.Pid, childPort+1, false, opts); err == nil {
		t.Fatalf("expected refusal when (pid, port) does not match live socket")
	}

	// Graceful stop of helper child must succeed
	stopped, err := StopProcessOnPort(context.Background(), cmd.Process.Pid, childPort, false, opts)
	if err != nil {
		t.Fatalf("StopProcessOnPort failed on helper child: %v", err)
	}
	if stopped.PID != cmd.Process.Pid || stopped.Port != childPort {
		t.Fatalf("unexpected stopped record: %+v", stopped)
	}
	_ = cmd.Wait()
}
