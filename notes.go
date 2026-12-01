package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/openneno/neno_desktop/internal/neno"
)

// syncBadge 显示同步状态。
func (a *App) syncBadge(c *ui.Context) {
	p := a.pal
	cfg := a.engine.Config()
	if !cfg.Configured() {
		return
	}
	// 平时不显示同步状态(后台每隔几秒检查一次远端, 推送本机的修改), 只在从远端
	// 拉取新内容时显示进度; Token 失效需要用户处理, 也会显示。其他错误在设置页查看。
	s := a.status
	switch {
	case s.AuthError:
		row := ui.Row(c).Gap(4).AlignItems(ui.Center).Padding(3, 8).Radius(99).Cursor(ui.CursorPointer).
			Tooltip("点击重新登录")
		row.Children(func() {
			ui.Icon(c, icError).FontSize(13).TextColor(p.danger)
			ui.Text(c, "Token 已失效").FontSize(12).TextColor(p.danger)
		})
		if row.Clicked() {
			a.page = pageSettings
		}
	case s.Error != "" && !s.Syncing && a.store.DirtyCount() > 0:
		// 同步失败(多半是离线), 有修改还没推送出去: 提示一下, 数据都在本机
		n := a.store.DirtyCount()
		row := ui.Row(c).Gap(5).AlignItems(ui.Center).Padding(3, 8).Radius(99).Cursor(ui.CursorPointer).
			Tooltip(s.Error + ", 修改已保存在本机, 联网后会自动同步。点击重试")
		if row.Hovered() {
			row.Background(p.surface2)
		}
		row.Children(func() {
			ui.Box(c).Size(7, 7).Radius(4).Background(ui.Hex("#f59e0b"))
			ui.Text(c, fmt.Sprintf("%d 处修改未同步", n)).FontSize(12).TextColor(p.ink3)
		})
		if row.Clicked() {
			a.engine.SyncNow()
		}
	case s.Pulling && s.Total > 0:
		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(3, 8).Children(func() {
			ui.Spinner(c).FontSize(12)
			ui.Text(c, fmt.Sprintf("正在同步新内容 %d/%d", s.Done, s.Total)).FontSize(12).TextColor(p.ink3).FontFeatures("tnum")
		})
	}
}

// ---------- 笔记卡片 ----------

type cardOptions struct {
	collapsible bool
	keyword     string
	inDetail    bool // 在批注面板中显示
	selected    bool // 用键盘或点击选中
	fullDate    bool // 时间显示日期(不在按天分组的列表中时)
}

const collapsedHeight = 240

