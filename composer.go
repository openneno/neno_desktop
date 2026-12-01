package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"github.com/openneno/neno_desktop/internal/neno"
	"github.com/openneno/neno_desktop/internal/voice"
)

// composer 是笔记编辑器: 新建笔记、编辑笔记、写批注都用它。
type composer struct {
	a        *App
	doc      *richtext.Document
	noteID   string // 编辑已有的笔记
	parentID string // 批注的对象
	images   []pendingImage
	removed  []neno.Image
	sending  bool
	err      string

	linkOpen bool
	linkURL  string

	// #标签 补全
	tagStart   int // # 在文本中的位置, -1 表示没有在输入标签
	tagQuery   string
	tagChoices []string
	tagIndex   int

	// 语音
	clips         []*clipItem
	removedAudios []neno.Audio
	rec           voice.Recorder
	recInsert     int // 识别出的文字插入的位置, -1 为末尾
	levels        []float64

	// Markdown 模式: 直接编辑 Markdown 源码, 切换回来或发送时转换为富文本
	mdMode  bool
	mdText  string
	mdFocus bool
}

// pendingImage 是编辑器中的一张图片: 已保存的(img)或刚添加的(data)。
type pendingImage struct {
	id     int
	img    neno.Image
	data   []byte
	suffix string
	bmp    *ui.Bitmap
}

func newComposer(a *App, noteID, parentID string) *composer {
	return &composer{a: a, doc: richtext.NewDocument(richtext.Text{}), noteID: noteID, parentID: parentID, tagStart: -1}
}

func editComposer(a *App, n *neno.Note) *composer {
	cp := newComposer(a, n.ID, n.ParentID)
	cp.doc.SetText(noteText(n.Content))
	for _, img := range n.Images {
		cp.images = append(cp.images, pendingImage{img: img})
	}
	for _, au := range n.Audios {
		cp.clips = append(cp.clips, &clipItem{audio: au})
	}
	return cp
}

func (cp *composer) placeholder() string {
	switch {
	case cp.noteID != "":
		return "编辑笔记..."
	case cp.parentID != "":
		return "写下你的批注..."
	}
	return "现在的想法是..."
}

// addImageFile 添加一张本地图片。
func (cp *composer) addImageFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		cp.err = "读取图片失败: " + err.Error()
		return
	}
	cp.addImageData(data, strings.TrimPrefix(filepath.Ext(path), "."))
}

// addImageData 添加一张图片, 在后台解码预览(只保留缩小后的图), 原始数据在发送时保存。
func (cp *composer) addImageData(data []byte, suffix string) {
	a := cp.a
	a.clipSeq++
	id := a.clipSeq
	cp.images = append(cp.images, pendingImage{id: id, data: data, suffix: strings.ToLower(suffix)})
	cp.err = ""
	go func() {
		bmp, err := decodePending(data)
		a.post(func() {
			for i := range cp.images {
				if cp.images[i].id != id {
					continue
				}
				if err != nil {
					cp.images = append(cp.images[:i:i], cp.images[i+1:]...)
					cp.err = "不支持的图片格式"
				} else {
					cp.images[i].bmp = bmp
				}
				return
			}
		})
	}()
}

func (cp *composer) pickImages() {
	win := cp.a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   win,
			Title:    "添加图片",
			Multiple: true,
			Filters:  []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		win.Update(func() {
			for _, p := range paths {
				cp.addImageFile(p)
			}
		})
	}()
}

// pasteImage 在剪贴板中有图片时把它加到笔记中。
func (cp *composer) pasteImage(svc ui.Services) bool {
	data := svc.ReadClipboardData(transfer.PNG, transfer.FileList)
	if b, err := data.Read(transfer.PNG); err == nil && len(b) > 0 {
		cp.addImageData(b, "png")
		return true
	}
	if files, err := data.Files(); err == nil {
		added := false
		for _, f := range files {
			if isImageFile(f) {
				cp.addImageFile(f)
				added = true
			}
		}
		return added
	}
	return false
}

func isImageFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return true
	}
	return false
}

func (cp *composer) empty() bool {
	if cp.mdMode {
		return strings.TrimSpace(cp.mdText) == "" && len(cp.images) == 0 && len(cp.clips) == 0
	}
	return isBlank(cp.doc.Text()) && len(cp.images) == 0 && len(cp.clips) == 0
}

// send 保存笔记, 成功后清空编辑器。返回是否保存了。
func (cp *composer) send() bool {
	if cp.sending || cp.empty() || cp.rec != nil || cp.transcribing() {
		return false
	}
	if cp.mdMode {
		cp.doc.SetText(richtext.ParseMarkdown(cp.mdText))
	}
	store := cp.a.store
	var images []neno.Image
	for _, p := range cp.images {
		if p.data == nil {
			images = append(images, p.img)
			continue
		}
		img, err := store.AddImage(p.data, p.suffix)
		if err != nil {
			cp.err = "保存图片失败: " + err.Error()
			return false
		}
		images = append(images, img)
	}
	var audios []neno.Audio
	for _, ci := range cp.clips {
		if ci.data == nil {
			audios = append(audios, ci.audio)
			continue
		}
		au, err := store.AddAudio(ci.data, "wav", time.Duration(ci.audio.DurationMS)*time.Millisecond, ci.audio.Text)
		if err != nil {
			cp.err = "保存录音失败: " + err.Error()
			return false
		}
		// 保存后语音条改用仓库中的 key, 界面状态跟着走
		ci.data, ci.audio = nil, au
		audios = append(audios, au)
	}
	content, pure := draftFromText(cp.doc.Text())
	_, err := store.Save(cp.noteID, neno.Draft{
		Content: content, PureContent: pure, ParentID: cp.parentID, Images: images, Audios: audios,
	})
	if err != nil {
		cp.err = "保存失败: " + err.Error()
		return false
	}
	if len(cp.removed) > 0 {
		store.RemoveImages(cp.removed)
	}
	if len(cp.removedAudios) > 0 {
		store.RemoveAudios(cp.removedAudios)
	}
	cp.doc.SetText(richtext.Text{})
	cp.mdText = ""
	cp.images, cp.removed, cp.clips, cp.removedAudios, cp.err = nil, nil, nil, nil, ""
	cp.tagStart = -1
	return true
}

// ---------- #标签 补全 ----------

// updateTagCompletion 根据光标前的文字判断是否在输入标签。
func (cp *composer) updateTagCompletion() {
	_, caret := cp.doc.Selection()
	text := []rune(cp.doc.Text().String())
	if caret > len(text) {
		caret = len(text)
	}
	i := caret
	for i > 0 && !unicode.IsSpace(text[i-1]) && text[i-1] != '#' {
		i--
	}
	if i == 0 || text[i-1] != '#' {
		cp.tagStart = -1
		return
	}
	query := string(text[i:caret])
	if cp.tagStart != i-1 || cp.tagQuery != query {
		cp.tagIndex = 0
	}
	cp.tagStart, cp.tagQuery = i-1, query
	cp.tagChoices = cp.tagChoices[:0]
	q := strings.ToLower("#" + query)
	for _, t := range cp.a.allTags {
		if strings.HasPrefix(strings.ToLower(t), q) && t != "#"+query {
			cp.tagChoices = append(cp.tagChoices, t)
		}
	}
	if len(cp.tagChoices) < 8 {
		for _, t := range cp.a.allTags {
			if !strings.HasPrefix(strings.ToLower(t), q) && strings.Contains(strings.ToLower(t), strings.ToLower(query)) {
				cp.tagChoices = append(cp.tagChoices, t)
			}
		}
	}
	// 置顶的标签排在前面
	pinned := cp.a.tagSettings
	sort.SliceStable(cp.tagChoices, func(i, j int) bool {
		return pinned.IsPinned(cp.tagChoices[i]) && !pinned.IsPinned(cp.tagChoices[j])
	})
	if len(cp.tagChoices) > 8 {
		cp.tagChoices = cp.tagChoices[:8]
	}
	if cp.tagIndex >= len(cp.tagChoices) {
		cp.tagIndex = 0
	}
}

