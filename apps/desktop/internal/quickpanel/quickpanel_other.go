//go:build !darwin

package quickpanel

func Start(daemonURL string)        {}
func CopyImageByID(imageID string)  {}
func Toggle()                       {}
func Show()                         {}
func Hide()                         {}
func Stop()                         {}
func SyncExpandRules()              {}
func ExpandTapActive() bool         { return false }
func HotkeyLabel() string           { return "Ctrl+Shift+V" }
func AccessibilityGranted() bool    { return true }