func (a *App) noteCard(c *ui.Context, n *neno.Note, o cardOptions) {
	p := a.pal
	if cp := a.editing[n.ID]; cp != nil && !o.inDetail {
		// 进入编辑时编辑器淡入, 所在的行高度平滑变化
		ui.Column(c.Key("edit:" + n.ID)).Transition(popIn).Children(func() {
			a.composerView(c, cp, composerOptions{minHeight: 80, maxHeight: 480, autoFocus: true,
				onSent:   func() { delete(a.editing, n.ID) },
				onCancel: func() { delete(a.editing, n.ID) },
			})
		})
		return
	}
	// 卡片: 平时只有很淡的边框, 指针移上去或选中时才显示操作按钮
	card := ui.Column(c.Key(n.ID)).Background(p.surface).Radius(12).Border(1, p.line).Padding(12, 18, 12, 18).Gap(8)
	// 悬停、选中时边框渐变; 删除时淡出
	card.Transition(hoverFade)
	menuOpen := a.cardMenuOpen[n.ID]
	if menuOpen == nil {
		menuOpen = new(bool)
		a.cardMenuOpen[n.ID] = menuOpen
	}
	hot := card.Hovered() || o.selected || *menuOpen || card.FocusWithin()
	switch {
	case o.selected:
		card.Border(1.5, p.primary)
	case card.Hovered():
		card.Border(1, p.lineStrong)
	}
	onAction := false
	card.Children(func() {
		// 时间和操作
		ui.Row(c).Gap(6).AlignItems(ui.Center).Height(24).Children(func() {
			created := n.Created()
			ts := created.Format("15:04")
			if o.inDetail || o.fullDate {
				ts = created.Format("2006-01-02 15:04")
			}
			ui.Text(c, ts).FontSize(12).TextColor(p.ink3).FontFeatures("tnum").Tooltip(created.Format("2006年1月2日 15:04:05"))
			if n.UpdateAt != "" {
				ui.Text(c, "· 已编辑").FontSize(12).TextColor(p.ink3).Tooltip("编辑于 " + n.Time().Format("2006-01-02 15:04:05"))
			}
			ui.Spacer(c)
			action := func(ic *ui.SVG, label string) ui.Element {
				b := ui.Box(c.Key(label)).Size(26, 26).Center().Radius(6).Label(label).Tooltip(label).Cursor(ui.CursorPointer).Role(ui.RoleButton).
					Transition(hoverFade)
				pressScale(b)
				if b.Hovered() {
					b.Background(p.surface3)
					onAction = true
				}
				// 指针移上卡片时淡入, 离开时淡出
				show := float32(0)
				if hot {
					show = 1
				}
				fadeTo(b, "show", show)
				b.Children(func() { ui.Icon(c, ic).FontSize(15).TextColor(p.ink3) })
				return b
			}
			if !o.inDetail {
				if action(icEdit, "编辑 (E)").Clicked() {
					a.startEdit(n)
				}
				if action(icAnnotate, "批注 (R)").Clicked() {
					a.selected = n.ID
					a.openDetail(n.ID)
				}
			}
			// 菜单按钮一直构建, 菜单打开时指针离开卡片也不会关闭
			action(icMore, "更多操作").PopoverMenuButton(func(m *ui.Menu) { a.noteMenu(m, n, o) },
				ui.PopoverMenuButtonOptions{Open: menuOpen})
		})
		// 批注的对象
		if n.ParentID != "" && !o.inDetail {
			parent := a.store.Note(n.ParentID)
			row := ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(6, 10).Radius(8).Background(p.surface2).Cursor(ui.CursorPointer).
				Label("查看原笔记").Tooltip("查看原笔记").Transition(hoverFade)
			row.Children(func() {
				ui.Icon(c, icParent).FontSize(14).TextColor(p.ink3)
				text := "原笔记已删除"
				if parent != nil {
					text = plainPreview(parent, 60)
				}
				ui.Text(c, text).FontSize(13).TextColor(p.ink2).MaxLines(1).Ellipsis("…").Grow(1)
			})
			if row.Hovered() {
				onAction = true
			}
			if row.Clicked() && parent != nil {
				a.openDetail(parent.ID)
			}
		}
		// 内容
		md := highlightMarkdown(a.markdownOf(n), o.keyword)
		long := o.collapsible && strings.TrimSpace(o.keyword) == "" && isLong(n)
		collapsed := long && !a.expanded[n.ID]
		body := ui.Column(c).Selectable()
		if collapsed {
			black := ui.RGB(0, 0, 0)
			body.MaxHeight(collapsedHeight).ClipY().MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: black, At: 0}, {Color: black, At: 0.75}, {Color: ui.Transparent, At: 1}}})
		}
		body.Children(func() {
			markdown.View(c, md, &a.md)
		})
		if long {
			label := "展开全文"
			if !collapsed {
				label = "收起"
			}
			l := ui.Text(c, label).FontSize(13).TextColor(p.primaryText).Cursor(ui.CursorPointer).AlignSelf(ui.Start).Focusable().Role(ui.RoleButton)
			if l.Clicked() {
				a.expanded[n.ID] = !a.expanded[n.ID]
			}
		}
		// 图片
		if len(n.Images) > 0 {
			ui.Row(c).Wrap().Gap(8).Children(func() {
				for i := range n.Images {
					a.thumbnail(c, n.Images, i)
				}
			})
		}
		// 语音
		for _, au := range n.Audios {
			a.audioClip(c, &clipItem{audio: au}, clipOptions{})
		}
		// 批注
		if cc := a.store.ChildCount(n.ID); cc > 0 && !o.inDetail {
			l := ui.Row(c).Gap(4).AlignItems(ui.Center).Cursor(ui.CursorPointer).AlignSelf(ui.Start).Children(func() {
				ui.Icon(c, icAnnotate).FontSize(14).TextColor(p.primaryText)
				ui.Text(c, fmt.Sprintf("%d 条批注", cc)).FontSize(13).TextColor(p.primaryText)
			})
			if l.Hovered() {
				onAction = true
			}
			if l.Clicked() {
				a.selected = n.ID
				a.openDetail(n.ID)
			}
		}
	})
	card.ContextMenu(func(m *ui.Menu) { a.noteMenu(m, n, o) })
	if !o.inDetail && !onAction {
		if card.DoubleClicked() {
			a.startEdit(n)
		} else if card.Clicked() {
			a.selectNote(n.ID)
		}
	}
}

