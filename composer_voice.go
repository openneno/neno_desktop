package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"github.com/openneno/neno_desktop/internal/voice"
)

const levelCount = 48

// ---------- 语音输入 ----------

func (cp *composer) transcribing() bool {
	for _, ci := range cp.clips {
		if ci.status == "transcribing" {
			return true
		}
	}
	return false
}

func (cp *composer) toggleRecording() {
	if cp.rec != nil {
		cp.finishRecording()
		return
	}
	if !voice.Supported() {
		cp.err = "这个系统暂不支持录音"
		return
	}
	// 记住光标位置, 识别出的文字插入到这里
	cp.recInsert = -1
	if !cp.mdMode {
		_, caret := cp.doc.Selection()
		cp.recInsert = caret
	}
	rec, err := voice.Start()
	if err != nil {
		cp.err = "无法使用麦克风: " + err.Error()
		return
	}
	cp.err = ""
	cp.rec = rec
	cp.levels = make([]float64, levelCount)
}

func (cp *composer) cancelRecording() {
	if cp.rec == nil {
		return
	}
	cp.rec.Cancel()
	cp.rec = nil
}

func (cp *composer) finishRecording() {
	rec := cp.rec
	if rec == nil {
		return
	}
	cp.rec = nil
	wav, d, err := rec.Stop()
	if err != nil {
		cp.err = "录音失败: " + err.Error()
		return
	}
	if d < voice.MinDuration {
		return // 误触, 不保存
	}
	cp.a.clipSeq++
	ci := &clipItem{uid: fmt.Sprintf("rec-%d", cp.a.clipSeq), data: wav}
	ci.audio.SuffixName = "wav"
	ci.audio.DurationMS = d.Milliseconds()
	cp.clips = append(cp.clips, ci)
	cp.transcribe(ci, cp.recInsert)
}

// transcribe 识别一段语音, 识别出的文字插入编辑器(insertAt<0 时不插入, 用于重新识别)。
func (cp *composer) transcribe(ci *clipItem, insertAt int) {
	a := cp.a
	key := a.asrKey()
	if key == "" {
		ci.status, ci.err = "error", "录音已保留。在 设置 → 语音输入 中填写 DeepSeek API Key 后, 可以重新识别为文字"
		return
	}
	data := ci.data
	if data == nil {
		var ok bool
		if data, ok = a.store.ReadMedia("audio", ci.audio.Key); !ok {
			ci.status, ci.err = "error", "语音还没有同步到这台设备"
			return
		}
	}
	retry := insertAt < 0
	ci.status, ci.err = "transcribing", ""
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
		defer cancel()
		text, err := voice.Transcribe(ctx, data, key, "speech."+ci.audio.SuffixName)
		a.post(func() {
			// 识别期间语音可能已被移除
			found := false
			for _, x := range cp.clips {
				found = found || x == ci
			}
			if !found {
				return
			}
			switch {
			case err != nil:
				ci.status, ci.err = "error", err.Error()
			case text == "":
				ci.status, ci.err = "error", "没有识别到文字"
			default:
				ci.status, ci.err = "", ""
				ci.audio.Text = text
				if retry {
					insertAt = math.MaxInt
				}
				cp.insertTranscript(text, insertAt)
			}
		})
	}()
}

// insertTranscript 插入识别出的文字, 与前面的文字之间留一个空格, 避免和 #标签 连在一起。
func (cp *composer) insertTranscript(text string, at int) {
	if cp.mdMode {
		if cp.mdText != "" && !strings.HasSuffix(cp.mdText, " ") && !strings.HasSuffix(cp.mdText, "\n") {
			text = " " + text
		}
		cp.mdText += text
		return
	}
	plain := []rune(cp.doc.Text().String())
	end := len(plain)
	if end > 0 && plain[end-1] == '\n' {
		end--
	}
	if at < 0 || at > end {
		at = end
	}
	if at > 0 && !unicode.IsSpace(plain[at-1]) {
		text = " " + text
	}
	cp.doc.Edit(func(e *richtext.Edit) {
		e.ReplaceString(at, at, text, richtext.Attributes{})
		n := at + len([]rune(text))
		e.Select(n, n)
	})
}

func (cp *composer) removeClip(ci *clipItem) {
	for i, x := range cp.clips {
		if x == ci {
			cp.clips = append(cp.clips[:i:i], cp.clips[i+1:]...)
			break
		}
	}
	if ci.data == nil && ci.audio.Key != "" {
		cp.removedAudios = append(cp.removedAudios, ci.audio)
	}
}

