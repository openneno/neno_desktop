package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const sidebarWidth = 268

func (a *App) sidebar(c *ui.Context) {
	p := a.pal
	// 侧边栏收起、展开时宽度平滑变化
	ui.Scroll(c.Key("sidebar")).Width(sidebarWidth).Shrink(0).FillHeight().Transition(sidebarSlide).Children(func() {
		top := max(c.TitleBar().Bottom+4, 10)
		ui.Column(c).Padding(top, 16, 24, 20).Gap(14).Children(func() {
			// 标题栏: NENO + GitHub / 深浅色 / 设置 / 隐藏侧栏, 空白处可以拖动窗口
			ui.Row(c).AlignItems(ui.Center).Gap(6).DragWindow().Children(func() {
				ui.Box(c).Size(30, 30).Radius(8).Background(p.primary).Center().Children(func() {
					ui.Icon(c, icLogo).FontSize(18).TextColor(ui.RGB(255, 255, 255))
				})
				ui.Text(c, "NENO").FontSize(17).Bold().Grow(1)
				if a.iconButton(c, icGithub, "GitHub").Clicked() {
					go mygo.Shell.OpenExternal("https://github.com/openneno/neno")
				}
				darkIcon, darkLabel := icMoon, "切换到深色"
				if a.pal.dark {
					darkIcon, darkLabel = icSun, "切换到浅色"
				}
				if a.iconButton(c, darkIcon, darkLabel).Clicked() {
					mode := "dark"
					if a.pal.dark {
						mode = "light"
					}
					a.setThemeMode(mode)
				}
				set := a.iconButton(c, icSettings, "设置")
				if a.page == pageSettings {
					set.Background(p.primarySoft)
				}
				if set.Clicked() {
					a.page = pageSettings
				}
				if a.iconButton(c, icSidebar, `隐藏侧栏 (Ctrl+\)`).Clicked() {
					if a.drawerOpen {
						a.drawerOpen = false
					} else {
						a.setSidebarHidden(true)
					}
				}
			})

			// 统计和热力图
			// 统计: 一行数字, 热力图可以收起, 把地方留给标签
			showMap := !a.cfg.s.HeatmapHidden
			a.card(c).Padding(12, 14).Gap(10).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					stat := func(n int, label string) {
						ui.Row(c).Grow(1).Basis(0).Gap(4).AlignItems(ui.Baseline).Children(func() {
							ui.Text(c, fmt.Sprint(n)).FontSize(17).Bold().FontFeatures("tnum")
							ui.Text(c, label).FontSize(12).TextColor(p.ink3)
						})
					}
					stat(len(a.notes), "笔记")
					stat(len(a.allTags), "标签")
					stat(a.dayCount(), "天")
					ic, label := icArrowDown, "收起热力图"
					if !showMap {
						ic, label = icArrowRight, "显示热力图"
					}
					t := ui.Box(c).Size(22, 22).Center().Radius(6).Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(label).Tooltip(label).Transition(hoverFade)
					if t.Hovered() {
						t.Background(p.surface3)
					}
					t.Children(func() { ui.Icon(c, ic).FontSize(14).TextColor(p.ink3) })
					if t.Clicked() {
						a.cfg.s.HeatmapHidden = showMap
						a.cfg.save()
					}
				})
				if showMap {
					a.heatmap(c)
				}
			})

			// 页面
			ui.Column(c).Gap(2).Label("页面").Children(func() {
				all := a.page == pageNotes && a.filterTag == "" && a.filterDate == ""
				if a.navItem(c, icQuill, "全部笔记", all).Clicked() {
					a.page = pageNotes
					a.clearFilter()
				}
				if a.navItem(c, icCalendar, "每日回顾", a.page == pageDaily).Clicked() {
					a.page = pageDaily
					a.daily.loaded = false
				}
				if a.navItem(c, icFootprint, "随机漫步", a.page == pageLuck).Clicked() {
					a.page = pageLuck
					a.luck.loaded = false
				}
			})

			// 置顶标签
			if len(a.tagSettings.Tags) > 0 {
				ui.Column(c).Gap(2).Children(func() {
					a.sectionTitle(c, "置顶")
					for _, tag := range a.tagSettings.Tags {
						a.tagRow(c.Key("pin:"+tag), tag, tag, 0, false, true)
					}
				})
			}

			// 全部标签: 标签多时可以过滤
			if len(a.allTags) > 0 {
				ui.Column(c).Gap(2).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Children(func() {
						a.sectionTitle(c, "标签").Grow(1)
					})
					if len(a.allTags) > 8 {
						ui.SearchField(c.Key("tagfilter"), &a.tagFilter).Placeholder("过滤标签").Label("过滤标签").Margin(0, 4, 6, 4)
					}
					if q := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(a.tagFilter, "#"))); q != "" {
						found := false
						for _, tag := range a.allTags {
							if strings.Contains(strings.ToLower(tag), q) {
								found = true
								a.tagRow(c.Key("f:"+tag), tag, tag, 0, false, false)
							}
						}
						if !found {
							ui.Text(c, "没有匹配的标签").FontSize(12).TextColor(p.ink3).Padding(6, 10)
						}
						return
					}
					for _, node := range buildTagTree(a.allTags) {
						a.tagNode(c, node, 0)
					}
				})
			}
		})
	})
	ui.Box(c).Width(1).FillHeight().Background(p.line)
}

