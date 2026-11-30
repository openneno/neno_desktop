package main

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

// 图标来自 Remix Icon(Apache-2.0), 与网页版相同。
//
//go:embed resources/icons/*.svg
var iconFS embed.FS

//go:embed resources/cat.png
var catPNG []byte

func icon(name string) *ui.SVG {
	data, err := iconFS.ReadFile("resources/icons/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(data)
}

var (
	icAlert      = icon("alert-line")
	icArrowDown  = icon("arrow-down-s-line")
	icArrowRight = icon("arrow-right-s-line")
	icArrowLeft  = icon("arrow-left-s-line")
	icCalendar   = icon("calendar-check-line")
	icAnnotate   = icon("chat-quote-line")
	icCheck      = icon("check-line")
	icClose      = icon("close-line")
	icCode       = icon("code-line")
	icComputer   = icon("computer-line")
	icParent     = icon("corner-left-up-line")
	icDelete     = icon("delete-bin-line")
	icDownload   = icon("download-2-line")
	icEdit       = icon("edit-line")
	icEmotion    = icon("emotion-line")
	icError      = icon("error-warning-line")
	icExternal   = icon("external-link-line")
	icEye        = icon("eye-line")
	icEyeOff     = icon("eye-off-line")
	icCopy       = icon("file-copy-line")
	icFootprint  = icon("footprint-line")
	icGithub     = icon("github-line")
	icHashtag    = icon("hashtag")
	icImage      = icon("image-line")
	icLink       = icon("links-line")
	icLogout     = icon("logout-box-r-line")
	icLoop       = icon("loop-right-line")
	icMarkdown   = icon("markdown-line")
	icMoon       = icon("moon-line")
	icMore       = icon("more-fill")
	icPause      = icon("pause-fill")
	icPlay       = icon("play-fill")
	icPin        = icon("pushpin-line")
	icUnpin      = icon("unpin-line")
	icQR         = icon("qr-code-line")
	icLogo       = icon("quill-pen-fill")
	icQuill      = icon("quill-pen-line")
	icRefresh    = icon("refresh-line")
	icSearch     = icon("search-line")
	icSettings   = icon("settings-3-line")
	icSun        = icon("sun-line")
	icUpload     = icon("upload-2-line")
	icBold       = icon("bold")
	icUnderline  = icon("underline")
	icBullets    = icon("list-unordered")
	icNumbers    = icon("list-ordered")
	icQuote      = icon("double-quotes-l")
	icZoom       = icon("zoom-in-line")
	icTag        = icon("price-tag-3-line")
	icSidebar    = icon("side-bar-line")
	icMic        = icon("mic-line")
	icMicOff     = icon("mic-off-line")
	icAlignLeft  = icon("align-left")
	icShare      = icon("share-forward-line")
	icLoader     = icon("loader-4-line")
	icStop       = icon("stop-fill")
	icInfo       = icon("information-line")
)
