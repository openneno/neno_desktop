package main

import (
	"bytes"
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"github.com/openneno/neno_desktop/internal/neno"
)

// 语音条, 与网页版 AudioClip 一致:
//   - 平时不显示进度条, 播放进度画在播放按钮外的细圈上;
//   - 在语音条上左右拖动时才出现进度, 松开跳到对应位置; 方向键前后跳 5 秒;
//   - 笔记中的语音条宽度随时长变化, 编辑器中铺满并显示识别状态, 可以重新识别或移除;
//   - 识别出的原文默认收起, 点击右侧的图标展开。

// clipItem 是一段语音: 已保存的(audio.Key 不为空)或刚录好的(data)。
type clipItem struct {
	uid    string
	audio  neno.Audio
	data   []byte // 还没有保存的录音
	status string // "" | "transcribing" | "error"
	err    string
}

func (ci *clipItem) key() string {
	if ci.audio.Key != "" {
		return ci.audio.Key
	}
	return ci.uid
}

type audioPlayer struct {
	key    string
	player *audio.Player
	err    string
}

// clipUI 是语音条的界面状态。
type clipUI struct {
	showText bool
	scrub    float64 // 拖动中的位置 0~1, <0 表示没有拖动
	dragging bool
	dragX    float32
}

func (a *App) clipState(key string) *clipUI {
	st := a.clipUIs[key]
	if st == nil {
		st = &clipUI{scrub: -1}
		a.clipUIs[key] = st
	}
	return st
}

// ensurePlayer 准备播放这段语音, 同一时间只播放一段。
func (a *App) ensurePlayer(ci *clipItem) *audioPlayer {
	key := ci.key()
	if a.playing != nil && a.playing.key == key {
		return a.playing
	}
	a.stopAudio()
	ap := &audioPlayer{key: key}
	a.playing = ap
	data := ci.data
	if data == nil {
		var ok bool
		if data, ok = a.store.ReadMedia(neno.KindAudio, ci.audio.Key); !ok {
			ap.err = "语音还没有同步到这台设备"
			return ap
		}
	}
	p, err := audio.OpenStream(bytes.NewReader(data))
	if err != nil {
		ap.err = "无法播放这种格式的录音"
		return ap
	}
	ap.player = p
	p.OnEnd(func() {
		a.post(func() {
			if ap.player != nil {
				ap.player.Stop()
			}
		})
	})
	return ap
}

func (a *App) togglePlay(ci *clipItem) {
	ap := a.ensurePlayer(ci)
	if ap.player == nil {
		return
	}
	if ap.player.Playing() {
		ap.player.Pause()
	} else {
		ap.player.Play()
	}
}

func (a *App) seekClip(ci *clipItem, to time.Duration) {
	ap := a.ensurePlayer(ci)
	if ap.player == nil {
		return
	}
	ap.player.Seek(max(0, to))
}

func (a *App) stopAudio() {
	if a.playing != nil && a.playing.player != nil {
		a.playing.player.Close()
	}
	a.playing = nil
}