// isLong 估计笔记是否超过折叠高度。
func isLong(n *neno.Note) bool {
	text := n.PlainText()
	lines := strings.Count(text, "\n") + 1
	return lines > 10 || len([]rune(text)) > 420
}

func (a *App) noteMenu(m *ui.Menu, n *neno.Note, o cardOptions) {
	if m.Item("复制").Chosen() {
		a.svc.WriteClipboard(strings.TrimSpace(n.PlainText()))
		a.toast("已复制")
	}
	if m.Item("编辑").Chosen() {
		if o.inDetail {
			a.detailOpen = false
		}
		a.page = pageNotes
		a.startEdit(n)
		a.scrollToNote(n.ID)
	}
	if !o.inDetail && m.Item("批注").Chosen() {
		a.openDetail(n.ID)
	}
	if m.Item("分享").Chosen() {
		a.openShare(n.ID)
	}
	m.Separator()
	if m.Item("删除").Danger().Chosen() {
		a.askDelete(n.ID)
	}
}

func (a *App) scrollToNote(id string) {
	for i, n := range a.visibleNotes() {
		if n.ID == id {
			a.list.ScrollIntoView(i + 1)
			return
		}
	}
}

func (a *App) toast(msg string) {
	a.pendingToast = msg
	a.post(func() {})
}

// ---------- 图片 ----------

func (a *App) thumbnail(c *ui.Context, images []neno.Image, index int) {
	img := images[index]
	p := a.pal
	bmp := a.noteBitmap(img)
	box := ui.Box(c.Key(img.Key)).Size(112, 112).Radius(8).Clip().Background(p.surface2).Center().Cursor(ui.CursorZoomIn).Label("查看图片")
	box.Children(func() {
		if bmp != nil {
			ui.Image(c, bmp).Size(112, 112).Fit(ui.Cover)
		} else {
			ui.Icon(c, icImage).FontSize(22).TextColor(p.ink3)
		}
	})
	if box.Clicked() {
		items := make([]viewerItem, len(images))
		for i, im := range images {
			items[i] = viewerItem{img: im}
		}
		a.openViewer(items, index)
	}
}

// ---------- 删除 ----------

func (a *App) deleteDialog(c *ui.Context) {
	n := a.store.Note(a.deleteID)
	if n == nil {
		a.confirmDelete = false
		return
	}
	a.modal(c, &a.confirmDelete, func() {
		p := a.pal
		ui.Column(c).Width(380).Padding(20).Gap(12).Children(func() {
			ui.Text(c, "删除这条笔记?").FontSize(16).Bold()
			ui.Text(c, "删除后无法恢复, 同步后其他设备上的这条笔记也会被删除。").FontSize(13).TextColor(p.ink2)
			ui.Text(c, plainPreview(n, 120)).FontSize(13).TextColor(p.ink3).Padding(8, 10).Radius(8).Background(p.surface2)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").AutoFocus().Clicked() {
					a.confirmDelete = false
				}
				del := ui.PrimaryButton(c, "删除").Background(p.danger)
				if del.Clicked() {
					id := a.deleteID
					a.confirmDelete = false
					delete(a.editing, id)
					a.removeNote(id)
				}
			})
		})
	})
}

// ---------- 批注面板 ----------

// detailDialog 在窗口不够宽时用对话框显示笔记详情和批注。
func (a *App) detailDialog(c *ui.Context) {
	n := a.store.Note(a.detailID)
	if n == nil {
		a.detailOpen = false
		return
	}
	if a.detailInline() {
		return // 显示在右侧面板
	}
	a.modal(c, &a.detailOpen, func() {
		w, h := dialogSize(c, 620, 0.88)
		ui.Column(c).Width(w).MaxHeight(h).Children(func() {
			a.detailBody(c, n, true)
		})
	})
}

