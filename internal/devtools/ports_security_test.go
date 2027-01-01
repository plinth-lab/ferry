package devtools

import "testing"

func TestAnnotatePortSafetyFailsClosedWhenRootAllowedUIDUnknown(t *testing.T) {
	item := ListeningPort{
		PID:     12345,
		Port:    3000,
		Process: "node",
		Command: "/usr/local/bin/node server.js",
		User:    "alice",
		UID:     501,
	}
	annotatePortSafety(&item, nil, ScanOptions{
		RunningAsRoot: true,
		AllowedUID:    0,
	})
	if !item.Protected {
		t.Fatalf("expected root mode with AllowedUID<=0 to fail-closed and protect process")
	}

	itemAllowed := ListeningPort{
		PID:     12346,
		Port:    3000,
		Process: "node",
		Command: "/usr/local/bin/node server.js",
		User:    "alice",
		UID:     501,
	}
	annotatePortSafety(&itemAllowed, nil, ScanOptions{
		RunningAsRoot: true,
		AllowedUID:    501,
	})
	if itemAllowed.Protected {
		t.Fatalf("expected matching desktop user UID 501 to be stoppable, got Protected (%s)", itemAllowed.ProtectReason)
	}
}
