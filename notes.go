package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/openneno/neno_desktop/internal/neno"
)

const contentWidth = 720

func (a *App) notesPage(c *ui.Context) {
	p := a.pal
	notes := a.visibleNotes()
	filtered := !a.query().Empty()

	ui.Column(c).Fill().Children(func() {
		// 标题栏
		ui.Row(c).Padding(0, a.padX, 10, a.padX).Children(func() {
			ui.Row(c).Grow(1).MaxWidth(contentWidth).Margin(0, ui.Auto).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.notesTitle()).FontSize(20).Bold().MaxLines(1).Ellipsis("…").Shrink(1)
				a.syncBadge(c)
				ui.Spacer(c)
				sf := ui.SearchField(c.Key("search"), &a.search).Placeholder("搜索笔记").Width(240).Label("搜索笔记")
				if a.focusSearch {
					sf.Focus()
					a.focusSearch = false
				}
				if sf.Changed() {
					a.list.ScrollTo(0, ui.Start)
				}
			})
		})
		if a.status.Pulling && a.status.Total > 0 {
			ui.Progress(c, float64(a.status.Done)/float64(max(a.status.Total, 1))).Height(2).Label("正在同步")
		}

		n := len(notes) + 2 // 编辑器 + 笔记 + 底部
		ui.List(c, &a.list, n, func(i int) {
			ui.Row(c).Padding(0, a.padX).Children(func() {
				ui.Column(c).Grow(1).MaxWidth(contentWidth).Margin(0, ui.Auto).Children(func() {
					switch {
					case i == 0:
						a.listHeader(c, filtered, len(notes))
					case i == n-1:
						a.listFooter(c, filtered, len(notes))
					default:
						a.noteCard(c, notes[i-1], cardOptions{collapsible: true, keyword: a.search})
					}
				})
			})
		}).Grow(1).Gap(12).Padding(4, 0, 24, 0)
	})
	_ = p
}

func (a *App) notesTitle() string {
	switch {
	case a.filterTag != "":
		return a.filterTag
	case a.filterDate != "":
		if t, err := time.ParseInLocation("2006-01-02", a.filterDate, time.Local); err == nil {
			return t.Format("2006年1月2日")
		}
		return a.filterDate
	case strings.TrimSpace(a.search) != "":
		return "搜索结果"
	}
	return "全部笔记"
}

// listHeader 是列表的第一行: 编辑器和筛选提示。
func (a *App) listHeader(c *ui.Context, filtered bool, count int) {
	p := a.pal
	ui.Column(c.Key("header")).Gap(12).Children(func() {
		if !filtered || a.filterTag != "" {
			a.composerView(c, a.composer, composerOptions{minHeight: 64, maxHeight: 360})
		}
		if filtered {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 12).Radius(10).Background(p.surface2).Children(func() {
				desc := ""
				switch {
				case a.filterTag != "":
					desc = a.filterTag + " 的笔记"
				case a.filterDate != "":
					desc = a.filterDate + " 的笔记"
				default:
					desc = "包含 “" + strings.TrimSpace(a.search) + "” 的笔记"
				}
				ui.Icon(c, icSearch).FontSize(15).TextColor(p.ink3)
				ui.Text(c, fmt.Sprintf("%s · %d 条", desc, count)).FontSize(13).TextColor(p.ink2).Grow(1)
				if ui.Button(c, "取消筛选").Clicked() {
					a.clearFilter()
				}
			})
		}
	})
}

func (a *App) listFooter(c *ui.Context, filtered bool, count int) {
	p := a.pal
	ui.Column(c.Key("footer")).AlignItems(ui.Center).Padding(16, 0).Gap(10).Children(func() {
		switch {
		case count == 0 && filtered:
			ui.Icon(c, icSearch).FontSize(28).TextColor(p.ink3)
			ui.Text(c, "没有找到相关笔记").TextColor(p.ink3)
			if ui.Button(c, "查看全部").Clicked() {
				a.clearFilter()
			}
		case count == 0:
			ui.Icon(c, icQuill).FontSize(28).TextColor(p.ink3)
			ui.Text(c, "还没有笔记, 在上面写下第一条想法吧").TextColor(p.ink3)
		default:
			ui.Text(c, fmt.Sprintf("已经到底了 · 共 %d 条", count)).FontSize(12).TextColor(p.ink3)
		}
	})
}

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
}

const collapsedHeight = 240

