package main

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// 快速记录: 在任何程序中按 Ctrl+Shift+N, 屏幕上方弹出一个只有编辑器的小窗,
// Ctrl+Enter 保存后自动消失, Esc 或切到别的窗口时收起(草稿保留), 不打断手头的事。

const (
	captureWidth  = 560
	captureHeight = 300
)

type captureState struct {
	win   *mygo.Window
	comp  *composer
	focus bool
	saved bool // 刚保存过, 用于提示
}

// showCapture 显示快速记录小窗, 已经显示时收起。
func (a *App) showCapture() {
	cs := &a.capture
	if cs.comp == nil {
		cs.comp = newComposer(a, "", "")
	}
	if a.win == nil {
		return // 测试中没有窗口
	}
	if cs.win == nil {
		cs.win = mygo.NewWindow(mygo.WindowOptions{
			Title:             "快速记录",
			Width:             captureWidth,
			Height:            captureHeight,
			MinWidth:          420,
			MinHeight:         200,
			Hidden:            true,
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: true,
			AlwaysOnTop:       true,
			SkipTaskbar:       true,
			Content:           ui.View(a.captureView),
		})
		cs.win.OnClose(func(e *mygo.CloseEvent) {
			if !a.quitting() {
				e.PreventDefault()
				cs.win.Hide()
			}
		})
		// 切到别的窗口时收起, 草稿保留, 下次打开还在
		cs.win.OnBlur(func() { cs.win.Hide() })
	} else if cs.win.IsVisible() && cs.win.IsFocused() {
		cs.win.Hide()
		return
	}
	// 放在指针所在屏幕的上方三分之一处, 与系统的搜索框相同
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	w, h := cs.win.Size()
	cs.win.SetPosition(d.WorkArea.X+(d.WorkArea.Width-w)/2, d.WorkArea.Y+(d.WorkArea.Height-h)/4)
	cs.focus = true
	cs.saved = false
	cs.win.Show()
	cs.win.Focus()
}

func (a *App) hideCapture() {
	if a.capture.win != nil {
		a.capture.win.Hide()
	}
}

// captureView 是快速记录小窗的界面: 整个窗口就是一张纸, 上面一行可以拖动的标题,
// 中间是编辑器, 下面一行只有常用的工具和保存按钮。
func (a *App) captureView(c *ui.Context) {
	a.prepareFrame(c)
	cs := &a.capture
	p := a.pal
	if c.Shortcut(0, ui.KeyEscape) {
		a.hideCapture()
	}
	ui.Column(c).Fill().Background(p.surface).Children(func() {
		ui.Row(c).Height(40).Shrink(0).Gap(8).AlignItems(ui.Center).Padding(0, 8, 0, 22).DragWindow().Children(func() {
			ui.Icon(c, icLogo).FontSize(14).TextColor(p.primary)
			ui.Text(c, "快速记录").FontSize(13).TextColor(p.ink2)
			ui.Spacer(c)
			cl := ui.Box(c).Size(28, 28).Center().Radius(7).Cursor(ui.CursorPointer).Role(ui.RoleButton).
				Label("收起 (Esc)").Tooltip("收起 (Esc)")
			if cl.Hovered() {
				cl.Background(p.surface2)
			}
			cl.Children(func() { ui.Icon(c, icClose).FontSize(16).TextColor(p.ink3) })
			if cl.Clicked() {
				a.hideCapture()
			}
		})
		focus := cs.focus
		cs.focus = false
		a.composerView(c, cs.comp, composerOptions{
			bare: true, compact: true, autoFocus: focus,
			hint: "Ctrl ↵ 保存 · Esc 收起", sendLabel: "保存",
			onSent: func() {
				cs.saved = true
				a.hideCapture()
			},
			onEscape: a.hideCapture,
		})
	})
}

// newFromClipboard 用剪贴板中的文字(或图片)新建一条笔记的草稿。
func (a *App) newFromClipboard() {
	text := strings.TrimSpace(a.svc.ReadClipboard())
	a.openComposer()
	if text != "" {
		a.composer.insertText(text)
		return
	}
	if !a.composer.pasteImage(a.svc) {
		a.toast("剪贴板中没有文字或图片")
	}
}

// acceptDrop 让主窗口接受从其他程序拖进来的文字和链接: 松开后放进编辑器。
func (a *App) acceptDrop(c *ui.Context, root ui.Element) {
	opts := transfer.DropOptions{Formats: []transfer.Format{transfer.Text, transfer.URIList}}
	if _, over := ui.DataDragOver(root, opts); over {
		a.dropHint = true
	} else {
		a.dropHint = false
	}
	if drop, ok := ui.DropData(root, opts); ok {
		text := ""
		if b, err := drop.Data.Read(transfer.Text); err == nil {
			text = string(b)
		} else if urls, err := drop.Data.URLs(); err == nil {
			text = strings.Join(urls, "\n")
		}
		if text = strings.TrimSpace(text); text != "" {
			a.openComposer()
			a.composer.insertText(text)
		}
	}
	// 拖进来的图片文件
	var images []string
	for _, f := range root.DroppedFiles() {
		if isImageFile(f) {
			images = append(images, f)
		}
	}
	if len(images) > 0 {
		a.openComposer()
		for _, f := range images {
			a.composer.addImageFile(f)
		}
	}
}

// dropOverlay 是拖动文字到窗口上时的提示。
func (a *App) dropOverlay(c *ui.Context) {
	if !a.dropHint {
		return
	}
	p := a.pal
	ui.Box(c.Key("drop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().ZIndex(30).Center().
		Background(p.primary.Alpha(0.08)).Border(2, p.primary).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(10, 18).Radius(99).Background(p.surface).
			Shadow(0, 8, 24, -6, ui.RGBA(0, 0, 0, 0.2)).Children(func() {
			ui.Icon(c, icQuill).FontSize(16).TextColor(p.primaryText)
			ui.Text(c, "松开以新建笔记").FontSize(14)
		})
	})
}