// recordingBar 在录音时替换工具栏: 呼吸的圆点, 时长, 音量, 取消和完成。
func (a *App) recordingBar(c *ui.Context, cp *composer) {
	p := a.pal
	rec := cp.rec
	elapsed := rec.Elapsed()
	if elapsed >= voice.MaxDuration {
		cp.finishRecording()
		return
	}
	cp.levels = append(cp.levels[1:], rec.Level())
	c.After(100 * time.Millisecond)
	ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(6, 10, 10, 18).Height(46).BorderWidth(1, 0, 0, 0).BorderColor(p.line).
		Label("正在录音").Children(func() {
		dot := ui.Box(c).Size(8, 8).Radius(4).Background(p.primary)
		dot.Opacity(0.45 + 0.55*float32(math.Abs(math.Sin(float64(dot.Loop("breathe", 1600*time.Millisecond, ui.Linear))*math.Pi))))
		ui.Text(c, formatDuration(elapsed)).FontSize(13).TextColor(p.ink2).FontFeatures("tnum").Width(40)
		ui.Row(c).Grow(1).Height(24).Gap(2).AlignItems(ui.Center).ClipX().Children(func() {
			for i, l := range cp.levels {
				ui.Box(c.Key(i)).Width(2).Height(3 + float32(l)*15).Radius(1).Background(p.primary.Alpha(0.6)).Shrink(0)
			}
		})
		if left := voice.MaxDuration - elapsed; left < 20*time.Second {
			ui.Text(c, "剩余 "+formatDuration(left+999*time.Millisecond)).FontSize(12).TextColor(p.ink3)
		}
		if ui.Button(c, "取消").Clicked() {
			cp.cancelRecording()
		}
		done := ui.Button(c, "").TextColor(p.primaryText).Children(func() {
			ui.Icon(c, icCheck)
			ui.Text(c, "完成").SingleLine()
		})
		if done.Clicked() {
			cp.finishRecording()
		}
	})
}

// ---------- Markdown 模式 ----------

func (cp *composer) toggleMarkdown() {
	if cp.mdMode {
		cp.doc.SetText(richtext.ParseMarkdown(cp.mdText))
		cp.mdMode = false
		return
	}
	cp.mdText = strings.TrimRight(cp.doc.Text().Markdown(), "\n")
	cp.mdMode = true
	cp.tagStart = -1
}

func (cp *composer) insertText(s string) {
	if cp.mdMode {
		cp.mdText += s
		cp.mdFocus = true
		return
	}
	cp.doc.InsertText(s)
}

func (a *App) markdownArea(c *ui.Context, cp *composer, o composerOptions) {
	p := a.pal
	ta := ui.TextArea(c, &cp.mdText).Placeholder("用 Markdown 书写: **加粗**, - 列表, > 引用, [文字](网址)").
		Label("Markdown").FontSize(14).Font("monospace").MinHeight(o.minHeight).MaxHeight(o.maxHeight).
		Background(ui.Transparent).Border(0, ui.Transparent).Padding(0)
	if cp.mdFocus || o.autoFocus {
		ta.Focus()
		cp.mdFocus = false
	}
	if ta.Shortcut(ui.Cmd, ui.KeyEnter) {
		if cp.send() && o.onSent != nil {
			o.onSent()
		}
	}
	_ = p
}

// mdTools 是 Markdown 模式的工具栏: 插入对应的语法。
func (cp *composer) mdTools(c *ui.Context, tool func(*ui.SVG, string, bool) ui.Element) {
	add := func(prefix string) {
		if cp.mdText != "" && !strings.HasSuffix(cp.mdText, "\n") {
			cp.mdText += "\n"
		}
		cp.mdText += prefix
		cp.mdFocus = true
	}
	if tool(icBold, "加粗 **文字**", false).Clicked() {
		cp.mdText += "****"
		cp.mdFocus = true
	}
	if tool(icBullets, "无序列表 - ", false).Clicked() {
		add("- ")
	}
	if tool(icNumbers, "有序列表 1. ", false).Clicked() {
		add("1. ")
	}
	if tool(icCode, "代码 `代码`", false).Clicked() {
		cp.mdText += "``"
		cp.mdFocus = true
	}
	if tool(icQuote, "引用 > ", false).Clicked() {
		add("> ")
	}
	if tool(icLink, "链接 [文字](网址)", false).Clicked() {
		cp.mdText += "[文字](https://)"
		cp.mdFocus = true
	}
}
