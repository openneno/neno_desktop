package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openneno/neno_desktop/internal/neno"
)

func TestTimelineKeyboardAndDetailPanel(t *testing.T) {
	a, tt := testApp(t)
	tt.SetSize(1500, 860)
	tt.Frame()
	if !tt.HasText("今天") {
		t.Fatal("day header missing")
	}
	notes := a.store.Notes()
	// ↓ 选中第一条, J 下一条
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.selected != notes[0].ID {
		t.Fatalf("selected %q, want first", a.selected)
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if a.selected != notes[1].ID {
		t.Fatal("J did not move down")
	}
	// R 在右侧面板中批注, 不是对话框
	tt.Key(0, ui.KeyR)
	tt.Frame()
	if !a.detailOpen || !a.detailInline() || a.detailID != notes[1].ID {
		t.Fatalf("detail open=%v inline=%v id=%q", a.detailOpen, a.detailInline(), a.detailID)
	}
	snapshot(t, tt, "22-detail-panel")
	// 面板打开时, 选择跟着移动
	a.blurAll = true
	tt.Frame()
	tt.Key(0, ui.KeyK)
	tt.Frame()
	if a.detailID != notes[0].ID {
		t.Fatalf("panel did not follow selection: %q", a.detailID)
	}
	// Esc 关闭面板, 再按取消选择
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.detailOpen {
		t.Fatal("Esc did not close the panel")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.selected != "" {
		t.Fatal("Esc did not clear the selection")
	}
	// Enter 编辑
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.editing[notes[0].ID] == nil {
		t.Fatal("Enter did not start editing")
	}
	// 窄窗口时用对话框
	tt.SetSize(900, 760)
	a.openDetail(notes[0].ID)
	tt.Frame()
	if a.detailInline() || !tt.HasText("笔记详情") {
		t.Fatal("narrow window should use the dialog")
	}
	// 窗口比对话框还窄时, 内容不能伸到面板外面
	tt.SetSize(600, 760)
	tt.Frame()
	r, ok := tt.Find("笔记详情")
	if !ok {
		t.Fatal("dialog title not found")
	}
	if right := r.X + r.W; right > 600-40 {
		t.Fatalf("dialog content overflows the panel: title row ends at %v", right)
	}
	snapshot(t, tt, "23-detail-dialog-narrow")
	// 窗口最窄时, 编辑器工具栏的按钮也不能伸到面板外面
	tt.SetSize(minWindowWidth, 760)
	tt.Frame()
	send, ok := tt.Find("发送")
	if !ok {
		t.Fatal("send button not found")
	}
	if right := send.X + send.W; right > minWindowWidth-40 {
		t.Fatalf("toolbar overflows the dialog at the minimum width: send button ends at %v", right)
	}
	snapshot(t, tt, "24-detail-dialog-min")
}

func TestCollapsedComposerAndN(t *testing.T) {
	a, tt := testApp(t)
	tt.Frame()
	if !tt.HasText("写点什么…") || a.composerOpen {
		t.Fatal("composer should start collapsed")
	}
	tt.Key(0, ui.KeyN)
	tt.Frame()
	tt.Frame()
	if !a.composerOpen {
		t.Fatal("N did not open the composer")
	}
	tt.Type("按 N 写的")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if a.store.Notes()[0].PureContent != "按 N 写的" {
		t.Fatalf("got %q", a.store.Notes()[0].PureContent)
	}
	// 空的编辑器按 Esc 收起
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.composerOpen {
		t.Fatal("Esc did not collapse the empty composer")
	}
}

func TestCommandPalette(t *testing.T) {
	a, tt := testApp(t)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !a.palette.open || !tt.HasText("新建笔记") {
		t.Fatal("palette did not open")
	}
	tt.Type("回顾")
	tt.Frame()
	snapshot(t, tt, "23-palette")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.palette.open || a.page != pageDaily {
		t.Fatalf("palette open=%v page=%v", a.palette.open, a.page)
	}
	// 标签
	a.openPalette()
	tt.Frame()
	tt.Type("生活")
	tt.Frame()
	items := a.paletteItems()
	var kinds []string
	for _, it := range items {
		kinds = append(kinds, it.kind+":"+it.label)
	}
	if !strings.Contains(strings.Join(kinds, ","), "标签:#生活") || !strings.Contains(strings.Join(kinds, ","), "笔记:") {
		t.Fatalf("items %v", kinds)
	}
	// ↓ 移到第二项(笔记), Enter 跳到这条笔记
	for i, it := range items {
		if it.kind == "笔记" {
			a.palette.index = i
		}
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.page != pageNotes || a.selected == "" {
		t.Fatalf("note not revealed: page=%v selected=%q", a.page, a.selected)
	}
}

func TestCaptureWindowView(t *testing.T) {
	a, _ := testApp(t)
	a.showCapture() // 没有窗口时只准备编辑器
	a.capture.focus = true
	tt := ui.NewTester(a.captureView, captureWidth, captureHeight)
	tt.Frame()
	if !tt.HasText("快速记录") {
		t.Fatal("capture view missing")
	}
	tt.Type("小窗里记下的")
	tt.Frame()
	snapshot(t, tt, "24-capture")
	// 深色主题和空白状态
	a.cfg.s.ThemeMode, a.cfg.s.ThemeColor = "dark", "orange"
	a.paletteKey = ""
	tt.Frame()
	snapshot(t, tt, "24-capture-dark")
	a.cfg.s.ThemeMode, a.cfg.s.ThemeColor = "light", "green"
	a.paletteKey = ""
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if a.store.Notes()[0].PureContent != "小窗里记下的" || !a.capture.saved {
		t.Fatalf("capture not saved: %q", a.store.Notes()[0].PureContent)
	}
}

func TestUnsyncedBadgeAndSidebar(t *testing.T) {
	a, tt := testApp(t)
	// 多一些标签, 出现过滤框
	for i := 0; i < 10; i++ {
		tag := fmt.Sprintf("#标签%d", i)
		a.store.Save("", neno.Draft{Content: "<p>" + tag + "</p>", PureContent: tag})
	}
	a.engine.SetConfig(neno.GitHubConfig{AccessToken: "x", GithubName: "me", RepoName: "notes"})
	a.status = neno.SyncStatus{Error: "网络连接失败, 请检查网络后重试"}
	tt.Frame()
	if !tt.HasText(fmt.Sprintf("%d 处修改未同步", a.store.DirtyCount())) {
		t.Error("unsynced badge missing")
	}
	a.status = neno.SyncStatus{}
	tt.Frame()
	if strings.Contains(strings.Join(tt.Texts(), ""), "处修改未同步") {
		t.Error("badge shown without a sync error")
	}
	// 过滤标签
	a.tagFilter = "标签1"
	tt.Frame()
	_, has1 := tt.AccessByRole(ui.RoleButton, "#标签1")
	_, has2 := tt.AccessByRole(ui.RoleButton, "#标签2")
	if !has1 || has2 {
		t.Error("tag filter did not filter")
	}
	// 收起热力图
	tt.Click("收起热力图")
	tt.Frame()
	if !a.cfg.s.HeatmapHidden {
		t.Error("heatmap not hidden")
	}
	snapshot(t, tt, "25-sidebar")
}

func TestReminderAndDesktopSettings(t *testing.T) {
	a, tt := testApp(t)
	var sent []string
	a.notify = func(id, title, body string, onClick func()) { sent = append(sent, title) }
	tt.Frame()
	a.cfg.s.ReminderEnabled = true
	a.cfg.s.ReminderTime = "00:00"
	a.checkReminder()
	a.checkReminder() // 一天只提醒一次
	if len(sent) != 1 || sent[0] != "每日回顾" {
		t.Fatalf("reminders %v", sent)
	}
	if a.cfg.s.LastReminder != time.Now().Format("2006-01-02") {
		t.Fatal("last reminder not recorded")
	}
	// 第一次关闭到托盘时提示一次
	a.trayNotice()
	a.trayNotice()
	if len(sent) != 2 {
		t.Fatalf("tray notice %v", sent)
	}
	// 设置页
	a.setOpenAtLogin = func(on bool) error {
		if on {
			return nil
		}
		return errors.New("x")
	}
	a.page = pageSettings
	tt.Frame()
	for _, s := range []string{"关闭窗口时", "开机时启动(在托盘中运行)", "每日回顾提醒", "Ctrl+K"} {
		if !tt.HasText(s) {
			t.Errorf("settings missing %q", s)
		}
	}
	snapshot(t, tt, "26-desktop-settings")
}

func TestDayTitle(t *testing.T) {
	now := time.Now()
	if got, _ := dayTitle(now.Format("2006-01-02")); got != "今天" {
		t.Fatal(got)
	}
	if got, _ := dayTitle(now.AddDate(0, 0, -1).Format("2006-01-02")); got != "昨天" {
		t.Fatal(got)
	}
	if got, _ := dayTitle("2020-03-05"); got != "2020年3月5日" {
		t.Fatal(got)
	}
}
