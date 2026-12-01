package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openneno/neno_desktop/internal/neno"
	"github.com/openneno/neno_desktop/internal/voice"
)

// testApp 创建一个使用临时数据目录的 App, 不需要窗口。
func testApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	dir := t.TempDir()
	store, err := neno.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	seed := []neno.Draft{
		{Content: "<p>读完了《活着》, 很受触动 <strong>#读书/小说</strong></p><p>福贵的一生让人感慨。</p>", PureContent: "读完了《活着》, 很受触动 #读书/小说\n福贵的一生让人感慨。"},
		{Content: "<p>明天的计划 #工作</p><ul><li>写周报</li><li>和设计对需求 <a href=\"https://example.com\">文档</a></li></ul>", PureContent: "明天的计划 #工作\n写周报\n和设计对需求 文档"},
		{Content: "<p>今天天气很好, 出去走了走 #生活</p>", PureContent: "今天天气很好, 出去走了走 #生活"},
	}
	var first *neno.Note
	for _, d := range seed {
		n, err := store.Save("", d)
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = n
		}
		time.Sleep(1100 * time.Millisecond) // id 按秒递增, 保证顺序
	}
	if _, err := store.Save("", neno.Draft{Content: "<p>批注: 下次再读余华的其他书</p>", PureContent: "批注: 下次再读余华的其他书", ParentID: first.ID}); err != nil {
		t.Fatal(err)
	}
	store.TogglePin("#工作")
	cfg := loadConfig(dir)
	cfg.s.ThemeMode = "light"
	a := newApp(context.Background(), store, neno.NewEngine(store), cfg)
	a.isDark = func() bool { return false }
	var queue []func()
	a.post = func(fn func()) { queue = append(queue, fn) }
	a.watch()
	view := func(c *ui.Context) {
		for len(queue) > 0 {
			fn := queue[0]
			queue = queue[1:]
			fn()
		}
		a.view(c)
	}
	tt := ui.NewTester(view, 1180, 800)
	return a, tt
}

func snapshot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("NENO_SNAPSHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, tt.Image())
}

func TestNotesPage(t *testing.T) {
	a, tt := testApp(t)
	tt.Frame()
	for _, s := range []string{"全部笔记", "每日回顾", "随机漫步", "置顶", "笔记", "标签"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q", s)
		}
	}
	if !tt.HasText("1 条批注") {
		t.Error("annotation count missing")
	}
	snapshot(t, tt, "1-notes")

	// 写一条新笔记, Ctrl+Enter 发送
	before := a.store.Count()
	tt.Click("写点什么")
	tt.Frame()
	tt.Click("笔记内容")
	tt.Type("桌面端的第一条笔记 #测试")
	tt.Frame()
	snapshot(t, tt, "2-typing")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if got := a.store.Count(); got != before+1 {
		t.Fatalf("count = %d, want %d", got, before+1)
	}
	n := a.store.Notes()[0]
	if n.PureContent != "桌面端的第一条笔记 #测试" || len(n.Tags) != 1 || n.Tags[0] != "#测试" {
		t.Fatalf("saved note: %q %q", n.PureContent, n.Tags)
	}
	if !strings.Contains(n.Content, "<p>桌面端的第一条笔记 #测试</p>") {
		t.Fatalf("content: %s", n.Content)
	}
	tt.Frame()
	if !tt.HasText("测试") {
		t.Error("new tag not in sidebar")
	}
	snapshot(t, tt, "3-sent")

	// 点击标签筛选
	a.showTag("#工作")
	tt.Frame()
	if !tt.HasText("#工作 的笔记 · 1 条") {
		t.Errorf("filter banner missing: %q", tt.Texts())
	}
	snapshot(t, tt, "4-filter")
	a.clearFilter()

	// 批注面板
	a.openDetail(a.store.Notes()[len(a.store.Notes())-1].ID)
	tt.Frame()
	if !tt.HasText("笔记详情") {
		t.Error("detail missing")
	}
	snapshot(t, tt, "5-detail")
	a.detailOpen = false
	tt.Frame()
}

