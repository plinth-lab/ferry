package tray

type Callbacks struct {
	OnShow             func()
	OnToggleQuickPanel func()
	OnToggleSysProxy func()
	OnOpenWeb        func()
	OnQuit           func()
	OnVisibility     func(visible bool)
}