func (cp *composer) completing() bool { return cp.tagStart >= 0 && len(cp.tagChoices) > 0 }

func (cp *composer) acceptTag(tag string) {
	_, caret := cp.doc.Selection()
	start := cp.tagStart
	cp.doc.Edit(func(e *richtext.Edit) {
		e.ReplaceString(start, caret, tag+" ", richtext.Attributes{})
		end := start + len([]rune(tag)) + 1
		e.Select(end, end)
	})
	cp.tagStart = -1
}

// onKey 处理编辑器中的按键: 补全标签, Ctrl+Enter 发送, 粘贴图片。
func (cp *composer) onKey(svc ui.Services, o composerOptions) func(ui.Key, ui.Modifiers) bool {
	onSent := o.onSent
	return func(key ui.Key, mods ui.Modifiers) bool {
		if cp.completing() {
			switch key {
			case ui.KeyDown:
				cp.tagIndex = (cp.tagIndex + 1) % len(cp.tagChoices)
				return true
			case ui.KeyUp:
				cp.tagIndex = (cp.tagIndex + len(cp.tagChoices) - 1) % len(cp.tagChoices)
				return true
			case ui.KeyEnter, ui.KeyTab:
				if mods == 0 {
					cp.acceptTag(cp.tagChoices[cp.tagIndex])
					return true
				}
			case ui.KeyEscape:
				cp.tagStart = -1
				return true
			}
		}
		if key == ui.KeyEscape && mods == 0 && o.onEscape != nil {
			o.onEscape()
			return true
		}
		if key == ui.KeyEnter && mods&ui.Cmd != 0 {
			if cp.send() && onSent != nil {
				onSent()
			}
			return true
		}
		if key == ui.KeyV && mods&ui.Cmd != 0 && mods&ui.Shift == 0 {
			return cp.pasteImage(svc)
		}
		return false
	}
}

// ---------- 视图 ----------

type composerOptions struct {
	minHeight float32
	maxHeight float32
	autoFocus bool
	onSent    func()
	onCancel  func()
	// onEscape: 在编辑器中按 Esc(没有在补全标签时)
	onEscape func()
	// onBlurEmpty: 焦点离开编辑器且没有内容时
	onBlurEmpty func()
	// compact: 窄的地方只显示常用的工具
	compact bool
	// noHint: 不显示"Ctrl ↵ 发送"(窗口中已经有提示)
	noHint bool
	// bare: 没有卡片外框, 编辑器铺满所在的区域(快速记录小窗)
	bare bool
	// hint 和 sendLabel 替换工具栏右侧的提示和按钮文字
	hint      string
	sendLabel string
}