func TestOtherPages(t *testing.T) {
	a, tt := testApp(t)
	tt.Frame()
	tt.Click("每日回顾")
	tt.Frame()
	if !tt.HasText("今日回顾") {
		t.Error("daily missing")
	}
	snapshot(t, tt, "6-daily")
	tt.Click("随机漫步")
	tt.Frame()
	if !tt.HasText("再走一步") {
		t.Error("luck missing")
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	snapshot(t, tt, "7-luck")
	a.page = pageSettings
	tt.Frame()
	for _, s := range []string{"同步", "外观", "数据", "1. 生成 GitHub 访问 Token"} {
		if !tt.HasText(s) {
			t.Errorf("settings missing %q", s)
		}
	}
	snapshot(t, tt, "8-settings")

	a.cfg.s.ThemeColor = "violet"
	a.cfg.s.ThemeMode = "dark"
	a.page = pageNotes
	a.paletteKey = ""
	tt.Frame()
	snapshot(t, tt, "9-dark")
}

func TestEditAndDelete(t *testing.T) {
	a, tt := testApp(t)
	tt.Frame()
	n := a.store.Notes()[0]
	a.startEdit(n)
	tt.Frame()
	cp := a.editing[n.ID]
	cp.doc.InsertText(" 补充")
	cp.send()
	delete(a.editing, n.ID)
	tt.Frame()
	if got := a.store.Note(n.ID); got.UpdateAt == "" || !strings.Contains(got.PureContent, "补充") {
		t.Fatalf("edit not saved: %q", got.PureContent)
	}
	a.askDelete(n.ID)
	tt.Frame()
	snapshot(t, tt, "10-delete")
	tt.Click("删除")
	tt.Frame()
	// 卡片先淡出、收起, 动画结束后才删除
	if a.store.Note(n.ID) == nil {
		t.Fatal("deleted before the card faded out")
	}
	tt.Advance(time.Second)
	if a.store.Note(n.ID) != nil {
		t.Fatal("not deleted")
	}
}

func TestSeededRandomMatchesWeb(t *testing.T) {
	// 网页版 seededRandom("2024-11-30#0") 的前三个值(用 node 计算)
	r := seededRandom("2024-11-30#0")
	got := []float64{r(), r(), r()}
	want := jsSeeded(t, "2024-11-30#0")
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestTagMenuAfterPointerLeaves(t *testing.T) {
	a, tt := testApp(t)
	tt.Frame()
	// 打开 #生活 的菜单后把指针移开, 菜单中的项目仍然可以选择
	open := a.tagMenuOpen["#生活"]
	if open == nil {
		t.Fatal("menu button not built")
	}
	*open = true
	tt.Frame()
	tt.Move(900, 780)
	tt.Frame()
	if !*open {
		t.Fatal("menu closed when the pointer left the row")
	}
	tt.ChooseMenuItem("置顶")
	tt.Frame()
	if !a.store.TagSettings().IsPinned("#生活") {
		t.Fatalf("pin not applied; menu: %v", tt.Menu())
	}
}

func TestSidebarAndTitleBar(t *testing.T) {
	a, tt := testApp(t)
	tt.Frame()
	if !tt.HasText("最小化") && drawsWindowButtons() {
		// 窗口按钮只有名字(没有文字), 用无障碍名称检查
		if _, ok := tt.AccessByRole(ui.RoleButton, "最小化"); !ok {
			t.Error("window buttons missing")
		}
	}
	a.setSidebarHidden(true)
	tt.Frame()
	if tt.HasText("每日回顾") {
		t.Error("sidebar still shown")
	}
	snapshot(t, tt, "11-sidebar-hidden")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Frame()
	if !tt.HasText("每日回顾") {
		t.Error("Ctrl+Backslash did not show the sidebar")
	}
}

func TestShareCard(t *testing.T) {
	a, tt := testApp(t)
	tt.Frame()
	n := a.store.Notes()[len(a.store.Notes())-1]
	for _, tpl := range []string{"paper", "aurora", "night"} {
		a.cfg.s.ShareTemplate = tpl
		a.openShare(n.ID)
		tt.Frame()
		tt.Frame()
		if !tt.HasText("保存图片") {
			t.Fatal("share dialog missing")
		}
		snapshot(t, tt, "12-share-"+tpl)
		data, err := a.renderShare(n, tpl)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(strings.NewReader(string(data)))
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != shareWidth*3 || b.Dy() < 600 {
			t.Fatalf("card image %v", b)
		}
		if dir := os.Getenv("NENO_SNAPSHOTS"); dir != "" {
			os.WriteFile(filepath.Join(dir, "13-card-"+tpl+".png"), data, 0o644)
		}
	}
}

func TestSearchHighlightAndMarkdownMode(t *testing.T) {
	a, tt := testApp(t)
	a.search = "天气"
	tt.Frame()
	snapshot(t, tt, "14-highlight")
	if got := highlightMarkdown("今天天气 `天气` [天气](https://a/天气)", "天气"); got != "今天<mark>天气</mark> `天气` [<mark>天气</mark>](https://a/天气)" {
		t.Fatal(got)
	}
	a.search = ""
	cp := a.composer
	cp.toggleMarkdown()
	cp.mdText = "**粗体** 和 #标签\n- 一\n- 二"
	tt.Frame()
	snapshot(t, tt, "15-markdown")
	if !cp.send() {
		t.Fatal("send failed: " + cp.err)
	}
	n := a.store.Notes()[0]
	if !strings.Contains(n.Content, "<b>粗体</b>") || !strings.Contains(n.Content, "<ul>") || n.Tags[0] != "#标签" {
		t.Fatalf("markdown note: %s %q", n.Content, n.Tags)
	}
}

func TestVoiceClips(t *testing.T) {
	a, tt := testApp(t)
	wav := voice.Silence(3 * time.Second)
	au, err := a.store.AddAudio(wav, "wav", 3*time.Second, "这是一段识别出来的文字")
	if err != nil {
		t.Fatal(err)
	}
	n, _ := a.store.Save("", neno.Draft{Content: "<p>语音笔记</p>", PureContent: "语音笔记", Audios: []neno.Audio{au}})
	tt.Frame()
	tt.Advance(time.Second) // 新笔记撑开位置并淡入
	if !tt.HasText("0:03") {
		t.Error("clip duration missing")
	}
	tt.Click("展开原文")
	tt.Frame()
	if !tt.HasText("这是一段识别出来的文字") {
		t.Error("transcript not shown")
	}
	// 编辑器中的语音条: 没有 API Key 时保留录音并提示
	cp := a.composer
	cp.clips = append(cp.clips, &clipItem{uid: "rec-x", data: wav, audio: neno.Audio{SuffixName: "wav", DurationMS: 3000}})
	a.asrKeyCache = new(string)
	cp.transcribe(cp.clips[0], 0)
	tt.Frame()
	snapshot(t, tt, "16-voice")
	if cp.clips[0].status != "error" || !strings.Contains(cp.clips[0].err, "API Key") {
		t.Fatalf("status %q %q", cp.clips[0].status, cp.clips[0].err)
	}
	if !cp.send() {
		t.Fatal("send failed: " + cp.err)
	}
	saved := a.store.Notes()[0]
	if len(saved.Audios) != 1 || saved.Audios[0].Key == "" || saved.Audios[0].DurationMS != 3000 {
		t.Fatalf("audio not saved: %+v", saved.Audios)
	}
	_ = n
}

func testPNG(t *testing.T, c color.RGBA, w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{c.R, c.G, uint8(int(c.B) * y / h), 255})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

func TestImageViewer(t *testing.T) {
	a, tt := testApp(t)
	var imgs []neno.Image
	for i, c := range []color.RGBA{{220, 80, 60, 255}, {60, 160, 220, 255}, {90, 200, 120, 255}} {
		img, err := a.store.AddImage(testPNG(t, c, 800+i*200, 600), "png")
		if err != nil {
			t.Fatal(err)
		}
		imgs = append(imgs, img)
	}
	a.store.Save("", neno.Draft{Content: "<p>三张图片</p>", PureContent: "三张图片", Images: imgs})
	tt.Frame()
	tt.Advance(200 * time.Millisecond) // 后台读取缩略图
	tt.Frame()
	tt.Click("查看图片")
	// 等后台加载完大图
	for i := 0; i < 100 && (a.views[imgs[0].Key] == nil || a.views[imgs[0].Key].bmp == nil); i++ {
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
	tt.Advance(300 * time.Millisecond)
	if !a.viewer.open || a.viewer.index != 0 || len(a.viewer.items) != 3 {
		t.Fatalf("viewer %+v", a.viewer)
	}
	if !tt.HasText("1 / 3") {
		t.Error("counter missing")
	}
	snapshot(t, tt, "17-viewer")
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if a.viewer.index != 1 || !tt.HasText("2 / 3") {
		t.Fatalf("right key: %d", a.viewer.index)
	}
	tt.Click("下一张 (→)")
	tt.Frame()
	if a.viewer.index != 2 {
		t.Fatalf("next button: %d", a.viewer.index)
	}
	tt.Key(0, ui.KeyRight) // 最后一张不再前进
	tt.Frame()
	if a.viewer.index != 2 {
		t.Fatal("went past the last image")
	}
	tt.Click("第 1 张")
	tt.Frame()
	if a.viewer.index != 0 {
		t.Fatalf("thumbnail: %d", a.viewer.index)
	}
	tt.Advance(300 * time.Millisecond)
	snapshot(t, tt, "18-viewer-first")
	// 点击图片不关闭, 点击空白处关闭
	tt.ClickAt(590, 380)
	tt.Frame()
	if !a.viewer.open {
		t.Fatal("clicking the image closed the viewer")
	}
	tt.ClickAt(30, 60)
	tt.Frame()
	if a.viewer.open {
		t.Fatal("clicking outside did not close the viewer")
	}
}

func TestSyncStatusOnlyWhilePulling(t *testing.T) {
	a, tt := testApp(t)
	a.engine.SetConfig(neno.GitHubConfig{AccessToken: "x", GithubName: "me", RepoName: "notes"})
	// 检查更新、推送本机修改时不显示
	a.status = neno.SyncStatus{Syncing: true}
	tt.Frame()
	if tt.HasText("正在同步") || tt.HasText("已同步") {
		t.Error("status shown while only checking")
	}
	a.status = neno.SyncStatus{Syncing: true, Total: 2, Done: 1}
	tt.Frame()
	if tt.HasText("正在同步新内容 1/2") {
		t.Error("status shown while pushing")
	}
	// 拉取新内容时显示
	a.status = neno.SyncStatus{Syncing: true, Total: 5, Done: 2, Pulling: true}
	tt.Frame()
	if !tt.HasText("正在同步新内容 2/5") {
		t.Error("pull progress missing")
	}
	a.status = neno.SyncStatus{LastSyncAt: time.Now()}
	tt.Frame()
	if tt.HasText("已同步") {
		t.Error("idle status shown")
	}
}

func TestMinimumWidth(t *testing.T) {
	a, tt := testApp(t)
	tt.SetSize(minWindowWidth, 760)
	tt.Frame()
	if !a.narrow || a.sidebarInline() {
		t.Fatal("sidebar should collapse at the minimum width")
	}
	// 编辑器工具栏的发送按钮完整显示在窗口内
	a.composerOpen = true
	tt.Frame()
	send, ok := tt.Find("发送")
	if !ok {
		t.Fatal("send button missing")
	}
	if right := send.X + send.W; right > minWindowWidth-a.padX {
		t.Fatalf("toolbar overflows: send ends at %.0f", right)
	}
	snapshot(t, tt, "19-min-width")
	// 侧栏作为抽屉打开, 选择页面后关闭
	tt.Click(`显示侧栏 (Ctrl+\)`)
	tt.Frame()
	tt.Advance(time.Second) // 抽屉滑出
	if !a.drawerOpen || !tt.HasText("每日回顾") {
		t.Fatal("drawer did not open")
	}
	snapshot(t, tt, "20-drawer")
	tt.Click("每日回顾")
	tt.Frame()
	if a.drawerOpen || a.page != pageDaily {
		t.Fatalf("drawer %v page %v", a.drawerOpen, a.page)
	}
	a.page = pageSettings
	tt.Frame()
	snapshot(t, tt, "21-settings-narrow")
	// 窗口变宽后侧栏回到左边
	tt.SetSize(1180, 760)
	tt.Frame()
	if !a.sidebarInline() {
		t.Fatal("sidebar not back inline")
	}
}
