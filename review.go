package main

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"

	"github.com/openneno/neno_desktop/internal/neno"
)

// ---------- 可复现的随机数(与网页版 lib/random.js 一致) ----------

// seededRandom 与网页版相同, 同一天在网页版和桌面端看到的是同一批笔记。
func seededRandom(seed string) func() float64 {
	units := utf16.Encode([]rune(seed))
	h := uint32(1779033703) ^ uint32(len(units))
	for _, u := range units {
		h = (h ^ uint32(u)) * 3432918353
		h = h<<13 | h>>19
	}
	a := h
	return func() float64 {
		a += 0x6d2b79f5
		t := (a ^ a>>15) * (1 | a)
		t = (t + (t^t>>7)*(61|t)) ^ t
		return float64(t^t>>14) / 4294967296
	}
}

func shuffle(list []*neno.Note, random func() float64) []*neno.Note {
	out := append([]*neno.Note{}, list...)
	for i := len(out) - 1; i > 0; i-- {
		j := int(random() * float64(i+1))
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// byCreated 返回按创建时间倒序的笔记(网页版 getAllNenoList 的顺序)。
func byCreated(notes []*neno.Note) []*neno.Note {
	out := append([]*neno.Note{}, notes...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

// ---------- 每日回顾 ----------

const reviewCount = 5

type onThisDayGroup struct {
	yearsAgo int
	ids      []string
}

type dailyState struct {
	loaded    bool
	version   uint64
	batch     int
	onThisDay []onThisDayGroup
	review    []string
}

var weekDays = []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

func (a *App) loadDaily() {
	d := &a.daily
	notes := byCreated(a.notes)
	today := time.Now()
	monthDay := today.Format("01-02")
	groups := map[int][]string{}
	shown := map[string]bool{}
	for _, n := range notes {
		created := n.Created()
		years := today.Year() - created.Year()
		if years > 0 && created.Format("01-02") == monthDay {
			groups[years] = append(groups[years], n.ID)
			shown[n.ID] = true
		}
	}
	d.onThisDay = d.onThisDay[:0]
	for y, ids := range groups {
		d.onThisDay = append(d.onThisDay, onThisDayGroup{y, ids})
	}
	sort.Slice(d.onThisDay, func(i, j int) bool { return d.onThisDay[i].yearsAgo < d.onThisDay[j].yearsAgo })

	todayText := today.Format("2006-01-02")
	var older, fresh []*neno.Note
	for _, n := range notes {
		if n.Date() != todayText {
			older = append(older, n)
			if !shown[n.ID] {
				fresh = append(fresh, n)
			}
		}
	}
	pool := fresh
	if len(pool) == 0 {
		pool = older
	}
	if len(pool) == 0 {
		pool = notes
	}
	picked := shuffle(pool, seededRandom(fmt.Sprintf("%s#%d", todayText, d.batch)))
	d.review = d.review[:0]
	for i := 0; i < len(picked) && i < reviewCount; i++ {
		d.review = append(d.review, picked[i].ID)
	}
	d.loaded = true
	d.version = a.version
}

func (a *App) dailyPage(c *ui.Context) {
	p := a.pal
	d := &a.daily
	if !d.loaded {
		a.loadDaily()
	}
	today := time.Now()
	a.pageHeader(c, "每日回顾", fmt.Sprintf("%d月%d日 %s", today.Month(), today.Day(), weekDays[today.Weekday()]), func() {
		if len(a.notes) > reviewCount {
			b := ui.Button(c, "").Children(func() {
				ui.Icon(c, icRefresh)
				ui.Text(c, "换一批").SingleLine()
			})
			if b.Clicked() {
				d.batch++
				a.loadDaily()
			}
		}
	})
	a.pageBody(c, func() {
		if len(a.notes) == 0 {
			a.emptyState(c, "还没有笔记, 先去记录一些想法吧")
			return
		}
		if len(d.onThisDay) > 0 {
			ui.Column(c).Gap(12).Margin(0, 0, 24, 0).Children(func() {
				a.sectionHeading(c, icLoop, "那年今日", "")
				for _, g := range d.onThisDay {
					ui.Text(c, fmt.Sprintf("%d 年前的今天", g.yearsAgo)).FontSize(12).TextColor(p.ink2).
						Padding(2, 8).Radius(6).Background(p.surface2).AlignSelf(ui.Start)
					for _, id := range g.ids {
						if n := a.store.Note(id); n != nil {
							a.noteCard(c, n, cardOptions{collapsible: true})
						}
					}
				}
			})
		}
		ui.Column(c).Gap(12).Children(func() {
			a.sectionHeading(c, icCalendar, "今日回顾", fmt.Sprintf("从 %d 条笔记中为你挑选", len(a.notes)))
			for _, id := range d.review {
				if n := a.store.Note(id); n != nil {
					a.noteCard(c, n, cardOptions{collapsible: true})
				}
			}
		})
	})
}

// ---------- 随机漫步 ----------

type luckState struct {
	loaded    bool
	filterTag string
	deck      []string
	history   []string
	index     int
}

func (a *App) luckCandidates() []*neno.Note {
	l := &a.luck
	var list []*neno.Note
	for _, n := range byCreated(a.notes) {
		if l.filterTag == "" {
			list = append(list, n)
			continue
		}
		for _, t := range n.Tags {
			if t == l.filterTag {
				list = append(list, n)
				break
			}
		}
	}
	return list
}

func (a *App) luckReset() {
	l := &a.luck
	l.deck, l.history, l.index = nil, nil, -1
	l.loaded = true
	a.luckNext()
}

func (a *App) luckCurrent() *neno.Note {
	l := &a.luck
	if l.index < 0 || l.index >= len(l.history) {
		return nil
	}
	return a.store.Note(l.history[l.index])
}

func (a *App) luckNext() {
	l := &a.luck
	if l.index < len(l.history)-1 {
		l.index++
		return
	}
	cands := a.luckCandidates()
	if len(cands) == 0 {
		return
	}
	for len(l.deck) == 0 {
		for _, n := range shuffle(cands, rand.Float64) {
			l.deck = append(l.deck, n.ID)
		}
		if cur := a.luckCurrent(); len(l.deck) > 1 && cur != nil && l.deck[0] == cur.ID {
			l.deck = append(l.deck[1:], l.deck[0])
		}
	}
	id := l.deck[0]
	l.deck = l.deck[1:]
	if a.store.Note(id) == nil {
		a.luckNext()
		return
	}
	l.history = append(l.history, id)
	l.index = len(l.history) - 1
}

func (a *App) luckPrev() {
	if a.luck.index > 0 {
		a.luck.index--
	}
}

func (a *App) luckPage(c *ui.Context) {
	p := a.pal
	l := &a.luck
	if !l.loaded {
		a.luckReset()
	}
	cands := a.luckCandidates()
	sub := ""
	if len(cands) > 0 {
		sub = fmt.Sprintf("共 %d 条 · 使用 ← → 键切换", len(cands))
	}
	a.pageHeader(c, "随机漫步", sub, func() {
		options := append([]string{"全部笔记"}, a.allTags...)
		sel := l.filterTag
		if sel == "" {
			sel = "全部笔记"
		}
		if ui.Select(c, &sel, options).Width(180).Label("按标签漫步").Changed() {
			if sel == "全部笔记" {
				sel = ""
			}
			l.filterTag = sel
			a.luckReset()
		}
	})
	if !c.FocusTakesText() {
		if c.Shortcut(0, ui.KeyRight) {
			a.luckNext()
		}
		if c.Shortcut(0, ui.KeyLeft) {
			a.luckPrev()
		}
	}
	a.pageBody(c, func() {
		cur := a.luckCurrent()
		if cur == nil {
			a.emptyState(c, "这里还没有可以漫步的笔记")
			return
		}
		ui.Column(c.Key(cur.ID)).Gap(12).Children(func() {
			a.noteCard(c, cur, cardOptions{})
			children := a.store.Children(cur.ID)
			for _, child := range children {
				a.noteCard(c, child, cardOptions{})
			}
		})
		ui.Row(c).Gap(10).Justify(ui.Center).Margin(16, 0, 0, 0).Children(func() {
			prev := ui.Button(c, "").Disabled(l.index <= 0).Tooltip("上一条 (←)").Children(func() {
				ui.Icon(c, icArrowLeft)
				ui.Text(c, "上一条").SingleLine()
			})
			if prev.Clicked() {
				a.luckPrev()
			}
			next := ui.PrimaryButton(c, "").Tooltip("再走一步 (→)").Children(func() {
				ui.Text(c, "再走一步").SingleLine()
				ui.Icon(c, icArrowRight)
			})
			if next.Clicked() {
				a.luckNext()
			}
		})
		ui.Text(c, fmt.Sprintf("已漫步 %d 条", len(l.history))).FontSize(12).TextColor(p.ink3).AlignSelf(ui.Center).Margin(8, 0, 0, 0)
	})
}

// ---------- 页面的公共部分 ----------

func (a *App) pageHeader(c *ui.Context, title, subtitle string, actions func()) {
	p := a.pal
	ui.Row(c).Padding(0, a.padX, 10, a.padX).Children(func() {
		ui.Row(c).Grow(1).MaxWidth(contentWidth).Margin(0, ui.Auto).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(20).Bold()
				if subtitle != "" {
					ui.Text(c, subtitle).FontSize(12).TextColor(p.ink3)
				}
			})
			if actions != nil {
				actions()
			}
		})
	})
}

func (a *App) pageBody(c *ui.Context, fn func()) {
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Row(c).Padding(4, a.padX, 40, a.padX).Children(func() {
			ui.Column(c).Grow(1).MaxWidth(contentWidth).Margin(0, ui.Auto).Gap(12).Children(fn)
		})
	})
}

func (a *App) sectionHeading(c *ui.Context, ic *ui.SVG, title, note string) {
	p := a.pal
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, ic).FontSize(15).TextColor(p.primaryText)
		ui.Text(c, title).FontSize(13).Bold().TextColor(p.ink2)
		if note != "" {
			ui.Text(c, note).FontSize(12).TextColor(p.ink3)
		}
	})
}

func (a *App) emptyState(c *ui.Context, msg string) {
	p := a.pal
	ui.Column(c).AlignItems(ui.Center).Gap(12).Padding(48, 0).Children(func() {
		if a.catBitmap != nil {
			ui.Image(c, a.catBitmap).Width(112).Opacity(0.9)
		}
		ui.Text(c, msg).FontSize(14).TextColor(p.ink2)
		if ui.PrimaryButton(c, "去记录").Clicked() {
			a.page = pageNotes
			a.clearFilter()
		}
	})
}

var _ = strings.TrimSpace
