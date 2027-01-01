package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"ferry/internal/autostart"
	"ferry/internal/config"
	"ferry/internal/connect"
	"ferry/internal/core"
	"ferry/internal/mcp"
	"ferry/internal/mitm"
	"ferry/internal/profile"
	"ferry/internal/server"
	"ferry/internal/sysproxy"
	"ferry/internal/tunnel"
)

var version = "0.1.0"

func main() {
	if len(os.Args) < 2 {
		runServe(nil)
		return
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "serve", "start", "run":
		runServe(args)
	case "status":
		runStatus(args)
	case "import-verge":
		runImportVerge(args)
	case "sub", "profile":
		runSub(args)
	case "sysproxy":
		runSysProxy(args)
	case "tun":
		runTun(args)
	case "autostart":
		runAutostart(args)
	case "service":
		runService(args)
	case "ui":
		runOpenUI(args)
	case "mcp":
		runMCP(args)
	case "version", "-v", "--version":
		tags := strings.Join(core.BuildTags(), ",")
		if tags == "" {
			tags = "default"
		}
		fmt.Printf("ferry %s (mihomo %s, tags=%s, %s, %s/%s)\n",
			version, core.MihomoVersion(), tags, runtime.Version(), runtime.GOOS, runtime.GOARCH)
	case "help", "-h", "--help":
		printUsage()
	default:
		if strings.HasPrefix(cmd, "-") {
			runServe(os.Args[1:])
			return
		}
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", cmd)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Print(`ferry - 轻量跨平台纯 Go 代理工具（内嵌 Mihomo 内核，零提权服务）

用法:
  ferry [serve] [--data-dir DIR] [--port PORT] [--ui ADDR] [--sysproxy] [--tun] [--open]
  ferry status [--data-dir DIR]
  ferry import-verge [--dir VERGE_DIR] [--data-dir DIR]
  ferry sub <list|add|update|use|delete> [参数]
  ferry sysproxy <on|off|status> [--data-dir DIR]
  ferry tun <on|off|status> [--data-dir DIR]
  ferry autostart <on|off|status> [--data-dir DIR]
  ferry service <install|uninstall> [--data-dir DIR] [--user USER]
  ferry ui [--data-dir DIR]
  ferry mcp [--endpoint URL] [--data-dir DIR]
  ferry version
`)
}

func resolveExecPath() string {
	exe, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		return real
	}
	return exe
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	dataDir := fs.String("data-dir", "", "数据目录（默认 ~/.config/ferry）")
	mixedPort := fs.Int("port", 0, "覆盖混合代理端口（HTTP/HTTPS/SOCKS5）")
	uiAddr := fs.String("ui", "", "覆盖 Web 控制台监听地址（默认 127.0.0.1:19090）")
	enableSysProxy := fs.Bool("sysproxy", false, "启动时自动开启系统代理")
	enableTun := fs.Bool("tun", false, "启动时开启 TUN 虚拟网卡模式（需 root/管理员或 CAP_NET_ADMIN）")
	enableMitm := fs.Bool("mitm", false, "启动时开启内置 MITM 抓包与改包代理")
	mitmPort := fs.Int("mitm-port", 0, "覆盖 MITM 抓包代理端口（默认 18888）")
	openUI := fs.Bool("open", false, "启动后自动打开浏览器控制台")
	_ = fs.Parse(args)

	if *enableTun && !core.HasTunPrivilege() {
		fatalf("无法开启 TUN 模式: %s", core.TunPrivilegeHint(resolveExecPath()))
	}

	store, err := config.OpenStore(*dataDir)
	must(err)

	if *mixedPort > 0 || *uiAddr != "" || *enableTun || *enableMitm || *mitmPort > 0 {
		_, err = store.Update(func(cfg *config.Settings) error {
			if *mixedPort > 0 {
				cfg.MixedPort = *mixedPort
			}
			if *uiAddr != "" {
				cfg.UIAddr = *uiAddr
			}
			if *enableTun {
				cfg.TunEnabled = true
			}
			if *enableMitm {
				cfg.MitmEnabled = true
			}
			if *mitmPort > 0 {
				cfg.MitmPort = *mitmPort
			}
			return nil
		})
		must(err)
	}

	st := store.Get()
	engine := core.NewEngine(store)
	profiles := profile.NewManager(store, engine)
	mitmMgr, err := mitm.NewManager(store)
	must(err)
	connectMgr, err := connect.NewManager(store, mitmMgr)
	must(err)
	tunnelMgr := tunnel.NewManager(store)

	if err := engine.Start(); err != nil {
		fatalf("启动内嵌 Mihomo 内核失败: %v", err)
	}
	if err := mitmMgr.Sync(); err != nil {
		fmt.Fprintf(os.Stderr, "[warn] 启动内置 MITM 抓包代理失败: %v\n", err)
	}
	if err := connectMgr.Sync(); err != nil {
		fmt.Fprintf(os.Stderr, "[warn] 启动设备互联服务失败: %v\n", err)
	}
	if err := tunnelMgr.Sync(); err != nil {
		fmt.Fprintf(os.Stderr, "[warn] 启动内网穿透隧道托管失败: %v\n", err)
	}

	_ = os.WriteFile(store.PIDPath(), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644)
	defer os.Remove(store.PIDPath())

	var managedSysProxy atomic.Bool
	if *enableSysProxy || st.SysProxyEnabled {
		targetPort := st.MixedPort
		if st.SysProxyUseMitm && st.MitmEnabled && st.MitmPort > 0 {
			targetPort = st.MitmPort
		}
		if err := sysproxy.Enable("127.0.0.1", targetPort, st.SysProxyBypass); err != nil {
			fmt.Fprintf(os.Stderr, "[warn] 开启系统代理失败: %v\n", err)
		} else {
			managedSysProxy.Store(true)
			fmt.Printf("[ferry] 系统代理已开启 -> 127.0.0.1:%d\n", targetPort)
		}
	}

	restartCh := make(chan struct{}, 1)
	srv := server.New(store, engine, profiles, mitmMgr, connectMgr, tunnelMgr, resolveExecPath(), version, func(enabled bool) {
		managedSysProxy.Store(enabled)
	}, func() {
		select {
		case restartCh <- struct{}{}:
		default:
		}
	})

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Start()
	}()

	engStatus := engine.Status()
	mitmSt := mitmMgr.Status()
	uiURL := "http://" + st.UIAddr
	fmt.Printf("[ferry] v%s 已启动 | 内核: Mihomo %s (tags=%s)\n", version, core.MihomoVersion(), strings.Join(core.BuildTags(), ","))
	fmt.Printf("[ferry] 混合代理 (HTTP/HTTPS/SOCKS5): 127.0.0.1:%d | TUN: %v\n", st.MixedPort, engStatus.TunActive)
	if mitmSt.Running {
		fmt.Printf("[ferry] MITM 抓包代理: %s | 证书页: %s/ca\n", mitmSt.ListenAddr, uiURL)
	}
	if engStatus.LastError != "" {
		fmt.Fprintf(os.Stderr, "[warn] %s\n", engStatus.LastError)
	}
	fmt.Printf("[ferry] Web 控制台: %s\n", uiURL)
	fmt.Printf("[ferry] 数据目录: %s\n", store.DataDir())

	if *openUI {
		go func() {
			time.Sleep(300 * time.Millisecond)
			_ = openBrowser(uiURL)
		}()
	}

	startLogGuard(store.DataDir())

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	restartExit := false
	select {
	case err := <-errCh:
		if err != nil {
			fmt.Fprintf(os.Stderr, "[ferry] HTTP 服务退出: %v\n", err)
		}
	case sig := <-sigCh:
		fmt.Printf("\n[ferry] 收到信号 %v，正在优雅退出...\n", sig)
	case <-restartCh:
		restartExit = true
		fmt.Println("[ferry] 收到自重启请求，正在保留系统代理并交由系统守护进程拉起新版本...")
	}

	if !restartExit && managedSysProxy.Load() {
		if err := sysproxy.Disable(); err != nil {
			fmt.Fprintf(os.Stderr, "[warn] 退出时关闭系统代理失败: %v\n", err)
		} else {
			fmt.Println("[ferry] 已还原系统代理")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	tunnelMgr.Stop()
	connectMgr.Stop()
	mitmMgr.Stop()
	engine.Stop()
	_ = os.Remove(store.PIDPath())
	if restartExit {
		fmt.Println("[ferry] 退出码 42，等待 launchd 自动拉起")
		os.Exit(42)
	}
	fmt.Println("[ferry] 已安全退出")
}

func runStatus(args []string) {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	dataDir := fs.String("data-dir", "", "数据目录")
	_ = fs.Parse(args)

	store, err := config.OpenStore(*dataDir)
	must(err)
	st := store.Get()

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://" + st.UIAddr + "/api/status")
	if err == nil {
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var out map[string]any
		if json.Unmarshal(body, &out) == nil {
			pretty, _ := json.MarshalIndent(out, "", "  ")
			fmt.Println(string(pretty))
			return
		}
	}

	sp, _ := sysproxy.Status()
	as, _ := autostart.Status()
	fmt.Printf("状态: 未运行\n数据目录: %s\n配置端口: %d\nWeb 面板: http://%s\n订阅数量: %d\n系统代理: %v (%s)\n开机自启: %v (%s)\n",
		store.DataDir(), st.MixedPort, st.UIAddr, len(st.Profiles), sp.Enabled, sp.Detail, as.Enabled, as.Detail)
}

func runImportVerge(args []string) {
	fs := flag.NewFlagSet("import-verge", flag.ExitOnError)
	dataDir := fs.String("data-dir", "", "数据目录")
	vergeDir := fs.String("dir", "", "Clash Verge 数据目录（留空自动探测）")
	_ = fs.Parse(args)

	store, err := config.OpenStore(*dataDir)
	must(err)
	engine := core.NewEngine(store)
	pm := profile.NewManager(store, engine)

	res, err := pm.ImportFromVerge(*vergeDir, false)
	must(err)
	fmt.Printf("已从 Clash Verge 导入 %d 个配置（跳过 %d 个），复制 Geo 库: %v\n当前激活配置 ID: %s\n",
		res.ImportedCount, res.SkippedCount, res.GeoFilesCopied, res.ActiveProfileID)
}

func runSub(args []string) {
	if len(args) == 0 {
		fatalf("用法: ferry sub <list|add|update|use|delete>")
	}
	action := args[0]
	rest := args[1:]

	fs := flag.NewFlagSet("sub", flag.ExitOnError)
	dataDir := fs.String("data-dir", "", "数据目录")
	urlStr := fs.String("url", "", "订阅 URL")
	name := fs.String("name", "", "订阅名称")
	activate := fs.Bool("activate", true, "添加后立即激活")
	_ = fs.Parse(rest)

	store, err := config.OpenStore(*dataDir)
	must(err)
	engine := core.NewEngine(store)
	pm := profile.NewManager(store, engine)

	switch action {
	case "list":
		st := store.Get()
		if len(st.Profiles) == 0 {
			fmt.Println("暂无订阅配置。可用 `ferry import-verge` 或 `ferry sub add --url <URL>` 添加。")
			return
		}
		for _, p := range st.Profiles {
			mark := " "
			if p.ID == st.ActiveProfileID {
				mark = "*"
			}
			fmt.Printf("%s %-20s %-8s %s\n", mark, p.ID, p.Type, p.Name)
		}
	case "add":
		if *urlStr == "" {
			fatalf("请提供 --url 参数")
		}
		meta, err := pm.AddRemote(context.Background(), *name, *urlStr, *activate)
		must(err)
		fmt.Printf("已添加订阅: %s (%s)\n", meta.Name, meta.ID)
	case "update":
		if fs.NArg() == 0 {
			fatalf("请指定配置 ID")
		}
		meta, err := pm.UpdateRemote(context.Background(), fs.Arg(0))
		must(err)
		fmt.Printf("已更新订阅: %s (%s)\n", meta.Name, meta.ID)
	case "use":
		if fs.NArg() == 0 {
			fatalf("请指定配置 ID")
		}
		must(pm.Activate(fs.Arg(0)))
		fmt.Printf("已切换激活配置: %s\n", fs.Arg(0))
	case "delete":
		if fs.NArg() == 0 {
			fatalf("请指定配置 ID")
		}
		must(pm.Delete(fs.Arg(0)))
		fmt.Printf("已删除配置: %s\n", fs.Arg(0))
	default:
		fatalf("未知子命令: %s", action)
	}
}

func runSysProxy(args []string) {
	if len(args) == 0 {
		fatalf("用法: ferry sysproxy <on|off|status>")
	}
	action := args[0]
	fs := flag.NewFlagSet("sysproxy", flag.ExitOnError)
	dataDir := fs.String("data-dir", "", "数据目录")
	_ = fs.Parse(args[1:])

	store, err := config.OpenStore(*dataDir)
	must(err)
	st := store.Get()

	switch action {
	case "on":
		must(sysproxy.Enable("127.0.0.1", st.MixedPort, st.SysProxyBypass))
		_, _ = store.Update(func(c *config.Settings) error { c.SysProxyEnabled = true; return nil })
		fmt.Printf("系统代理已开启 -> 127.0.0.1:%d\n", st.MixedPort)
	case "off":
		must(sysproxy.Disable())
		_, _ = store.Update(func(c *config.Settings) error { c.SysProxyEnabled = false; return nil })
		fmt.Println("系统代理已关闭")
	case "status":
		sp, err := sysproxy.Status()
		must(err)
		fmt.Printf("支持: %v | 开启: %v | 详情: %s\n", sp.Supported, sp.Enabled, sp.Detail)
	default:
		fatalf("未知参数: %s（支持 on/off/status）", action)
	}
}

func runTun(args []string) {
	if len(args) == 0 {
		fatalf("用法: ferry tun <on|off|status>")
	}
	action := args[0]
	fs := flag.NewFlagSet("tun", flag.ExitOnError)
	dataDir := fs.String("data-dir", "", "数据目录")
	_ = fs.Parse(args[1:])

	store, err := config.OpenStore(*dataDir)
	must(err)

	switch action {
	case "on":
		_, err := store.Update(func(c *config.Settings) error { c.TunEnabled = true; return nil })
		must(err)
		fmt.Println("已将配置中的 TUN 模式设为开启（下次以提权方式启动或热重载生效）。")
		if !core.HasTunPrivilege() {
			fmt.Printf("提示: %s\n", core.TunPrivilegeHint(resolveExecPath()))
		}
	case "off":
		_, err := store.Update(func(c *config.Settings) error { c.TunEnabled = false; return nil })
		must(err)
		fmt.Println("已关闭配置中的 TUN 模式。")
	case "status":
		st := store.Get()
		fmt.Printf("编译特性: %v\n配置开启: %v (stack=%s, strict_route=%v)\n排除网段: %v\n当前进程提权: %v\n",
			core.BuildTags(), st.TunEnabled, st.TunStack, st.TunStrictRoute, st.TunExcludeRoutes, core.HasTunPrivilege())
		if !core.HasTunPrivilege() {
			fmt.Printf("提权说明: %s\n", core.TunPrivilegeHint(resolveExecPath()))
		}
	default:
		fatalf("未知参数: %s（支持 on/off/status）", action)
	}
}

func runAutostart(args []string) {
	if len(args) == 0 {
		fatalf("用法: ferry autostart <on|off|status>")
	}
	action := args[0]
	fs := flag.NewFlagSet("autostart", flag.ExitOnError)
	dataDir := fs.String("data-dir", "", "数据目录")
	_ = fs.Parse(args[1:])

	dir := strings.TrimSpace(*dataDir)
	if dir == "" {
		var err error
		dir, err = config.DefaultDataDir()
		must(err)
	}

	switch action {
	case "on":
		must(autostart.Enable(resolveExecPath(), dir))
		as, _ := autostart.Status()
		fmt.Printf("开机自启已开启: %s\n", as.Path)
	case "off":
		must(autostart.Disable())
		fmt.Println("开机自启已关闭")
	case "status":
		as, err := autostart.Status()
		must(err)
		fmt.Printf("支持: %v | 开启: %v | 路径: %s | 详情: %s\n", as.Supported, as.Enabled, as.Path, as.Detail)
	default:
		fatalf("未知参数: %s（支持 on/off/status）", action)
	}
}

func runOpenUI(args []string) {
	fs := flag.NewFlagSet("ui", flag.ExitOnError)
	dataDir := fs.String("data-dir", "", "数据目录")
	_ = fs.Parse(args)

	store, err := config.OpenStore(*dataDir)
	must(err)
	uiURL := "http://" + store.Get().UIAddr
	fmt.Println("正在打开控制台:", uiURL)
	must(openBrowser(uiURL))
}

func openBrowser(rawURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", rawURL)
	default:
		cmd = exec.Command("xdg-open", rawURL)
	}
	return cmd.Start()
}

func must(err error) {
	if err != nil {
		fatalf("%v", err)
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}

func runMCP(args []string) {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	dataDir := fs.String("data-dir", "", "数据目录")
	endpoint := fs.String("endpoint", "", "Ferry MCP HTTP 地址（默认读取设置中的 ui_addr）")
	_ = fs.Parse(args)

	target := strings.TrimSpace(*endpoint)
	if target == "" {
		store, err := config.OpenStore(*dataDir)
		if err == nil {
			target = "http://" + store.Get().UIAddr + "/mcp"
		} else {
			target = "http://" + config.DefaultUIAddr + "/mcp"
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := mcp.RunStdioBridge(ctx, target, os.Stdin, os.Stdout); err != nil {
		fatalf("MCP stdio 退出: %v", err)
	}
}

func runService(args []string) {
	if len(args) == 0 {
		fatalf("用法: ferry service <install|uninstall> [--data-dir DIR] [--user USER]")
	}
	action := strings.ToLower(strings.TrimSpace(args[0]))
	fs := flag.NewFlagSet("service", flag.ExitOnError)
	dataDir := fs.String("data-dir", "", "数据目录")
	ownerUser := fs.String("user", os.Getenv("SUDO_USER"), "归属用户名")
	_ = fs.Parse(args[1:])

	dir := strings.TrimSpace(*dataDir)
	if dir == "" {
		var err error
		dir, err = config.DefaultDataDir()
		must(err)
	}
	execPath := resolveExecPath()
	switch action {
	case "install":
		must(autostart.InstallSystemService(execPath, dir, strings.TrimSpace(*ownerUser)))
		fmt.Println("系统服务已安装并启动（已解锁 TUN 模式）")
	case "uninstall":
		must(autostart.UninstallSystemService(execPath, dir, strings.TrimSpace(*ownerUser)))
		fmt.Println("系统服务已卸载并切回用户态 LaunchAgent")
	default:
		fatalf("未知动作 %q，仅支持 install / uninstall", action)
	}
}

// startLogGuard caps launchd.log size so background stdout/stderr never balloons on SSD.
func startLogGuard(dataDir string) {
	const maxBytes int64 = 4 * 1024 * 1024
	const keepBytes int64 = 256 * 1024
	logPath := filepath.Join(dataDir, "logs", "launchd.log")
	trimOnce := func() {
		fi, err := os.Stat(logPath)
		if err != nil || fi.Size() <= maxBytes {
			return
		}
		f, err := os.OpenFile(logPath, os.O_RDWR, 0o644)
		if err != nil {
			return
		}
		defer f.Close()
		buf := make([]byte, keepBytes)
		n, err := f.ReadAt(buf, fi.Size()-keepBytes)
		if err != nil && n == 0 {
			_ = f.Truncate(0)
			return
		}
		tail := buf[:n]
		if nl := strings.IndexByte(string(tail), '\n'); nl >= 0 && nl+1 < len(tail) {
			tail = tail[nl+1:]
		}
		if err := f.Truncate(0); err == nil {
			_, _ = f.WriteAt(tail, 0)
		}
	}
	trimOnce()
	go func() {
		tk := time.NewTicker(15 * time.Minute)
		defer tk.Stop()
		for range tk.C {
			trimOnce()
		}
	}()
}