func formatDuration(d time.Duration) string {
	s := int(math.Round(max(0, d.Seconds())))
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

type clipOptions struct {
	editable bool
	onRetry  func()
	onDelete func()
}

func (a *App) audioClip(c *ui.Context, ci *clipItem, o clipOptions) {
	p := a.pal
	key := ci.key()
	st := a.clipState(key)
	ap := a.playing
	mine := ap != nil && ap.key == key
	playing := mine && ap.player != nil && ap.player.Playing()
	total := time.Duration(ci.audio.DurationMS) * time.Millisecond
	var pos time.Duration
	if mine && ap.player != nil {
		pos = ap.player.Position()
		if d := ap.player.Duration(); total <= 0 && d > 0 {
			total = d
		}
	}
	progress := 0.0
	if total > 0 {
		progress = min(1, float64(pos)/float64(total))
	}
	if st.scrub >= 0 {
		progress = st.scrub
	}
	shown := total
	switch {
	case st.scrub >= 0:
		shown = time.Duration(st.scrub * float64(total))
	case playing || pos > 0:
		shown = pos
	}
	text := ci.audio.Text
	missing := mine && ap.err != ""

	box := ui.Column(c.Key(key)).Radius(12).Border(1, p.line).Background(p.surface2.Alpha(0.6)).Clip()
	if !o.editable && !st.showText {
		// 宽度随时长变化(与安卓端、网页版一致)
		box.MaxWidth(150 + float32(total.Seconds())*2.4).MinWidth(150)
	}
	box.Children(func() {
		row := ui.Row(c).Height(40).AlignItems(ui.Center).Gap(10).Padding(0, 6).
			Cursor(ui.CursorResizeEW).Focusable().Label("播放进度, 左右拖动或方向键调整").Tooltip("左右拖动调整进度")
		// 拖动: 横向移动超过几个像素才开始, 点击按钮不受影响
		width := row.Bounds().W
		if row.Pressed() && total > 0 {
			if x, _, ok := row.PointerPosition(); ok || st.dragging {
				if !st.dragging {
					if st.dragX == 0 {
						st.dragX = x + 0.001
					} else if math.Abs(float64(x-st.dragX)) >= 5 {
						st.dragging = true
					}
				}
				if st.dragging && width > 0 {
					st.scrub = float64(min(max(x/width, 0), 1))
				}
			}
		} else if st.dragging || st.dragX != 0 {
			if st.dragging && st.scrub >= 0 {
				a.seekClip(ci, time.Duration(st.scrub*float64(total)))
			}
			st.dragging, st.dragX, st.scrub = false, 0, -1
		}
		if row.Focused() {
			if c.Shortcut(0, ui.KeyRight) {
				a.seekClip(ci, pos+5*time.Second)
			}
			if c.Shortcut(0, ui.KeyLeft) {
				a.seekClip(ci, pos-5*time.Second)
			}
		}
		row.Children(func() {
			// 只在拖动时出现的进度
			if st.scrub >= 0 {
				ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Width(float32(progress) * width).
					Background(p.primary.Alpha(0.14)).PassThrough()
			}
			label := "播放语音"
			if playing {
				label = "暂停"
			}
			play := ui.Box(c).Size(32, 32).Center().Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(label).Disabled(missing)
			if missing {
				play.Tooltip("语音还没有同步到这台设备")
			}
			fill := p.primary.Alpha(0.12)
			if play.Hovered() {
				fill = p.primary.Alpha(0.2)
			}
			ring := progress
			ringColor := p.primary
			play.Draw(func(pt *ui.Painter, r ui.Rect) {
				cx, cy := r.X+r.W/2, r.Y+r.H/2
				pt.Fill(ui.Rect{X: cx - 13, Y: cy - 13, W: 26, H: 26}, fill, 13)
				if ring > 0 {
					// 从正上方顺时针画出进度
					n := max(2, int(ring*64))
					pts := make([][2]float32, 0, n+1)
					for i := 0; i <= n; i++ {
						t := ring * float64(i) / float64(n) * 2 * math.Pi
						pts = append(pts, [2]float32{cx + 14.5*float32(math.Sin(t)), cy - 14.5*float32(math.Cos(t))})
					}
					pt.StrokePolyline(pts, 2, ringColor)
				}
			})
			ic := icPlay
			if playing {
				ic = icPause
			}
			play.Children(func() { ui.Icon(c, ic).FontSize(16).TextColor(p.primaryText) })
			if play.Clicked() {
				a.togglePlay(ci)
			}
			tc := p.ink3
			if st.scrub >= 0 {
				tc = p.primaryText
			}
			ui.Text(c, formatDuration(shown)).FontSize(13).TextColor(tc).FontFeatures("tnum")
			ui.Spacer(c)
			switch {
			case ci.status == "transcribing":
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					sp := ui.Icon(c, icLoader).FontSize(13).TextColor(p.ink3)
					sp.Rotate(sp.Loop("spin", time.Second, ui.Linear) * 360)
					ui.Text(c, "识别中").FontSize(12).TextColor(p.ink3)
				})
			case text != "":
				tl := "展开原文"
				if st.showText {
					tl = "收起原文"
				}
				tb := ui.Box(c).Size(32, 32).Center().Radius(8).Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(tl).Tooltip(tl)
				color := p.ink3
				switch {
				case st.showText:
					tb.Background(p.primary.Alpha(0.12))
					color = p.primaryText
				case tb.Hovered():
					tb.Background(p.surface3)
					color = p.ink
				}
				tb.Children(func() { ui.Icon(c, icAlignLeft).FontSize(17).TextColor(color) })
				if tb.Clicked() {
					st.showText = !st.showText
				}
			}
			if o.editable {
				small := func(ic *ui.SVG, label string) ui.Element {
					b := ui.Box(c).Size(28, 28).Center().Radius(7).Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(label).Tooltip(label)
					if b.Hovered() {
						b.Background(p.surface3)
					}
					b.Children(func() { ui.Icon(c, ic).FontSize(15).TextColor(p.ink3) })
					return b
				}
				if ci.status == "error" || (ci.status != "transcribing" && text == "") {
					if small(icRefresh, "重新识别").Clicked() && o.onRetry != nil {
						o.onRetry()
					}
				}
				if small(icClose, "移除语音").Clicked() && o.onDelete != nil {
					if mine {
						a.stopAudio()
					}
					o.onDelete()
				}
			}
		})
		switch {
		case ci.status == "error" && ci.err != "":
			ui.Row(c).Gap(4).AlignItems(ui.Center).Padding(6, 12).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
				ui.Icon(c, icInfo).FontSize(12).TextColor(p.ink3)
				ui.Text(c, ci.err).FontSize(12).TextColor(p.ink3).Grow(1)
			})
		case mine && ap.err != "":
			ui.Row(c).Gap(4).AlignItems(ui.Center).Padding(6, 12).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
				ui.Icon(c, icInfo).FontSize(12).TextColor(p.ink3)
				ui.Text(c, ap.err).FontSize(12).TextColor(p.ink3)
			})
		case st.showText && text != "":
			ui.Text(c, text).FontSize(14).LineHeight(1.6).TextColor(p.ink2).Selectable().
				Padding(10, 14).BorderWidth(1, 0, 0, 0).BorderColor(p.line)
		}
	})
	if playing || st.scrub >= 0 {
		c.After(100 * time.Millisecond)
	}
}