func (a *App) sectionTitle(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(12).TextColor(a.pal.ink3).Padding(6, 10, 4, 10)
}

func (a *App) navItem(c *ui.Context, ic *ui.SVG, label string, selected bool) ui.Element {
	p := a.pal
	row := ui.Row(c.Key(label)).Gap(10).AlignItems(ui.Center).Padding(8, 10).Radius(8).
		Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(label).Transition(hoverFade)
	color := p.ink2
	switch {
	case selected:
		row.Background(p.primarySoft)
		color = p.primaryText
	case row.Hovered():
		row.Background(p.surface3)
	}
	row.Children(func() {
		ui.Icon(c, ic).FontSize(17).TextColor(color)
		t := ui.Text(c, label).TextColor(color).FontSize(14)
		if selected {
			t.Bold()
		}
	})
	return row
}

// ---------- 标签树 ----------

type tagNode struct {
	tag      string // 完整的标签, 如 #读书/小说
	show     string // 显示的名字, 如 小说
	children []*tagNode
}

// buildTagTree 与网页版一致: 按 "/" 拆分成多级标签。
func buildTagTree(tags []string) []*tagNode {
	nodes := map[string]*tagNode{}
	var roots []*tagNode
	for _, tag := range tags {
		parts := strings.Split(tag, "/")
		path := ""
		var parent *tagNode
		for _, part := range parts {
			if path == "" {
				path = part
			} else {
				path += "/" + part
			}
			n, ok := nodes[path]
			if !ok {
				n = &tagNode{tag: path, show: part}
				nodes[path] = n
				if parent == nil {
					roots = append(roots, n)
				} else {
					parent.children = append(parent.children, n)
				}
			}
			parent = n
		}
	}
	return roots
}

func (a *App) tagNode(c *ui.Context, n *tagNode, depth int) {
	open := a.tagsOpen[n.tag]
	a.tagRow(c.Key("tag:"+n.tag), n.tag, n.show, depth, len(n.children) > 0, false)
	if open {
		for _, child := range n.children {
			a.tagNode(c, child, depth+1)
		}
	}
}

