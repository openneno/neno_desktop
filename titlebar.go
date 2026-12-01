package main

import (
	"runtime"

	"github.com/egoist/mygo/ui"
)

// 窗口没有系统标题栏(TitleBarHidden): 界面顶部是可以拖动窗口的区域,
// Windows 和 Linux 上由界面画出最小化、最大化、关闭按钮; macOS 保留系统的红绿灯。

const titleBarHeight = 40

// drawsWindowButtons 返回界面是否自己画窗口按钮。
func drawsWindowButtons() bool { return runtime.GOOS != "darwin" }

// titleBar 是主区域顶部的一条: 拖动窗口, 侧栏开关, 窗口按钮。
func (a *App) titleBar(c *ui.Context) {
	p := a.pal
	bar := c.TitleBar()
	left := float32(12)
	if !a.sidebarInline() {
		left = max(left, bar.Left+8) // macOS 的红绿灯在左上角
	}
	row := ui.Row(c.Key("titlebar")).Height(max(titleBarHeight, bar.Height)).Shrink(0).AlignItems(ui.Center).
		Padding(0, bar.Right, 0, left).DragWindow()
	if row.WindowDoubleClicked() && a.win != nil {
		a.toggleMaximize()
	}
	row.Children(func() {
		if !a.sidebarInline() {
			if a.iconButton(c, icSidebar, "显示侧栏 (Ctrl+\\)").Clicked() {
				a.toggleSidebar()
			}
			ui.Box(c).Size(30, 30).Radius(8).Background(p.primary).Center().Margin(0, 0, 0, 6).Children(func() {
				ui.Icon(c, icLogo).FontSize(16).TextColor(ui.RGB(255, 255, 255))
			})
		}
		ui.Spacer(c)
		if drawsWindowButtons() {
			a.windowButtons(c)
		}
	})
}

func (a *App) toggleMaximize() {
	if a.win == nil {
		return
	}
	if a.win.IsMaximized() {
		a.win.Unmaximize()
	} else {
		a.win.Maximize()
	}
}

type windowGlyph int

const (
	glyphMinimize windowGlyph = iota
	glyphMaximize
	glyphRestore
	glyphClose
)

// windowButtons 画出 Windows 风格的三个按钮, 高度与标题栏相同, 贴着窗口右上角。
func (a *App) windowButtons(c *ui.Context) {
	p := a.pal
	maximized := a.win != nil && a.win.IsMaximized()
	button := func(g windowGlyph, label string) ui.Element {
		b := ui.Box(c.Key(label)).Size(46, titleBarHeight).Label(label).Tooltip(label).Role(ui.RoleButton)
		hover := b.Hovered()
		bg, fg := ui.Transparent, p.ink2
		switch {
		case g == glyphClose && b.Pressed():
			bg, fg = ui.Hex("#f1707a"), ui.RGB(255, 255, 255)
		case g == glyphClose && hover:
			bg, fg = ui.Hex("#e81123"), ui.RGB(255, 255, 255)
		case b.Pressed():
			bg = p.surface3
		case hover:
			bg = p.surface2
		}
		if !c.WindowActive() && !hover {
			fg = p.ink3
		}
		b.Background(bg).Draw(func(pt *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			const s = 5 // 图形的半边长, 10 DIP 见方
			w := float32(1)
			switch g {
			case glyphMinimize:
				pt.Line(cx-s, cy, cx+s, cy, w, fg)
			case glyphMaximize:
				pt.Stroke(ui.Rect{X: cx - s, Y: cy - s, W: 2 * s, H: 2 * s}, fg, 1, w)
			case glyphRestore:
				pt.Stroke(ui.Rect{X: cx - s, Y: cy - s + 2, W: 2*s - 2, H: 2*s - 2}, fg, 1, w)
				pt.Line(cx-s+2, cy-s, cx+s, cy-s, w, fg)
				pt.Line(cx+s, cy-s, cx+s, cy+s-2, w, fg)
			case glyphClose:
				x := new(ui.Path).MoveTo(cx-s, cy-s).LineTo(cx+s, cy+s).MoveTo(cx+s, cy-s).LineTo(cx-s, cy+s)
				pt.StrokePath(x, w, fg)
			}
		})
		return b
	}
	ui.Row(c).AlignSelf(ui.Start).Children(func() {
		if button(glyphMinimize, "最小化").Clicked() && a.win != nil {
			a.win.Minimize()
		}
		g, label := glyphMaximize, "最大化"
		if maximized {
			g, label = glyphRestore, "向下还原"
		}
		// MaximizeButton: Windows 11 悬停时显示贴靠布局
		if button(g, label).MaximizeButton().Clicked() {
			a.toggleMaximize()
		}
		if button(glyphClose, "关闭").Clicked() && a.win != nil {
			a.win.Close()
		}
	})
}

// minWindowWidth 是窗口的最小宽度: 刚好放下编辑器的工具栏和两侧的留白。
const (
	minWindowWidth  = 540
	minContentWidth = 600 // 侧栏旁边内容区至少要有的宽度, 不够时侧栏自动收起
)

// sidebarInline 返回侧栏是否显示在内容左边。
func (a *App) sidebarInline() bool { return !a.sidebarHidden && !a.narrow }

func (a *App) sidebarSpace() float32 {
	if a.sidebarInline() {
		return sidebarWidth + 1
	}
	return 0
}

// toggleSidebar 显示或隐藏侧栏: 窗口窄时打开或关闭抽屉。
func (a *App) toggleSidebar() {
	if a.narrow {
		a.drawerOpen = !a.drawerOpen
		return
	}
	a.setSidebarHidden(!a.sidebarHidden)
}

// sidebarDrawer 在窗口窄时把侧栏作为抽屉浮在内容上, 点击外面或选择页面后关闭。
func (a *App) sidebarDrawer(c *ui.Context) {
	if !a.drawerOpen || !a.narrow {
		return
	}
	page, tag, date := a.page, a.filterTag, a.filterDate
	scrim := ui.Box(c.Key("scrim")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGBA(0, 0, 0, 0.28)).ZIndex(20).
		Transition(backdropFade)
	if scrim.Clicked() {
		a.drawerOpen = false
	}
	ui.Row(c.Key("drawer")).Absolute().Top(0).Left(0).Bottom(0).ZIndex(21).Background(a.pal.canvas).
		Shadow(0, 0, 32, 0, ui.RGBA(0, 0, 0, 0.25)).Transition(drawerSlide).Children(func() {
		a.sidebar(c)
	})
	if c.Shortcut(0, ui.KeyEscape) {
		a.drawerOpen = false
	}
	if a.page != page || a.filterTag != tag || a.filterDate != date {
		a.drawerOpen = false
	}
}

func (a *App) setSidebarHidden(hidden bool) {
	a.sidebarHidden = hidden
	a.cfg.s.SidebarHidden = hidden
	a.cfg.save()
}