func (a *App) composerView(c *ui.Context, cp *composer, o composerOptions) {
	p := a.pal
	svc := c.Services()
	var box ui.Element
	padTop, padX := float32(14), float32(16)
	if o.bare {
		box = ui.Column(c).Grow(1).MinHeight(0)
		padTop, padX = 10, 22
	} else {
		box = ui.Column(c).Background(p.surface).Radius(12).Border(1, p.line).Shadow(0, 1, 2, 0, p.shadow)
		if box.FocusWithin() {
			box.Border(1.5, p.primary)
		}
	}
	if box.FocusLeft() && cp.empty() && o.onBlurEmpty != nil {
		o.onBlurEmpty()
	}
	if box.FileDragOver() {
		if o.bare {
			box.Background(p.primarySoft)
		} else {
			box.Border(1.5, p.primary).Background(p.primarySoft)
		}
	}
	for _, f := range box.DroppedFiles() {
		if isImageFile(f) {
			cp.addImageFile(f)
		}
	}
	box.Children(func() {
		area := ui.Box(c).Padding(padTop, padX, 6, padX)
		if o.bare {
			area.Grow(1).MinHeight(0)
		}
		area.Children(func() {
			if cp.mdMode {
				a.markdownArea(c, cp, o)
				return
			}
			ed := richtext.EditorBase(c, cp.doc, richtext.EditorOptions{
				Label:         "笔记内容",
				Placeholder:   cp.placeholder(),
				Font:          cp.font(o),
				OnKey:         cp.onKey(svc, o),
				OnLinkCommand: func() { cp.linkURL, cp.linkOpen = cp.doc.Formatting().Link, true },
				OnLink:        a.openLink,
				Spans:         tagSpans(p),
				SpansVersion:  int(len(p.paletteHash())),
				OnCommand: func(name string) bool {
					if name == "paste" {
						return cp.pasteImage(svc)
					}
					return false
				},
			})
			if o.bare {
				ed.Fill()
			} else {
				ed.MinHeight(o.minHeight).MaxHeight(o.maxHeight)
			}
			if o.autoFocus {
				ed.AutoFocus()
			}
			cp.updateTagCompletion()
			if caret, ok := cp.doc.CaretRect(); ok && cp.completing() && ed.FocusWithin() {
				caret.X += padX // 编辑器在外框中的位置
				caret.Y += padTop
				a.tagPopup(c, cp, caret)
			}
		})
		if len(cp.images) > 0 {
			a.imageStrip(c, cp)
		}
		if len(cp.clips) > 0 {
			ui.Column(c).Gap(6).Padding(4, 16).Children(func() {
				for _, ci := range cp.clips {
					ci := ci
					a.audioClip(c, ci, clipOptions{editable: true,
						onRetry:  func() { cp.transcribe(ci, -1) },
						onDelete: func() { cp.removeClip(ci) },
					})
				}
			})
		}
		if cp.err != "" {
			ui.Text(c, cp.err).FontSize(12).TextColor(p.danger).Padding(0, 16)
		}
		a.composerToolbar(c, cp, o)
	})
}

// font 返回编辑器的字体: 快速记录小窗的字大一些, 读起来更舒服。
func (cp *composer) font(o composerOptions) ui.Font {
	if o.bare {
		return ui.Font{Size: 16, LineHeight: 1.7}
	}
	return ui.Font{Size: 15, LineHeight: 1.6}
}

// tagSpans 把编辑器中的 #标签 显示为主题色。
func tagSpans(p palette) func(int, richtext.ParagraphStyle, []ui.Span) []ui.Span {
	return func(_ int, _ richtext.ParagraphStyle, spans []ui.Span) []ui.Span {
		var out []ui.Span
		for _, s := range spans {
			text := s.Text
			locs := neno.TagSpans(text, neno.ExtractTags(text))
			if len(locs) == 0 {
				out = append(out, s)
				continue
			}
			last := 0
			for _, l := range locs {
				if l[0] > last {
					part := s
					part.Text = text[last:l[0]]
					out = append(out, part)
				}
				part := s
				part.Text = text[l[0]:l[1]]
				part.Color = p.primaryText
				out = append(out, part)
				last = l[1]
			}
			if last < len(text) {
				part := s
				part.Text = text[last:]
				out = append(out, part)
			}
		}
		return out
	}
}

func (p palette) paletteHash() string {
	if p.dark {
		return "dark"
	}
	return "light-"
}

