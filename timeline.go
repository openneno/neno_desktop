package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openneno/neno_desktop/internal/neno"
)

// 笔记页: 按天分组的时间线。
//
//   - 第一行是编辑器, 平时收起成一行, 点击或按 N 展开;
//   - 每天一个分组标题(今天、昨天、11月28日 周五), 滚动时固定在顶部, 卡片里只显示几点几分;
//   - 可以用键盘选择笔记: ↑↓ 或 J K 移动, Enter 编辑, R 批注, Delete 删除, / 搜索, Esc 取消;
//   - 窗口够宽时, 批注和详情显示在右侧的面板中, 不遮住列表。

const (
	contentWidth = 720
	detailWidth  = 400
	// 内容区至少这么宽时, 详情显示在右侧面板, 否则用对话框
	detailInlineWidth = contentWidth + detailWidth + 80
)

type rowKind int

const (
	rowComposer rowKind = iota
	rowDay
	rowNote
	rowFooter
)

type listRow struct {
	kind  rowKind
	date  string // rowDay: YYYY-MM-DD
	count int    // rowDay: 当天的笔记数
	note  *neno.Note
}

func (r listRow) key() any {
	switch r.kind {
	case rowComposer:
		return "composer"
	case rowDay:
		return "day:" + r.date
	case rowNote:
		return r.note.ID
	}
	return "footer"
}

// timelineRows 返回列表的行: 编辑器、按天分组的笔记、底部提示。
func (a *App) timelineRows() []listRow {
	notes := a.visibleNotes()
	key := a.resultsKey
	if a.rowsKey == key && a.rows != nil {
		return a.rows
	}
	a.rowsKey = key
	rows := []listRow{{kind: rowComposer}}
	for i := 0; i < len(notes); {
		date := notes[i].Date()
		j := i
		for j < len(notes) && notes[j].Date() == date {
			j++
		}
		rows = append(rows, listRow{kind: rowDay, date: date, count: j - i})
		for _, n := range notes[i:j] {
			rows = append(rows, listRow{kind: rowNote, note: n})
		}
		i = j
	}
	a.rows = append(rows, listRow{kind: rowFooter})
	return a.rows
}

// dayTitle 返回分组标题: 今天、昨天、11月28日 周五(不是今年时带上年份)。
func dayTitle(date string) (title, sub string) {
	d, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return date, ""
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	md := fmt.Sprintf("%d月%d日", d.Month(), d.Day())
	if d.Year() != now.Year() {
		md = fmt.Sprintf("%d年%d月%d日", d.Year(), d.Month(), d.Day())
	}
	week := weekDays[d.Weekday()]
	switch int(today.Sub(d).Hours() / 24) {
	case 0:
		return "今天", md + " " + week
	case 1:
		return "昨天", md + " " + week
	}
	return md, week
}

// detailInline 返回详情是否显示在右侧面板。
func (a *App) detailInline() bool {
	return a.page == pageNotes && a.contentW >= detailInlineWidth
}

