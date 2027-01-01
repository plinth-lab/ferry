package main

import (
	"embed"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func hasStartHiddenArg(args []string) bool {
	for _, a := range args {
		switch strings.TrimSpace(a) {
		case "--hidden", "-hidden", "--autostart":
			return true
		}
	}
	return false
}

func main() {
	startHidden := hasStartHiddenArg(os.Args[1:])
	app := NewApp()
	err := wails.Run(&options.App{
		Title:            "Ferry",
		Width:            1120,
		Height:           740,
		MinWidth:         900,
		MinHeight:        600,
		StartHidden:      startHidden,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 0, G: 0, B: 0, A: 0},
		OnStartup:        app.startup,
		HideWindowOnClose: runtime.GOOS == "darwin" && app.GetCloseToTray(),
		OnBeforeClose:     app.beforeClose,
		OnShutdown:       app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "com.plinth-lab.ferry.desktop",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.ShowWindow()
			},
		},
		Bind: []interface{}{
			app,
		},
		Mac: &mac.Options{
			TitleBar:             mac.TitleBarHiddenInset(),
			Appearance:           mac.DefaultAppearance,
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			About: &mac.AboutInfo{
				Title:   "Ferry",
				Message: "轻量代理分流、广告拦截、AI MCP 与按需抓包原生工作台",
			},
		},
		Windows: &windows.Options{
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			BackdropType:         windows.Mica,
			Theme:                windows.SystemDefault,
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ferry 启动失败: %v\n", err)
		os.Exit(1)
	}
}