func (a *App) tagPopup(c *ui.Context, cp *composer, caret ui.Rect) {
	p := a.pal
	ui.Column(c).Absolute().Left(caret.X).Top(caret.Y+caret.H+4).MinWidth(180).MaxWidth(320).Padding(4).
		Background(p.surface).Radius(10).Border(1, p.lineStrong).Shadow(0, 12, 32, -8, ui.RGBA(0, 0, 0, 0.25)).
		ZIndex(10).Children(func() {
		for i, t := range cp.tagChoices {
			row := ui.Row(c.Key(t)).Gap(8).AlignItems(ui.Center).Padding(6, 10).Radius(6).Cursor(ui.CursorPointer).Transition(hoverFade)
			if i == cp.tagIndex {
				row.Background(p.primarySoft)
			} else if row.Hovered() {
				row.Background(p.surface3)
			}
			row.Children(func() {
				if ic := a.tagSettings.Icons[t]; ic != "" {
					ui.Text(c, ic).FontSize(13)
				} else {
					ui.Icon(c, icHashtag).FontSize(14).TextColor(p.ink3)
				}
				ui.Text(c, strings.TrimPrefix(t, "#")).FontSize(14).MaxLines(1).Ellipsis("…")
			})
			if row.Clicked() {
				cp.acceptTag(t)
			}
		}
	})
}

func (a *App) imageStrip(c *ui.Context, cp *composer) {
	p := a.pal
	ui.Row(c).Wrap().Gap(8).Padding(4, 16, 4, 16).Children(func() {
		for i := range cp.images {
			img := &cp.images[i]
			bmp := img.bmp
			if bmp == nil {
				bmp = a.noteBitmap(img.img)
			}
			idx := i
			ui.Box(c.Key(i)).Size(72, 72).Radius(8).Clip().Background(p.surface2).Children(func() {
				if bmp != nil {
					pic := ui.Image(c, bmp).Size(72, 72).Fit(ui.Cover).Cursor(ui.CursorZoomIn).Label("查看图片")
					if pic.Clicked() {
						items := make([]viewerItem, len(cp.images))
						for j, im := range cp.images {
							items[j] = viewerItem{img: im.img, bmp: im.bmp}
						}
						a.openViewer(items, idx)
					}
				}
				x := ui.Box(c).Size(20, 20).Center().Radius(10).Background(ui.RGBA(0, 0, 0, 0.55)).
					Attach(ui.AnchorTopRight, ui.AnchorTopRight).Top(4).Right(4).Cursor(ui.CursorPointer).Label("移除图片").
					Children(func() { ui.Icon(c, icClose).FontSize(13).TextColor(ui.RGB(255, 255, 255)) })
				x.OnClick(func() {
					if cp.images[idx].data == nil {
						cp.removed = append(cp.removed, cp.images[idx].img)
					}
					cp.images = append(cp.images[:idx:idx], cp.images[idx+1:]...)
				})
			})
		}
	})
}

// 工具栏放下全部内容需要的宽度: 10 个 30 宽的工具、分隔线、提示和发送按钮, 加上间距和内边距。
const (
	toolbarHintWidth = 500 // 全部工具和"Ctrl ↵ 发送"
	toolbarFullWidth = 420 // 全部工具, 没有提示
)

