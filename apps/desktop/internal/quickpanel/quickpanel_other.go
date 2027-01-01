//go:build !darwin

package quickpanel

func Start(daemonURL string) {}
func Toggle()                {}
func Show()                  {}
func Hide()                  {}
func Stop()                  {}
func HotkeyLabel() string    { return "Ctrl+Shift+V" }
func AccessibilityGranted() bool { return true }
