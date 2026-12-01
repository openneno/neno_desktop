package main

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/openneno/neno_desktop/internal/neno"
)

// 分享: 把笔记生成图片卡片, 与网页版相同的三种模板(纸笺、极光、夜空)。
// 卡片在对话框中预览, 导出时用 ui.Render 在窗口外按 3 倍分辨率重新绘制一次。

const shareWidth = 400

var shareTemplates = []struct{ key, name string }{
	{"paper", "纸笺"},
	{"aurora", "极光"},
	{"night", "夜空"},
}

type shareState struct {
	open    bool
	noteID  string
	cardH   float32
	busy    string
	message string
	mdOpts  map[string]*markdown.Options
}

func (a *App) openShare(id string) {
	a.share.open, a.share.noteID, a.share.message = true, id, ""
}

func (a *App) shareTemplate() string {
	for _, t := range shareTemplates {
		if t.key == a.cfg.s.ShareTemplate {
			return t.key
		}
	}
	return "paper"
}

// cardColors 是一套模板的配色。
type cardColors struct {
	ink, ink2, line, accent, tagBg, tagInk ui.Color
}

func (a *App) cardColors(tpl string) cardColors {
	tc := findThemeColor(a.cfg.s.ThemeColor)
	s := func(n int) ui.Color { return ui.Hex(tc.shades[n]) }
	switch tpl {
	case "aurora":
		return cardColors{ui.Hex("#1f2328"), ui.Hex("#5d636c"), ui.RGBA(31, 35, 40, 0.1), s(600), s(100), s(700)}
	case "night":
		return cardColors{ui.Hex("#eceef1"), ui.Hex("#9aa1aa"), ui.RGBA(255, 255, 255, 0.1), s(300), ui.RGBA(255, 255, 255, 0.08), s(300)}
	}
	return cardColors{ui.Hex("#2a2723"), ui.Hex("#6f685e"), ui.RGBA(42, 39, 35, 0.12), s(600), s(100), s(700)}
}

var cardWeekDays = []string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}

// ageText 让旧笔记更有故事感。
func ageText(created time.Time) string {
	now := time.Now()
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local) }
	days := int(day(now).Sub(day(created)).Hours() / 24)
	years := now.Year() - created.Year()
	switch {
	case days <= 0:
		return "今天的想法"
	case days == 1:
		return "昨天的想法"
	case years > 0 && created.Format("01-02") == now.Format("01-02"):
		return fmt.Sprintf("%d 年前的今天", years)
	}
	return fmt.Sprintf("%d 天前的想法", days)
}

func (a *App) cardMarkdown(tpl string) *markdown.Options {
	if a.share.mdOpts == nil {
		a.share.mdOpts = map[string]*markdown.Options{}
	}
	key := tpl + "|" + a.cfg.s.ThemeColor
	if o := a.share.mdOpts[key]; o != nil {
		return o
	}
	cc := a.cardColors(tpl)
	th := &markdown.Theme{FontSize: 16, LineHeight: 1.9, Text: cc.ink, Muted: cc.ink2, Link: cc.accent, Strong: cc.ink, QuoteBar: cc.line, QuoteText: cc.ink2}
	if tpl == "paper" {
		th.Font = "Songti SC, Noto Serif SC, Source Han Serif SC, STSong, SimSun, serif"
	}
	o := &markdown.Options{Theme: th, OnLink: func(string) {}}
	a.share.mdOpts[key] = o
	return o
}

