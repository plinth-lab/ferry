package sync

import (
	"testing"

	"ferry/internal/config"
)

func TestTunnelSyncDeleteLastRuleNoPanicAndDeviceLocalPolicy(t *testing.T) {
	base := &ConfigSnapshot{
		Tunnel: &config.TunnelConfig{
			Rules: []config.TunnelRule{
				{ID: "tun-1", Name: "Web", Enabled: true, Protocol: "http", LocalAddr: "127.0.0.1:3000", Subdomain: "web", UpdatedAt: 100},
			},
		},
	}
	local := ConfigSnapshot{Tunnel: nil}
	remote := ConfigSnapshot{
		Tunnel: &config.TunnelConfig{
			Rules: []config.TunnelRule{
				{ID: "tun-1", Name: "Web", Enabled: true, Protocol: "http", LocalAddr: "127.0.0.1:3000", Subdomain: "web", UpdatedAt: 100},
			},
		},
	}
	merged := ThreeWayMerge(base, local, remote)
	if merged.Tunnel == nil || len(merged.Tunnel.Rules) != 0 {
		t.Fatalf("expected empty non-nil Tunnel after tombstone delete, got %+v", merged.Tunnel)
	}

	st, err := config.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = st.Update(func(c *config.Settings) error {
		c.Tunnel.Enabled = true
		c.Tunnel.Token = "local-device-token"
		c.HostsProfiles = []config.HostsProfile{
			{ID: "hp-old", Name: "Old", Enabled: true, Entries: map[string]string{"a.local": "127.0.0.1"}},
		}
		return nil
	})

	if err := ApplySnapshot(st, merged, "overwrite"); err != nil {
		t.Fatalf("ApplySnapshot overwrite failed: %v", err)
	}

	incoming := ConfigSnapshot{
		Tunnel: &config.TunnelConfig{
			Enabled:    true,
			ServerAddr: "127.0.0.1:19443",
			Token:      "should-not-overwrite",
			Rules: []config.TunnelRule{
				{ID: "tun-remote", Name: "Admin", Enabled: true, Protocol: "http", LocalAddr: "127.0.0.1:8080", Subdomain: "adm", AllowNonLoopback: true},
			},
		},
		HostsProfiles: []config.HostsProfile{},
	}
	if err := ApplySnapshot(st, incoming, "overwrite"); err != nil {
		t.Fatalf("ApplySnapshot incoming failed: %v", err)
	}
	got := st.Get()
	if got.Tunnel.Token != "local-device-token" {
		t.Fatalf("cloud sync overwrote device-local tunnel token: %q", got.Tunnel.Token)
	}
	if len(got.Tunnel.Rules) != 1 || got.Tunnel.Rules[0].Enabled || got.Tunnel.Rules[0].AllowNonLoopback {
		t.Fatalf("newly imported tunnel rule must default to disabled & loopback-only, got %+v", got.Tunnel.Rules)
	}
	if len(got.HostsProfiles) != 0 {
		t.Fatalf("expected overwrite with empty HostsProfiles to clear old profiles, got %d", len(got.HostsProfiles))
	}

	snap := CaptureSnapshot(st)
	if snap.Tunnel != nil && (snap.Tunnel.Enabled || snap.Tunnel.Token != "") {
		t.Fatalf("CaptureSnapshot leaked Tunnel.Enabled or Token: %+v", snap.Tunnel)
	}
}
