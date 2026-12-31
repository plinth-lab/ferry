//go:build !darwin

package tray

import (
	_ "embed"
	"sync"

	"github.com/energye/systray"
)

//go:embed icon_win.ico
var iconWin []byte

var (
	startOnce sync.Once
	endFunc   func()
)

func Start(cb Callbacks) {
	startOnce.Do(func() {
		start, end := systray.RunWithExternalLoop(func() {
			systray.SetIcon(iconWin)
			systray.SetTooltip("Ferry 网络与效率工作台")

			systray.SetOnClick(func(menu systray.IMenu) {
				if cb.OnShow != nil {
					cb.OnShow()
				}
			})
			systray.SetOnDClick(func(menu systray.IMenu) {
				if cb.OnShow != nil {
					cb.OnShow()
				}
			})

			mShow := systray.AddMenuItem("打开 Ferry 主面板", "显示桌面主窗口")
			mShow.Click(func() {
				if cb.OnShow != nil {
					cb.OnShow()
				}
			})
			mSys := systray.AddMenuItem("切换系统代理", "一键开关系统代理")
			mSys.Click(func() {
				if cb.OnToggleSysProxy != nil {
					cb.OnToggleSysProxy()
				}
			})
			mWeb := systray.AddMenuItem("在浏览器中打开控制台", "打开 Web 控制台")
			mWeb.Click(func() {
				if cb.OnOpenWeb != nil {
					cb.OnOpenWeb()
				}
			})
			systray.AddSeparator()
			mQuit := systray.AddMenuItem("退出 Ferry 面板（后台内核保持运行）", "仅退出桌面客户端")
			mQuit.Click(func() {
				if cb.OnQuit != nil {
					cb.OnQuit()
				}
			})
		}, func() {})
		endFunc = end
		start()
	})
}

func Quit() {
	if endFunc != nil {
		endFunc()
	}
}

func ActivateApp() {}

func SetHideOnClose(hide bool) {}