// shareCard 画出分享卡片, 宽 400。
func (a *App) shareCard(c *ui.Context, n *neno.Note, tpl string) ui.Element {
	tc := findThemeColor(a.cfg.s.ThemeColor)
	s := func(k int) ui.Color { return ui.Hex(tc.shades[k]) }
	cc := a.cardColors(tpl)
	created := n.Created()
	card := ui.Column(c).Width(shareWidth).Radius(20).Clip()
	switch tpl {
	case "aurora":
		card.Padding(14).LinearGradient(ui.LinearGradient{Angle: 145, Stops: []ui.GradientStop{
			{Color: s(300), At: 0}, {Color: s(100), At: 0.38}, {Color: ui.RGB(255, 255, 255), At: 0.62}, {Color: s(200), At: 1}}})
	case "night":
		card.Background(ui.Hex("#121418"))
	default:
		card.Gradient(ui.Hex("#fdfaf3"), ui.Hex("#f5eee1"), 170)
	}
	card.Children(func() {
		if tpl == "night" {
			ui.Box(c).Absolute().Top(-140).Left(-120).Size(420, 420).Opacity(0.38).PassThrough().
				RadialGradient(ui.RadialGradient{Stops: []ui.GradientStop{{Color: s(500), At: 0}, {Color: ui.Transparent, At: 0.68}}})
		}
		inner := ui.Column(c).Padding(30, 30, 22, 30)
		if tpl == "aurora" {
			inner.Background(ui.RGBA(255, 255, 255, 0.82)).Radius(14)
		}
		inner.Children(func() {
			ui.Row(c).AlignItems(ui.Start).Gap(12).Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Grow(1).Children(func() {
					ui.Text(c, created.Format("02")).FontSize(44).FontWeight(600).TextColor(cc.accent).LetterSpacing(-0.9).FontFeatures("tnum")
					ui.Column(c).Children(func() {
						ui.Text(c, created.Format("2006.01")).FontSize(12).TextColor(cc.ink2)
						ui.Text(c, cardWeekDays[created.Weekday()]+" · "+created.Format("15:04")).FontSize(12).TextColor(cc.ink2)
					})
				})
				ui.Text(c, ageText(created)).FontSize(12).TextColor(cc.ink2).Padding(3, 10).Radius(99).Border(1, cc.line).Margin(4, 0, 0, 0).NoWrap()
			})
			ui.Box(c).Margin(26, 0, 0, 0).Children(func() {
				ui.Text(c, "“").FontSize(72).Font("Georgia, Times New Roman, serif").TextColor(cc.accent).Opacity(0.22).
					Absolute().Top(-30).Left(-6).PassThrough()
				markdown.View(c, a.markdownOf(n), a.cardMarkdown(tpl))
			})
			if len(n.Images) > 0 {
				imgs := n.Images
				if len(imgs) > 4 {
					imgs = imgs[:4]
				}
				cols := 2
				if len(imgs) == 1 {
					cols = 1
				}
				ui.Grid(c).Columns(cols).Gap(6).Margin(18, 0, 0, 0).Children(func() {
					for _, img := range imgs {
						bmp := a.viewBitmap(img)
						if bmp == nil {
							ui.Box(c.Key(img.Key)).AspectRatio(1).Radius(10).Background(cc.line)
							continue
						}
						im := ui.Image(c.Key(img.Key), bmp).Radius(10)
						if cols == 1 {
							w, h := bmp.Size()
							im.AspectRatio(float32(w) / float32(max(h, 1))).MaxHeight(320).Fit(ui.Cover)
						} else {
							im.AspectRatio(1).Fit(ui.Cover)
						}
					}
				})
			}
			ui.Row(c).AlignItems(ui.Center).Gap(12).Margin(28, 0, 0, 0).Padding(14, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(cc.line).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(1).Children(func() {
					ui.Box(c).Size(18, 18).Radius(5).Background(s(500)).Center().Children(func() {
						ui.Icon(c, icLogo).FontSize(11).TextColor(ui.RGB(255, 255, 255))
					})
					ui.Text(c, "NENO").FontSize(12).FontWeight(600).LetterSpacing(1).TextColor(cc.ink)
				})
				ui.Text(c, fmt.Sprintf("记录的第 %d 天 · 共 %d 条笔记", a.dayCount(), len(a.notes))).FontSize(12).TextColor(cc.ink2).FontFeatures("tnum")
			})
		})
	})
	return card
}