// dialogInset 是 ui.Modal 的面板占去的宽高: 面板离窗口边缘 20, 内边距 20, 两边共 80。
const dialogInset = 80

// dialogSize 返回对话框内容的宽度和最大高度: 宽度最多 width, 高度最多窗口的 heightRatio,
// 都不超出 ui.Modal 的面板, 窗口窄时内容不会伸到面板外面。
func dialogSize(c *ui.Context, width, heightRatio float32) (float32, float32) {
	ww, wh := c.Size()
	return max(min(width, ww-dialogInset), 0), max(min(wh*heightRatio, wh-dialogInset), 0)
}

// detailPanel 在窗口够宽时把笔记详情和批注显示在右侧, 不遮住列表。
func (a *App) detailPanel(c *ui.Context) {
	n := a.store.Note(a.detailID)
	if n == nil {
		a.detailOpen = false
		return
	}
	p := a.pal
	// 面板从右边滑进来, 列表同时平滑变窄; 关闭时反过来
	ui.Column(c.Key("detail")).Width(detailWidth).Shrink(0).Background(p.surface).
		BorderWidth(0, 0, 0, 1).BorderColor(p.line).Transition(panelSlide).Children(func() {
		a.detailBody(c, n, false)
	})
}

// detailBody 是笔记详情: 原笔记、这条笔记、它的批注和写批注的编辑器。
func (a *App) detailBody(c *ui.Context, n *neno.Note, dialog bool) {
	p := a.pal
	ui.Row(c).Padding(14, 12, 10, 20).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, "笔记详情").FontSize(15).Bold().Grow(1)
		label := "关闭"
		if !dialog {
			label = "关闭 (Esc)"
		}
		if a.iconButton(c, icClose, label).Clicked() {
			a.detailOpen = false
		}
	})
	ui.Scroll(c).Grow(1).Shrink(1).Children(func() {
		// 换一条笔记时, 内容轻轻上浮淡入, 不整块闪一下
		ui.Column(c.Key("detail:"+n.ID)).Padding(0, 16, 20, 16).Gap(10).Transition(pageEnter).Children(func() {
			if parent := a.store.Note(n.ParentID); parent != nil {
				row := ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(6, 10).Radius(8).Background(p.surface2).Cursor(ui.CursorPointer).
					Tooltip("查看原笔记")
				row.Children(func() {
					ui.Icon(c, icParent).FontSize(14).TextColor(p.ink3)
					ui.Text(c, plainPreview(parent, 60)).FontSize(13).TextColor(p.ink2).MaxLines(1).Ellipsis("…").Grow(1)
				})
				if row.Clicked() {
					a.openDetail(parent.ID)
				}
			}
			a.noteCard(c, n, cardOptions{inDetail: true})
			children := a.store.Children(n.ID)
			if len(children) > 0 {
				ui.Text(c, fmt.Sprintf("批注 · %d", len(children))).FontSize(13).TextColor(p.ink3).MarginY(4)
			}
			for _, child := range children {
				col := ui.Column(c.Key(child.ID))
				if isFresh(child.Created()) {
					col.Transition(noteEnter)
				}
				col.Children(func() {
					a.noteBox(c, child.ID, func() {
						a.noteCard(c, child, cardOptions{inDetail: true})
						if cc := a.store.ChildCount(child.ID); cc > 0 {
							l := ui.Text(c, fmt.Sprintf("查看 %d 条批注", cc)).FontSize(13).TextColor(p.primaryText).Cursor(ui.CursorPointer).Padding(4, 18)
							if l.Clicked() {
								a.openDetail(child.ID)
							}
						}
					})
				})
			}
			if a.detailComp != nil {
				a.composerView(c, a.detailComp, composerOptions{minHeight: 60, maxHeight: 240, autoFocus: dialog || a.detailFocus, compact: !dialog,
					onEscape: func() {
						// 批注没写内容时 Esc 关闭详情, 否则只离开编辑器
						if a.detailComp.empty() {
							a.detailOpen = false
						}
						a.blurAll = true
					},
				})
				a.detailFocus = false
			}
		})
	})
}