func (a *App) notesPage(c *ui.Context) {
	rows := a.timelineRows()
	filtered := !a.query().Empty()
	count := len(a.visibleNotes())
	a.timelineKeys(c, rows)

	ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Transition(widthGlide).Children(func() {
			a.notesHeader(c)
			if a.status.Pulling && a.status.Total > 0 {
				ui.Progress(c, float64(a.status.Done)/float64(max(a.status.Total, 1))).Height(2).Label("正在同步")
			}
			a.list.Header = func(i int) bool { return i < len(a.rows) && a.rows[i].kind == rowDay }
			// 笔记增减、筛选结果变化时, 其他卡片滑到新位置
			a.list.MoveAnimation = &glide
			ui.List(c, &a.list, len(rows), func(i int) {
				r := rows[i]
				row := ui.Row(c).Padding(0, a.padX)
				if r.kind == rowNote && isFresh(r.note.Created()) {
					// 新笔记撑开位置并淡入
					row.Transition(noteEnter)
				}
				row.Children(func() {
					ui.Column(c).Grow(1).MaxWidth(contentWidth).Margin(0, ui.Auto).Children(func() {
						switch r.kind {
						case rowComposer:
							// 展开、收起编辑器时高度平滑变化
							smoothHeight(c, func() { a.listHeader(c, filtered, count) })
						case rowDay:
							a.dayHeader(c, r)
						case rowNote:
							// 高度变化(编辑、展开)平滑过渡, 删除时淡出并收起
							a.noteBox(c, r.note.ID, func() {
								a.noteCard(c, r.note, cardOptions{collapsible: true, keyword: a.search, selected: a.selected == r.note.ID})
							})
						default:
							a.listFooter(c, filtered, count)
						}
					})
				})
			}).Grow(1).Gap(8).Padding(0, 0, 24, 0)
		})
		if a.detailOpen && a.detailInline() {
			a.detailPanel(c)
		}
	})
}

func (a *App) notesHeader(c *ui.Context) {
	ui.Row(c).Padding(0, a.padX, 8, a.padX).Children(func() {
		ui.Row(c).Grow(1).MaxWidth(contentWidth).Margin(0, ui.Auto).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.notesTitle()).FontSize(20).Bold().MaxLines(1).Ellipsis("…").Shrink(1)
			a.syncBadge(c)
			ui.Spacer(c)
			sf := ui.SearchField(c.Key("search"), &a.search).Placeholder("搜索笔记 (/)").Width(240).Label("搜索笔记")
			if a.focusSearch {
				sf.Focus()
				a.focusSearch = false
			}
			if sf.Changed() {
				a.list.ScrollTo(0, ui.Start)
			}
			// 搜索框中按 Esc: 先清空, 再离开
			if sf.Shortcut(0, ui.KeyEscape) && a.search == "" {
				a.blurAll = true
			}
		})
	})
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

// dayHeader 是一天的分组标题, 滚动时固定在列表顶部。
func (a *App) dayHeader(c *ui.Context, r listRow) {
	p := a.pal
	title, sub := dayTitle(r.date)
	ui.Row(c).Gap(8).AlignItems(ui.Baseline).Padding(10, 4, 4, 4).Background(p.canvas).Children(func() {
		ui.Text(c, title).FontSize(14).Bold().TextColor(p.ink)
		if sub != "" {
			ui.Text(c, sub).FontSize(12).TextColor(p.ink3)
		}
		ui.Spacer(c)
		ui.Text(c, fmt.Sprintf("%d 条", r.count)).FontSize(12).TextColor(p.ink3)
	})
}