// tagRow 是侧边栏中的一个标签: 点击筛选, 右键或 ··· 菜单置顶、设置图标、重命名。
func (a *App) tagRow(c *ui.Context, tag, show string, depth int, hasChildren, pinned bool) {
	p := a.pal
	selected := a.page == pageNotes && a.filterTag == tag
	row := ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(6, 8, 6, float32(10+depth*14)).Radius(8).
		Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(tag).Transition(hoverFade)
	color := p.ink2
	switch {
	case selected:
		row.Background(p.primarySoft)
		color = p.primaryText
	case row.Hovered():
		row.Background(p.surface3)
	}
	menu := func(m *ui.Menu) {
		pinLabel := "置顶"
		if a.tagSettings.IsPinned(tag) {
			pinLabel = "取消置顶"
		}
		if m.Item(pinLabel).Chosen() {
			a.store.TogglePin(tag)
		}
		if m.Item("设置图标").Chosen() {
			a.iconTag, a.iconText, a.iconOpen = tag, a.tagSettings.Icons[tag], true
		}
		if !pinned || true {
			if m.Item("重命名").Chosen() {
				a.renaming, a.renameText, a.renameOpen = tag, strings.TrimPrefix(tag, "#"), true
			}
		}
	}
	row.ContextMenu(menu)
	var more ui.Element
	row.Children(func() {
		if hasChildren {
			arrow := icArrowRight
			if a.tagsOpen[tag] {
				arrow = icArrowDown
			}
			tg := ui.Box(c).Size(16, 16).Center().Cursor(ui.CursorPointer).Label("展开子标签").Children(func() {
				ui.Icon(c, arrow).FontSize(14).TextColor(p.ink3)
			})
			if tg.Clicked() {
				a.tagsOpen[tag] = !a.tagsOpen[tag]
			}
		} else if depth > 0 || !pinned {
			ui.Box(c).Size(16, 16)
		}
		if icon := a.tagSettings.Icons[tag]; icon != "" {
			ui.Text(c, icon).FontSize(14).Width(18)
		} else {
			ui.Icon(c, icHashtag).FontSize(15).TextColor(p.ink3)
		}
		label := show
		if depth == 0 {
			label = strings.TrimPrefix(show, "#")
		}
		ui.Text(c, label).TextColor(color).FontSize(14).Grow(1).MaxLines(1).Ellipsis("…")
		if pinned {
			ui.Icon(c, icPin).FontSize(13).TextColor(p.ink3)
		}
		// 菜单按钮一直构建(只是不显示): 菜单打开后指针离开这一行时按钮不能消失,
		// 否则菜单随之关闭, 选中的项目也收不到 Chosen
		open := a.tagMenuOpen[tag]
		if open == nil {
			open = new(bool)
			a.tagMenuOpen[tag] = open
		}
		more = ui.Box(c).Size(20, 20).Center().Radius(5).Label("更多操作").Cursor(ui.CursorPointer).
			PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{Open: open}).Transition(hoverFade)
		// 指针移上这一行时淡入
		show := float32(0)
		if row.Hovered() || row.FocusWithin() || *open {
			show = 1
		}
		fadeTo(more, "show", show)
		if more.Hovered() || *open {
			more.Background(p.surface2)
		}
		more.Children(func() {
			ui.Icon(c, icMore).FontSize(14).TextColor(p.ink3)
		})
	})
	if row.Clicked() && !more.Hovered() && !*a.tagMenuOpen[tag] {
		if a.filterTag == tag && a.page == pageNotes {
			a.filterTag = ""
		} else {
			a.showTag(tag)
		}
	}
}

