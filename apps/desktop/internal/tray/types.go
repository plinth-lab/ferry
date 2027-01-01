package tray

type Callbacks struct {
	OnShow           func()
	OnToggleSysProxy func()
	OnOpenWeb        func()
	OnQuit           func()
	OnVisibility     func(visible bool)
}
