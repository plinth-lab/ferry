//go:build darwin

package connect

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

type ownerIdentity struct {
	uid      int
	gid      int
	username string
	homeDir  string
}

func detectOwnerIdentity(dataDir string) ownerIdentity {
	id := ownerIdentity{uid: os.Getuid(), gid: os.Getgid()}
	if fi, err := os.Stat(dataDir); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Uid > 0 {
			id.uid = int(st.Uid)
			id.gid = int(st.Gid)
		}
	}
	if u, err := user.LookupId(strconv.Itoa(id.uid)); err == nil {
		id.username = u.Username
		id.homeDir = u.HomeDir
	}
	if id.homeDir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			id.homeDir = h
		}
	}
	return id
}

func defaultDownloadsDir(dataDir string) string {
	owner := detectOwnerIdentity(dataDir)
	if owner.homeDir != "" {
		return filepath.Join(owner.homeDir, "Downloads", "Ferry")
	}
	return filepath.Join(dataDir, "transfers")
}

func chownToOwner(path string, owner ownerIdentity) {
	if os.Geteuid() == 0 && owner.uid > 0 {
		_ = os.Chown(path, owner.uid, owner.gid)
	}
}

func readSystemClipboard(owner ownerIdentity) (string, error) {
	var cmd *exec.Cmd
	if os.Geteuid() == 0 && owner.uid > 0 {
		if owner.username != "" {
			cmd = exec.Command("launchctl", "asuser", strconv.Itoa(owner.uid), "sudo", "-u", owner.username, "/usr/bin/pbpaste")
		} else {
			cmd = exec.Command("launchctl", "asuser", strconv.Itoa(owner.uid), "/usr/bin/pbpaste")
		}
	} else {
		cmd = exec.Command("/usr/bin/pbpaste")
	}
	cmd.Env = append(os.Environ(), "LANG=en_US.UTF-8", "LC_ALL=en_US.UTF-8")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func writeSystemClipboard(owner ownerIdentity, text string) error {
	var cmd *exec.Cmd
	if os.Geteuid() == 0 && owner.uid > 0 {
		if owner.username != "" {
			cmd = exec.Command("launchctl", "asuser", strconv.Itoa(owner.uid), "sudo", "-u", owner.username, "/usr/bin/pbcopy")
		} else {
			cmd = exec.Command("launchctl", "asuser", strconv.Itoa(owner.uid), "/usr/bin/pbcopy")
		}
	} else {
		cmd = exec.Command("/usr/bin/pbcopy")
	}
	cmd.Env = append(os.Environ(), "LANG=en_US.UTF-8", "LC_ALL=en_US.UTF-8")
	cmd.Stdin = bytes.NewBufferString(text)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("pbcopy failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func revealFileInOS(owner ownerIdentity, filePath string) error {
	if _, err := os.Stat(filePath); err != nil {
		return err
	}
	var cmd *exec.Cmd
	if os.Geteuid() == 0 && owner.uid > 0 && owner.username != "" {
		cmd = exec.Command("launchctl", "asuser", strconv.Itoa(owner.uid), "sudo", "-u", owner.username, "open", "-R", filePath)
	} else {
		cmd = exec.Command("open", "-R", filePath)
	}
	return cmd.Start()
}