func (a *App) composerToolbar(c *ui.Context, cp *composer, o composerOptions) {
	p := a.pal
	f := cp.doc.Formatting()
	tool := func(ic *ui.SVG, label string, on bool) ui.Element {
		b := ui.Box(c.Key(label)).Size(30, 30).Center().Radius(7).Cursor(ui.CursorPointer).Label(label).Tooltip(label).
			Focusable().Role(ui.RoleButton).KeepFocus().Transition(hoverFade)
		pressScale(b)
		switch {
		case on:
			b.Background(p.primarySoft)
		case b.Hovered():
			b.Background(p.surface3)
		}
		b.Children(func() {
			color := p.ink2
			if on {
				color = p.primaryText
			}
			ui.Icon(c, ic).FontSize(17).TextColor(color)
		})
		return b
	}
	if cp.rec != nil {
		a.recordingBar(c, cp)
		return
	}
	bar := ui.Row(c).AlignItems(ui.Center).Gap(2).Padding(6, 10, 10, 10).BorderWidth(1, 0, 0, 0).BorderColor(p.line)
	if o.bare {
		bar.Padding(8, 14, 10, 14).Shrink(0)
	}
	// 按工具栏上一帧的宽度决定显示多少: 放不下时先去掉"Ctrl ↵ 发送", 再只留常用的工具
	compact, showHint := o.compact, true
	if w := bar.LayoutBounds().W; w > 0 {
		compact = compact || w < toolbarFullWidth
		showHint = w >= toolbarHintWidth
	} else {
		c.Invalidate() // 第一帧还没有宽度, 量好后再画一帧
	}
	o.compact = compact
	bar.Children(func() {
		if tool(icHashtag, "插入标签", false).Clicked() {
			cp.insertText("#")
		}
		// 窄的地方(右侧面板)只留常用的: 格式仍然可以用快捷键和 Markdown 语法
		if !o.compact {
			if cp.mdMode {
				cp.mdTools(c, tool)
			} else {
				cp.richTools(c, tool, f)
			}
		}
		if tool(icImage, "添加图片 (也可以粘贴或拖入)", false).Clicked() {
			cp.pickImages()
		}
		if tool(icMic, "语音输入", false).Clicked() {
			cp.toggleRecording()
		}
		if !o.compact {
			ui.Box(c).Size(1, 16).Background(p.lineStrong).Margin(0, 3)
			mdLabel := "切换到 Markdown 模式"
			if cp.mdMode {
				mdLabel = "切换到富文本模式"
			}
			if tool(icMarkdown, mdLabel, cp.mdMode).Clicked() {
				cp.toggleMarkdown()
			}
		}
		ui.Spacer(c)
		if o.onCancel != nil {
			if ui.Button(c, "取消").Clicked() {
				o.onCancel()
			}
		} else {
			switch {
			case !showHint:
			case o.hint != "":
				ui.Text(c, o.hint).FontSize(12).TextColor(p.ink3).MarginEnd(10).NoWrap()
			case !o.compact && !o.noHint:
				ui.Text(c, "Ctrl ↵ 发送").FontSize(12).TextColor(p.ink3).MarginEnd(8).NoWrap()
			}
		}
		label := "发送"
		if cp.noteID != "" {
			label = "保存"
		}
		if o.sendLabel != "" {
			label = o.sendLabel
		}
		send := ui.PrimaryButton(c, label).Disabled(cp.empty() || cp.transcribing()).MinWidth(64)
		if send.Clicked() {
			if cp.send() && o.onSent != nil {
				o.onSent()
			}
		}
	})
}

func (cp *composer) richTools(c *ui.Context, tool func(*ui.SVG, string, bool) ui.Element, f richtext.Formatting) {
	{
		if tool(icBold, "加粗 (Ctrl+B)", f.Bold == richtext.FormatOn).Clicked() {
			cp.doc.ToggleBold()
		}
		if tool(icBullets, "无序列表", f.Paragraph.List == richtext.Bullets).Clicked() {
			cp.doc.ToggleList(richtext.Bullets)
		}
		if tool(icNumbers, "有序列表", f.Paragraph.List == richtext.Numbers).Clicked() {
			cp.doc.ToggleList(richtext.Numbers)
		}
		if tool(icUnderline, "下划线 (Ctrl+U)", f.Underline == richtext.FormatOn).Clicked() {
			cp.doc.ToggleUnderline()
		}
		if tool(icQuote, "引用", f.Paragraph.Quote).Clicked() {
			cp.doc.ToggleQuote()
		}
		link := tool(icLink, "链接 (Ctrl+K)", f.Link != "")
		if link.Clicked() {
			cp.linkURL, cp.linkOpen = f.Link, true
		}
		ui.Popover(c, link, &cp.linkOpen, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(8).Children(func() {
				in := ui.TextInput(c, &cp.linkURL).Placeholder("https://").Width(260).AutoFocus().Label("链接地址")
				if in.Submitted() || ui.PrimaryButton(c, "确定").Clicked() {
					cp.doc.SetLink(strings.TrimSpace(cp.linkURL))
					cp.linkOpen = false
				}
				if f.Link != "" && ui.Button(c, "移除").Clicked() {
					cp.doc.SetLink("")
					cp.linkOpen = false
				}
			})
		})
	}
}
