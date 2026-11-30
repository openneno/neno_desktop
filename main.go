// NENO 桌面端: 用 mygo 的原生界面(package ui)重写的 neno 卡片笔记。
//
// 没有 WebView, 界面由 mygo 在 GPU 上绘制; 笔记数据保存在本机, 并与网页版使用同样的
// 格式同步到用户自己的 GitHub 仓库, 网页版、桌面版和其他扩展工具可以同时使用。
//
//	go run .            # 运行
//	go tool mygo dev    # 开发: 修改代码后自动重新编译
//	go tool mygo build  # 打包
package main

import (
	"context"
	_ "embed"
	"log"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/openneno/neno_desktop/internal/neno"
)

//go:embed resources/tray.png
var trayIcon []byte

// quickNoteShortcut 在任何地方按下都会唤出 NENO 窗口, 方便随手记录。
const quickNoteShortcut = "CmdOrCtrl+Shift+N"

func main() {
	app := mygo.App
	// 先设置名字: 用户数据目录由它决定。
	app.SetName("NENO")

	// 只运行一个实例: 再次启动时把已有窗口带到前台。
	if !app.RequestSingleInstanceLock() {
		return
	}

	dir, err := app.Path(mygo.PathUserData)
	if err != nil {
		log.Fatal(err)
	}
	dataDir := filepath.Join(dir, "neno")
	store, err := neno.Open(dataDir)
	if err != nil {
		log.Fatalf("打开数据目录失败: %v", err)
	}
	cfg := loadConfig(dataDir)
	applyThemeSource(cfg.s.ThemeMode)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine := neno.NewEngine(store)
	engine.SetConfig(cfg.github())

	a := newApp(ctx, store, engine, cfg)
	if !mygo.IsDev() {
		a.appVersion = app.Version()
	}
	var win *mygo.Window
	quitting := false

	show := func() {
		if win == nil {
			return
		}
		if win.IsMinimized() {
			win.Restore()
		}
		win.Show()
		win.Focus()
	}
	app.OnSecondInstance(func([]string, string) { show() })
	a.showMain = show
	a.quitting = func() bool { return quitting }
	a.openAtLogin = app.OpenAtLogin()
	a.setOpenAtLogin = app.SetOpenAtLogin

	app.WhenReady(func() {
		if runtime.GOOS == "darwin" {
			app.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
				{Role: mygo.RoleAppMenu},
				{Role: mygo.RoleEditMenu},
				{Role: mygo.RoleFormatMenu},
				{Role: mygo.RoleViewMenu},
				{Role: mygo.RoleWindowMenu},
			}))
		}
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "NENO",
			Width:     1180,
			Height:    800,
			MinWidth:  minWindowWidth,
			MinHeight: 520,
			StateKey:  "main",
			// 开机时启动的在托盘中运行, 不弹出窗口
			Hidden: app.WasOpenedAtLogin(),
			// 标题栏融入界面: 界面画出可拖动的区域和窗口按钮(macOS 保留红绿灯)
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: drawsWindowButtons(),
			Content:           ui.View(a.view),
		})
		a.attach(win)
		// 数据变化时快速记录小窗也要刷新
		a.post = func(fn func()) {
			win.Update(fn)
			if a.capture.win != nil {
				a.capture.win.Invalidate()
			}
		}
		// 关闭窗口时隐藏到托盘, 从托盘、全局快捷键或再次启动重新打开
		win.OnClose(func(e *mygo.CloseEvent) {
			if quitting {
				return
			}
			if !a.closeToTray() {
				// 设置为关闭时退出
				quitting = true
				engine.SyncNow()
				app.Quit()
				return
			}
			e.PreventDefault()
			win.Hide()
			a.engine.SetForeground(false)
			engine.SyncNow() // 立即推送本地改动
			a.trayNotice()
		})

		trayMenu := mygo.NewMenu([]*mygo.MenuItem{
			{Label: "快速记录", Accelerator: quickNoteShortcut, Click: func(*mygo.MenuItem, *mygo.Window) { a.showCapture() }},
			{Label: "打开 NENO", Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
			{Label: "立即同步", Click: func(*mygo.MenuItem, *mygo.Window) { engine.SyncNow() }},
			mygo.Separator(),
			{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) {
				quitting = true
				app.Quit()
			}},
		})
		// 托盘图标: 左键单击打开窗口, 右键弹出菜单。图标设置了菜单时单击只会打开菜单,
		// 所以平时不设置菜单, 右键时临时设置并弹出。Linux 的 AppIndicator 必须有菜单。
		opts := mygo.TrayOptions{ID: "neno", Icon: trayIcon, ToolTip: "NENO"}
		if runtime.GOOS == "linux" {
			opts.Menu = trayMenu
		}
		tray, err := mygo.NewTray(opts)
		if err != nil {
			log.Printf("创建托盘图标失败: %v", err)
		} else {
			tray.OnClick(show)
			if runtime.GOOS != "linux" {
				tray.OnRightClick(func() {
					tray.SetMenu(trayMenu)
					tray.PopUpMenu()
					tray.SetMenu(nil)
				})
			}
		}

		// 全局快捷键打开快速记录小窗, 不打断手头的事
		if err := mygo.GlobalShortcut.Register(quickNoteShortcut, a.showCapture); err != nil {
			log.Printf("注册全局快捷键 %s 失败: %v", quickNoteShortcut, err)
		}
		engine.Start(ctx)
		a.startUpdateChecks()
		a.startReminder()
	})
	app.OnBeforeQuit(func(*mygo.QuitEvent) { quitting = true })
	// 安装更新后重新启动
	a.quitForUpdate = func() {
		quitting = true
		app.Relaunch()
	}
	app.OnWindowAllClosed(func() {})
	app.OnActivate(func(bool) { show() })

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