// listHeader 是列表的第一行: 编辑器(平时收起)和筛选提示。
func (a *App) listHeader(c *ui.Context, filtered bool, count int) {
	p := a.pal
	ui.Column(c.Key("header")).Gap(10).Padding(0, 0, 4, 0).Children(func() {
		if !filtered || a.filterTag != "" {
			if a.composerOpen || !a.composer.empty() {
				focus := a.focusComposer
				a.focusComposer = false
				// 展开的编辑器淡入(这一行的高度同时平滑撑开)
				ui.Column(c.Key("composer-open")).Transition(popIn).Children(func() {
					a.composerView(c, a.composer, composerOptions{minHeight: 64, maxHeight: 360, autoFocus: focus,
						onBlurEmpty: func() { a.composerOpen = false },
						onEscape:    func() { a.composerOpen = false; a.blurAll = true },
					})
				})
			} else {
				a.collapsedComposer(c)
			}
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

// collapsedComposer 是收起的编辑器: 一行提示, 点击或按 N 展开。
func (a *App) collapsedComposer(c *ui.Context) {
	p := a.pal
	row := ui.Row(c.Key("compose")).Height(48).Gap(10).AlignItems(ui.Center).Padding(0, 16).Radius(12).
		Background(p.surface).Border(1, p.line).Cursor(ui.CursorText).Role(ui.RoleButton).Label("写点什么")
	row.Transition(ui.ElementTransition{Duration: motionBase, Colors: true, Enter: popIn.Enter})
	if row.Hovered() {
		row.Border(1, p.lineStrong)
	}
	row.Children(func() {
		ui.Icon(c, icQuill).FontSize(16).TextColor(p.ink3)
		ui.Text(c, "写点什么…").FontSize(15).TextColor(p.ink3).Grow(1)
		ui.Text(c, "N").FontSize(11).TextColor(p.ink3).Padding(1, 6).Radius(4).Border(1, p.lineStrong)
	})
	if row.Clicked() {
		a.openComposer()
	}
}

func (a *App) openComposer() {
	a.page = pageNotes
	a.composerOpen = true
	a.focusComposer = true
	a.list.ScrollTo(0, ui.Start)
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
			ui.Text(c, "还没有笔记, 按 N 写下第一条想法吧").TextColor(p.ink3)
		default:
			ui.Text(c, fmt.Sprintf("已经到底了 · 共 %d 条", count)).FontSize(12).TextColor(p.ink3)
		}
	})
}

// ---------- 键盘 ----------

// selectNote 选中一条笔记, 滚动到它; 右侧面板打开时跟着显示这条笔记。
func (a *App) selectNote(id string) {
	a.selected = id
	for i, r := range a.rows {
		if r.kind == rowNote && r.note.ID == id {
			a.list.ScrollIntoView(i)
			break
		}
	}
	if a.detailOpen && a.detailInline() && a.detailID != id {
		// 面板跟着选择显示这条笔记, 但不抢走焦点, 方向键可以继续移动
		a.openDetail(id)
		a.detailFocus = false
	}
}

func (a *App) moveSelection(delta int) {
	var ids []string
	cur := -1
	for _, r := range a.rows {
		if r.kind == rowNote {
			if r.note.ID == a.selected {
				cur = len(ids)
			}
			ids = append(ids, r.note.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	next := cur + delta
	if cur < 0 {
		next = 0
		if delta < 0 {
			next = len(ids) - 1
		}
	}
	a.selectNote(ids[min(max(next, 0), len(ids)-1)])
}

// timelineKeys 是笔记页的键盘操作, 焦点在输入框中时不处理。
func (a *App) timelineKeys(c *ui.Context, rows []listRow) {
	if c.FocusTakesText() {
		return
	}
	sel := a.store.Note(a.selected)
	switch {
	case c.Shortcut(0, ui.KeyDown) || c.Shortcut(0, ui.KeyJ):
		a.moveSelection(1)
	case c.Shortcut(0, ui.KeyUp) || c.Shortcut(0, ui.KeyK):
		a.moveSelection(-1)
	case c.Shortcut(0, ui.KeyHome):
		a.selected = ""
		a.moveSelection(1)
	case c.Shortcut(0, ui.KeyEnd):
		a.selected = ""
		a.moveSelection(-1)
	case c.Shortcut(0, ui.KeyN) || c.Shortcut(ui.Cmd, ui.KeyN):
		a.openComposer()
	case c.Shortcut(0, ui.KeySlash):
		a.focusSearch = true
	case sel != nil && (c.Shortcut(0, ui.KeyEnter) || c.Shortcut(0, ui.KeyE)):
		a.startEdit(sel)
	case sel != nil && c.Shortcut(0, ui.KeyR):
		a.openDetail(sel.ID)
	case sel != nil && (c.Shortcut(0, ui.KeyDelete) || c.Shortcut(0, ui.KeyBackspace)):
		a.askDelete(sel.ID)
	case c.Shortcut(0, ui.KeyEscape):
		switch {
		case a.detailOpen && a.detailInline():
			a.detailOpen = false
		case a.selected != "":
			a.selected = ""
		case !a.query().Empty():
			a.clearFilter()
		}
	}
}
