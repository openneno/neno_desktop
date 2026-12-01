package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/openneno/neno_desktop/internal/neno"
)

// 命令面板(Ctrl+K): 输入几个字, 执行操作、跳到标签或找到一条笔记, 不用离开键盘。

type paletteItem struct {
	kind  string // 操作 / 标签 / 笔记
	icon  *ui.SVG
	label string
	hint  string // 右侧的快捷键或补充说明
	run   func()
}

type paletteState struct {
	open  bool
	query string
	index int
}

func (a *App) openPalette() {
	a.palette = paletteState{open: true}
}

// paletteActions 是面板中的操作。
func (a *App) paletteActions() []paletteItem {
	dark := "切换到深色"
	if a.pal.dark {
		dark = "切换到浅色"
	}
	sidebar := "隐藏侧栏"
	if !a.sidebarInline() {
		sidebar = "显示侧栏"
	}
	return []paletteItem{
		{kind: "操作", icon: icQuill, label: "新建笔记", hint: "N", run: a.openComposer},
		{kind: "操作", icon: icQuill, label: "快速记录小窗", hint: "Ctrl+Shift+N", run: a.showCapture},
		{kind: "操作", icon: icCopy, label: "用剪贴板内容新建笔记", run: a.newFromClipboard},
		{kind: "操作", icon: icQuill, label: "全部笔记", run: func() { a.page = pageNotes; a.clearFilter() }},
		{kind: "操作", icon: icCalendar, label: "每日回顾", run: func() { a.page = pageDaily; a.daily.loaded = false }},
		{kind: "操作", icon: icFootprint, label: "随机漫步", run: func() { a.page = pageLuck; a.luck.loaded = false }},
		{kind: "操作", icon: icSearch, label: "搜索笔记", hint: "/", run: func() { a.page = pageNotes; a.focusSearch = true }},
		{kind: "操作", icon: icSettings, label: "设置", hint: "Ctrl+,", run: func() { a.page = pageSettings }},
		{kind: "操作", icon: icMoon, label: dark, run: func() {
			mode := "dark"
			if a.pal.dark {
				mode = "light"
			}
			a.setThemeMode(mode)
		}},
		{kind: "操作", icon: icSidebar, label: sidebar, hint: `Ctrl+\`, run: a.toggleSidebar},
		{kind: "操作", icon: icRefresh, label: "立即同步", run: a.engine.SyncNow},
		{kind: "操作", icon: icDownload, label: "导出备份", run: a.exportBackup},
		{kind: "操作", icon: icRefresh, label: "检查更新", run: func() { a.page = pageSettings; a.checkForUpdates(true) }},
	}
}

// paletteItems 返回与输入匹配的项目: 操作、标签、笔记。
func (a *App) paletteItems() []paletteItem {
	q := strings.ToLower(strings.TrimSpace(a.palette.query))
	var items []paletteItem
	for _, it := range a.paletteActions() {
		if q == "" || strings.Contains(strings.ToLower(it.label), q) {
			items = append(items, it)
		}
	}
	if q == "" {
		return items
	}
	tq := strings.TrimPrefix(q, "#")
	tags := 0
	for _, tag := range a.allTags {
		if tags < 6 && strings.Contains(strings.ToLower(tag), tq) {
			tag := tag
			items = append(items, paletteItem{kind: "标签", icon: icHashtag, label: tag, run: func() { a.showTag(tag) }})
			tags++
		}
	}
	notes := 0
	for _, n := range a.notes {
		if notes >= 8 {
			break
		}
		if strings.Contains(strings.ToLower(n.PlainText()), q) {
			n := n
			items = append(items, paletteItem{kind: "笔记", icon: icQuill, label: plainPreview(n, 50),
				hint: n.Created().Format("2006-01-02"), run: func() { a.revealNote(n) }})
			notes++
		}
	}
	return items
}

// revealNote 回到全部笔记, 选中并滚动到这条笔记。
func (a *App) revealNote(n *neno.Note) {
	a.page = pageNotes
	a.clearFilter()
	a.refresh()
	a.timelineRows()
	a.selectNote(n.ID)
}

func (a *App) paletteDialog(c *ui.Context) {
	ps := &a.palette
	if !ps.open {
		return
	}
	p := a.pal
	items := a.paletteItems()
	if ps.index >= len(items) {
		ps.index = max(0, len(items)-1)
	}
	run := func(it paletteItem) {
		ps.open = false
		it.run()
	}
	ui.DialogBase(c, &ps.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.25)).AlignItems(ui.Center).Justify(ui.Start).Padding(80, 16, 16, 16).Transition(backdropFade)
		panel.Width(560).MaxWidthPercent(100).Background(p.surface).Radius(14).Border(1, p.lineStrong).
			Shadow(0, 24, 48, -12, ui.RGBA(0, 0, 0, 0.35)).Clip().Label("命令面板").Transition(dialogPop)
		ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(12, 16).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
			ui.Icon(c, icSearch).FontSize(17).TextColor(p.ink3)
			in := ui.TextInput(c, &ps.query).Placeholder("输入命令、标签或笔记内容…").AutoFocus().Grow(1).
				Background(ui.Transparent).Border(0, ui.Transparent).Padding(0).FontSize(15).Label("搜索命令")
			if in.Changed() {
				ps.index = 0
			}
			if in.Shortcut(0, ui.KeyDown) && len(items) > 0 {
				ps.index = (ps.index + 1) % len(items)
			}
			if in.Shortcut(0, ui.KeyUp) && len(items) > 0 {
				ps.index = (ps.index + len(items) - 1) % len(items)
			}
			if in.Submitted() && len(items) > 0 {
				run(items[ps.index])
			}
		})
		ui.Scroll(c).MaxHeight(380).Children(func() {
			ui.Column(c).Padding(6).Children(func() {
				if len(items) == 0 {
					ui.Text(c, "没有找到").FontSize(13).TextColor(p.ink3).Padding(12)
					return
				}
				lastKind := ""
				for i, it := range items {
					if it.kind != lastKind {
						lastKind = it.kind
						ui.Text(c.Key("k:"+it.kind), it.kind).FontSize(11).TextColor(p.ink3).Padding(8, 10, 4, 10)
					}
					row := ui.Row(c.Key(it.kind+":"+it.label+it.hint)).Gap(10).AlignItems(ui.Center).Padding(8, 10).Radius(8).
						Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(it.label).Transition(hoverFade)
					if i == ps.index {
						row.Background(p.primarySoft)
						row.ScrollIntoView()
					} else if row.Hovered() {
						row.Background(p.surface2)
					}
					row.Children(func() {
						ui.Icon(c, it.icon).FontSize(15).TextColor(p.ink3)
						ui.Text(c, it.label).FontSize(14).MaxLines(1).Ellipsis("…").Grow(1)
						if it.hint != "" {
							ui.Text(c, it.hint).FontSize(11).TextColor(p.ink3)
						}
					})
					if row.Clicked() {
						run(it)
					}
				}
			})
		})
	})
}