// tagDialogs 是重命名标签和设置图标的对话框。
func (a *App) tagDialogs(c *ui.Context) {
	a.modal(c, &a.renameOpen, func() {
		ui.Column(c).Width(340).Padding(20).Gap(14).Children(func() {
			ui.Text(c, "重命名标签").FontSize(16).Bold()
			a.muted(c, "所有笔记中的 "+a.renaming+" 都会改为新的名字。")
			in := ui.TextInput(c, &a.renameText).Placeholder("新的标签名").AutoFocus().Label("新的标签名")
			ok := func() {
				name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(a.renameText), "#"))
				if name != "" && !strings.ContainsAny(name, " \t\n") {
					newTag := "#" + name
					old := a.renaming
					go func() {
						if err := a.store.RenameTag(old, newTag); err != nil {
							a.post(func() { a.toast("重命名失败: " + err.Error()) })
						}
					}()
					if a.filterTag == old {
						a.filterTag = newTag
					}
				}
				a.renameOpen = false
			}
			if in.Submitted() {
				ok()
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.renameOpen = false
				}
				if ui.PrimaryButton(c, "确定").Clicked() {
					ok()
				}
			})
		})
	})
	a.modal(c, &a.iconOpen, func() {
		ui.Column(c).Width(360).Padding(20).Gap(14).Children(func() {
			ui.Text(c, "设置图标").FontSize(16).Bold()
			a.muted(c, "为 "+a.iconTag+" 选择一个 emoji, 显示在侧边栏中。")
			ui.Grid(c).Columns(8).Gap(6).Children(func() {
				for _, e := range tagEmojis {
					b := ui.Box(c.Key(e)).Size(34, 34).Center().Radius(8).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(e).Transition(hoverFade)
					pressScale(b)
					if a.iconText == e {
						b.Background(a.pal.primarySoft)
					} else if b.Hovered() {
						b.Background(a.pal.surface3)
					}
					b.Children(func() { ui.Text(c, e).FontSize(18) })
					if b.Clicked() {
						a.iconText = e
					}
				}
			})
			ui.TextInput(c, &a.iconText).Placeholder("或输入任意 emoji").Label("图标")
			ui.Row(c).Gap(8).Children(func() {
				if a.tagSettings.Icons[a.iconTag] != "" && ui.Button(c, "移除图标").Clicked() {
					a.store.SetTagIcon(a.iconTag, "")
					a.iconOpen = false
				}
				ui.Spacer(c)
				if ui.Button(c, "取消").Clicked() {
					a.iconOpen = false
				}
				if ui.PrimaryButton(c, "确定").Clicked() {
					a.store.SetTagIcon(a.iconTag, a.iconText)
					a.iconOpen = false
				}
			})
		})
	})
}

var tagEmojis = []string{
	"📚", "📖", "✍️", "💡", "🎯", "✅", "📌", "⭐",
	"❤️", "🔥", "🌱", "🌙", "☀️", "🎵", "🎬", "📷",
	"🍜", "☕", "🏃", "✈️", "💼", "💰", "🧠", "💬",
	"🛠️", "💻", "🐱", "🐶", "🎮", "🏠", "🎁", "🗂️",
}

// ---------- 热力图 ----------

// heatmap 与网页版 GreenMap 一致: 最近 12 周, 每列一周, 点击某天筛选当天的笔记。
func (a *App) heatmap(c *ui.Context) {
	const weeks, days = 12, 7
	p := a.pal
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	todayText := today.Format("2006-01-02")
	start := weeks*days - (days - int(today.Weekday()) + 1)
	ui.Grid(c).Columns(weeks).Gap(3).Children(func() {
		for w := 0; w < weeks; w++ {
			for d := 0; d < days; d++ {
				offset := start - (w*days + d)
				date := today.AddDate(0, 0, -offset)
				ds := date.Format("2006-01-02")
				n := a.counts[ds]
				level := 0
				switch {
				case n > 5:
					level = 3
				case n > 2:
					level = 2
				case n > 0:
					level = 1
				}
				cell := ui.Box(c.Key(ds)).AspectRatio(1).Radius(3).Background(p.heat[level]).
					ColumnStart(w + 1).RowStart(d + 1).Cursor(ui.CursorPointer).
					Tooltip(fmt.Sprintf("%s · %d 条笔记", ds, n)).Label(fmt.Sprintf("%s %d 条笔记", ds, n))
				if ds == todayText {
					cell.Border(1.5, p.primary)
				}
				if a.page == pageNotes && a.filterDate == ds {
					cell.Border(1.5, p.ink)
				}
				if offset < 0 {
					cell.Opacity(0.35)
				}
				// 指针移上的格子轻轻放大
				scale := float32(1)
				if cell.Hovered() {
					scale = 1.2
					cell.ZIndex(1)
				}
				cell.AnimatePose(ui.Pose{Scale: scale}, ui.Snappy)
				if cell.Clicked() {
					if ds == todayText || a.filterDate == ds {
						a.page = pageNotes
						a.clearFilter()
					} else {
						a.showDate(ds)
					}
				}
			}
		}
	})
}
