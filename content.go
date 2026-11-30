package main

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui/richtext"

	"github.com/openneno/neno_desktop/internal/neno"
)

// 笔记内容以 html 保存(网页版 Quill 编辑器的格式), 桌面端编辑时转换为 richtext.Text,
// 保存时再转换回 html; 展示时转换为 Markdown, 用 Markdown 视图显示。

// Quill 用 <p><br></p> 表示空行, richtext 会把其中的 <br> 再算作一次换行。
var quillEmptyLine = regexp.MustCompile(`<p>\s*<br\s*/?>\s*</p>`)

// noteText 把笔记的 html 转换为可编辑的文本。
func noteText(html string) richtext.Text {
	return richtext.ParseHTML(quillEmptyLine.ReplaceAllString(html, "<p></p>"))
}

// textHTML 把编辑器的文本转换为保存的 html。
func textHTML(t richtext.Text) string {
	h := t.HTML()
	h = strings.TrimPrefix(h, `<meta charset="utf-8">`)
	return h
}

// tagScheme 是展示时 #标签 链接的地址前缀, 点击后筛选这个标签。
const tagScheme = "neno-tag:"

func tagLink(tag string) string { return tagScheme + url.QueryEscape(tag) }

func tagFromLink(link string) (string, bool) {
	rest, ok := strings.CutPrefix(link, tagScheme)
	if !ok {
		return "", false
	}
	tag, err := url.QueryUnescape(rest)
	return tag, err == nil
}

// noteMarkdown 返回笔记展示用的 Markdown: 笔记的标签变成可以点击的链接。
func noteMarkdown(n *neno.Note) string {
	t := noteText(n.Content)
	if n.Content == "" && n.PureContent != "" {
		t = richtext.NewText(n.PureContent)
	}
	// 标签所在的文字加上链接, 已经是链接或代码的文字不处理
	plain := []rune(t.PlainText())
	type span struct{ start, end int }
	var spans []span
	text := string(plain)
	for _, m := range neno.TagSpans(text, n.Tags) {
		start := len([]rune(text[:m[0]]))
		end := start + len([]rune(text[m[0]:m[1]]))
		spans = append(spans, span{start, end})
	}
	for _, s := range spans {
		a := t.AttributesAt(s.start)
		if a.Link != "" || a.Code {
			continue
		}
		tag := string(plain[s.start:s.end])
		t = t.Format(s.start, s.end, func(a *richtext.Attributes) { a.Link = tagLink(tag) })
	}
	return t.Markdown()
}

// draftFromText 从编辑器的内容生成保存的字段。
func draftFromText(t richtext.Text) (content, pure string) {
	pure = strings.TrimRight(t.PlainText(), "\n")
	return textHTML(t), pure
}

// isBlank 返回编辑器是否没有内容。
func isBlank(t richtext.Text) bool {
	return strings.TrimSpace(t.PlainText()) == ""
}

// plainPreview 返回笔记的单行预览。
func plainPreview(n *neno.Note, max int) string {
	s := strings.Join(strings.Fields(n.PlainText()), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}