func (a *App) shareDialog(c *ui.Context) {
	n := a.store.Note(a.share.noteID)
	if n == nil {
		a.share.open = false
		return
	}
	a.modal(c, &a.share.open, func() {
		p := a.pal
		w, h := dialogSize(c, 480, 0.9)
		tpl := a.shareTemplate()
		ui.Column(c).Width(w).MaxHeight(h).Children(func() {
			ui.Row(c).Padding(14, 16, 10, 20).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "分享").FontSize(16).Bold().Grow(1)
				if a.iconButton(c, icClose, "关闭").Clicked() {
					a.share.open = false
				}
			})
			ui.Scroll(c).Grow(1).Shrink(1).Children(func() {
				ui.Column(c).AlignItems(ui.Center).Padding(4, 20, 16, 20).Background(p.surface2).Children(func() {
					card := a.shareCard(c, n, tpl).Shadow(0, 12, 32, -8, ui.RGBA(0, 0, 0, 0.18)).Margin(16, 0)
					if b := card.LayoutBounds(); b.H > 0 {
						a.share.cardH = b.H
					}
				})
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(12, 20, 16, 20).Children(func() {
				for _, t := range shareTemplates {
					sw := ui.Row(c.Key(t.key)).Gap(6).AlignItems(ui.Center).Padding(4, 10, 4, 4).Radius(99).
						Border(1, p.line).Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(t.name)
					if t.key == tpl {
						sw.Border(1.5, p.primary).Background(p.primarySoft)
					}
					sw.Children(func() {
						dot := ui.Box(c).Size(20, 20).Radius(10)
						tc := findThemeColor(a.cfg.s.ThemeColor)
						switch t.key {
						case "aurora":
							dot.Gradient(ui.Hex(tc.shades[300]), ui.Hex(tc.shades[200]), 145)
						case "night":
							dot.RadialGradient(ui.RadialGradient{Center: ui.Point{X: 0.25, Y: 0.25}, Stops: []ui.GradientStop{{Color: ui.Hex(tc.shades[500]), At: 0}, {Color: ui.Hex("#121418"), At: 0.7}}})
						default:
							dot.Gradient(ui.Hex("#fdfaf3"), ui.Hex("#f0e7d6"), 170).Border(1, p.line)
						}
						ui.Text(c, t.name).FontSize(13)
					})
					if sw.Clicked() {
						a.cfg.s.ShareTemplate = t.key
						a.cfg.save()
					}
				}
				ui.Spacer(c)
				if a.share.message != "" {
					ui.Text(c, a.share.message).FontSize(12).TextColor(p.ink3)
				}
				busy := a.share.busy != ""
				cp := ui.Button(c, "").Disabled(busy).Children(func() {
					ui.Icon(c, icCopy)
					ui.Text(c, "复制").SingleLine()
				})
				if cp.Clicked() {
					a.exportShare(n, tpl, true)
				}
				save := ui.PrimaryButton(c, "").Disabled(busy).Children(func() {
					ui.Icon(c, icDownload)
					ui.Text(c, "保存图片").SingleLine()
				})
				if save.Clicked() {
					a.exportShare(n, tpl, false)
				}
			})
		})
	})
}

// renderShare 按 3 倍分辨率在窗口外绘制卡片, 圆角之外透明。
func (a *App) renderShare(n *neno.Note, tpl string) ([]byte, error) {
	h := int(a.share.cardH + 0.5)
	if h <= 0 {
		h = 600
	}
	img := ui.Render(func(c *ui.Context) {
		c.SetTheme(ui.LightTheme())
		c.Root().Background(ui.Transparent)
		a.shareCard(c, n, tpl)
	}, shareWidth, h, 3)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (a *App) exportShare(n *neno.Note, tpl string, toClipboard bool) {
	data, err := a.renderShare(n, tpl)
	if err != nil {
		a.share.message = "生成图片失败, 请重试"
		return
	}
	if toClipboard {
		a.svc.WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
		a.share.message = "已复制到剪贴板"
		return
	}
	name := "neno-" + n.Created().Format("20060102-1504") + ".png"
	win := a.win
	a.share.busy = "save"
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, Title: "保存图片", DefaultPath: name,
			Filters: []mygo.FileFilter{{Name: "PNG 图片", Extensions: []string{"png"}}}})
		if err == nil && path != "" {
			err = os.WriteFile(path, data, 0o644)
		}
		a.post(func() {
			a.share.busy = ""
			switch {
			case err != nil:
				a.share.message = "保存失败: " + err.Error()
			case path != "":
				a.share.message = "图片已保存"
			}
		})
	}()
}

// ---------- 搜索高亮 ----------

// highlightMarkdown 用 <mark> 标出 Markdown 中的关键词, 跳过代码和链接地址。
func highlightMarkdown(md, keyword string) string {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return md
	}
	re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(keyword))
	if err != nil {
		return md
	}
	var out strings.Builder
	mark := func(s string) {
		out.WriteString(re.ReplaceAllStringFunc(s, func(m string) string { return "<mark>" + m + "</mark>" }))
	}
	start := 0
	for i := 0; i < len(md); {
		switch {
		case md[i] == '`':
			// 代码: 原样保留到下一个相同长度的反引号
			j := i
			for j < len(md) && md[j] == '`' {
				j++
			}
			fence := md[i:j]
			end := strings.Index(md[j:], fence)
			if end < 0 {
				i = j
				continue
			}
			mark(md[start:i])
			out.WriteString(md[i : j+end+len(fence)])
			i = j + end + len(fence)
			start = i
		case md[i] == ']' && i+1 < len(md) && md[i+1] == '(':
			// 链接地址
			end := strings.IndexByte(md[i:], ')')
			if end < 0 {
				i++
				continue
			}
			mark(md[start:i])
			out.WriteString(md[i : i+end+1])
			i += end + 1
			start = i
		default:
			i++
		}
	}
	mark(md[start:])
	return out.String()
}