func (a *App) noteCard(c *ui.Context, n *neno.Note, o cardOptions) {
	p := a.pal
	if cp := a.editing[n.ID]; cp != nil && !o.inDetail {
		ui.Column(c.Key(n.ID)).Children(func() {
			a.composerView(c, cp, composerOptions{minHeight: 80, maxHeight: 480, autoFocus: true,
				onSent:   func() { delete(a.editing, n.ID) },
				onCancel: func() { delete(a.editing, n.ID) },
			})
		})
		return
	}
	card := a.card(c.Key(n.ID)).Padding(14, 18, 12, 18).Gap(8)
	card.Children(func() {
		// 时间和菜单
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ts := n.Created().Format("2006-01-02 15:04:05")
			ui.Text(c, ts).FontSize(12).TextColor(p.ink3).Tooltip(n.CreatedAt)
			if n.UpdateAt != "" {
				ui.Text(c, "· 已编辑").FontSize(12).TextColor(p.ink3).Tooltip("编辑于 " + n.Time().Format("2006-01-02 15:04:05"))
			}
			ui.Spacer(c)
			ui.Box(c).Size(26, 26).Center().Radius(6).Label("更多操作").Cursor(ui.CursorPointer).
				PopoverMenuButton(func(m *ui.Menu) { a.noteMenu(m, n, o) }).Children(func() {
				ui.Icon(c, icMore).FontSize(16).TextColor(p.ink3)
			})
		})
		// 批注的对象
		if n.ParentID != "" && !o.inDetail {
			parent := a.store.Note(n.ParentID)
			row := ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(6, 10).Radius(8).Background(p.surface2).Cursor(ui.CursorPointer).
				Label("查看原笔记").Tooltip("查看原笔记")
			row.Children(func() {
				ui.Icon(c, icParent).FontSize(14).TextColor(p.ink3)
				text := "原笔记已删除"
				if parent != nil {
					text = plainPreview(parent, 60)
				}
				ui.Text(c, text).FontSize(13).TextColor(p.ink2).MaxLines(1).Ellipsis("…").Grow(1)
			})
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
			if l.Clicked() {
				a.openDetail(n.ID)
			}
		}
	})
	card.ContextMenu(func(m *ui.Menu) { a.noteMenu(m, n, o) })
	if card.DoubleClicked() && !o.inDetail {
		a.startEdit(n)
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

type bitmapEntry struct {
	bmp     *ui.Bitmap
	loading bool
	missing bool
}

// noteBitmap 返回笔记图片的缩略图, 第一次时在后台读取。
func (a *App) noteBitmap(img neno.Image) *ui.Bitmap {
	e := a.bitmaps[img.Key]
	if e == nil {
		e = &bitmapEntry{loading: true}
		a.bitmaps[img.Key] = e
		go func() {
			path := a.store.MediaFile(neno.KindPic, img.Key)
			var bmp *ui.Bitmap
			if path != "" {
				if data, err := os.ReadFile(path); err == nil {
					bmp, _ = ui.DecodeBitmap(data)
				}
			}
			a.post(func() {
				e.loading = false
				e.bmp = bmp
				e.missing = bmp == nil
				if e.missing {
					// 图片可能还没有同步下来, 稍后再试
					delete(a.bitmaps, img.Key)
					a.bitmapRetry = time.Now().Add(5 * time.Second)
				}
			})
		}()
	}
	return e.bmp
}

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
	ui.Modal(c, &a.confirmDelete, func() {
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
					a.store.Delete(id)
				}
			})
		})
	})
}

// ---------- 批注面板 ----------

func (a *App) detailDialog(c *ui.Context) {
	n := a.store.Note(a.detailID)
	if n == nil {
		a.detailOpen = false
		return
	}
	ui.Modal(c, &a.detailOpen, func() {
		p := a.pal
		_, h := c.Size()
		ui.Column(c).Width(620).MaxHeight(h * 0.88).Children(func() {
			ui.Row(c).Padding(14, 16, 10, 20).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "笔记详情").FontSize(16).Bold().Grow(1)
				if a.iconButton(c, icClose, "关闭").Clicked() {
					a.detailOpen = false
				}
			})
			ui.Scroll(c).Grow(1).Shrink(1).Children(func() {
				ui.Column(c).Padding(0, 20, 20, 20).Gap(12).Children(func() {
					if parent := a.store.Note(n.ParentID); parent != nil {
						row := ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(6, 10).Radius(8).Background(p.surface2).Cursor(ui.CursorPointer)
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
						ui.Column(c.Key(child.ID)).Children(func() {
							a.noteCard(c, child, cardOptions{inDetail: true})
							if cc := a.store.ChildCount(child.ID); cc > 0 {
								l := ui.Text(c, fmt.Sprintf("查看 %d 条批注", cc)).FontSize(13).TextColor(p.primaryText).Cursor(ui.CursorPointer).Padding(4, 18)
								if l.Clicked() {
									a.openDetail(child.ID)
								}
							}
						})
					}
					if a.detailComp != nil {
						a.composerView(c, a.detailComp, composerOptions{minHeight: 60, maxHeight: 240, autoFocus: true})
					}
				})
			})
		})
	})
}
