//go:build !darwin

package connect

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type ownerIdentity struct {
	uid      int
	gid      int
	username string
	homeDir  string
}

func detectOwnerIdentity(dataDir string) ownerIdentity {
	h, _ := os.UserHomeDir()
	return ownerIdentity{homeDir: h}
}

func defaultDownloadsDir(dataDir string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return filepath.Join(h, "Downloads", "Ferry")
	}
	return filepath.Join(dataDir, "transfers")
}

func chownToOwner(path string, owner ownerIdentity) {}

func readSystemClipboard(owner ownerIdentity) (string, error) {
	switch runtime.GOOS {
	case "windows":
		out, err := exec.Command("powershell", "-NoProfile", "-Command", "Get-Clipboard -Raw").Output()
		if err != nil {
			return "", err
		}
		return strings.TrimRight(string(out), "\r\n"), nil
	default:
		for _, tool := range [][]string{{"wl-paste", "--no-newline"}, {"xclip", "-o", "-selection", "clipboard"}} {
			if out, err := exec.Command(tool[0], tool[1:]...).Output(); err == nil {
				return string(out), nil
			}
		}
		return "", fmt.Errorf("clipboard tool unavailable")
	}
}

func writeSystemClipboard(owner ownerIdentity, text string) error {
	switch runtime.GOOS {
	case "windows":
		cmd := exec.Command("clip")
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	default:
		for _, tool := range [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}} {
			cmd := exec.Command(tool[0], tool[1:]...)
			cmd.Stdin = strings.NewReader(text)
			if cmd.Run() == nil {
				return nil
			}
		}
		return fmt.Errorf("clipboard tool unavailable")
	}
}

func revealFileInOS(owner ownerIdentity, filePath string) error {
	dir := filepath.Dir(filePath)
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer", "/select,", filePath).Start()
	default:
		return exec.Command("xdg-open", dir).Start()
	}
}
