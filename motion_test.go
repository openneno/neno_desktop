package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openneno/neno_desktop/internal/neno"
)

// TestMotion 检查各处的过渡真的在动: 动画中途的画面和结束时不同, 结束后回到最终的样子。
// 设置 NENO_SNAPSHOTS 时保存中途的截图。
func TestMotion(t *testing.T) {
	a, tt := testApp(t)
	tt.SetSize(1560, 860)
	tt.Frame()
	tt.Advance(time.Second)

	// moving 推进 mid 后截一张, 再推进到结束, 检查两张不同
	moving := func(name string, mid time.Duration) {
		t.Helper()
		tt.Frame()
		tt.Advance(mid)
		snapshot(t, tt, "m-"+name)
		midPix := append([]byte(nil), tt.Image().Pix...)
		tt.Advance(time.Second)
		if bytes.Equal(midPix, tt.Image().Pix) {
			t.Errorf("%s: nothing moved", name)
		}
	}

	// 新笔记撑开位置并淡入
	n, err := a.store.Save("", neno.Draft{Content: "<p>刚写好的一条笔记</p>", PureContent: "刚写好的一条笔记"})
	if err != nil {
		t.Fatal(err)
	}
	moving("new-note", 90*time.Millisecond)

	// 展开编辑器
	a.openComposer()
	moving("composer-open", 70*time.Millisecond)
	a.composerOpen = false
	a.blurAll = true
	tt.Frame()
	tt.Advance(time.Second)

	// 右侧面板滑进来
	a.openDetail(n.ID)
	moving("detail-panel", 110*time.Millisecond)
	a.detailOpen = false
	moving("detail-panel-close", 80*time.Millisecond)

	// 删除: 先淡出、收起, 再删除
	a.removeNote(n.ID)
	tt.Frame()
	tt.Advance(120 * time.Millisecond)
	snapshot(t, tt, "m-delete")
	if a.store.Note(n.ID) == nil {
		t.Fatal("deleted before the animation finished")
	}
	tt.Advance(time.Second)
	if a.store.Note(n.ID) != nil {
		t.Fatal("not deleted after the animation")
	}

	// 对话框
	a.askDelete(a.store.Notes()[0].ID)
	moving("dialog", 60*time.Millisecond)
	a.confirmDelete = false
	tt.Frame()
	tt.Advance(time.Second)

	// 切换页面
	a.page = pageSettings
	moving("page", 60*time.Millisecond)
	a.page = pageNotes

	// 收起侧边栏
	tt.Frame()
	tt.Advance(time.Second)
	a.toggleSidebar()
	moving("sidebar", 120*time.Millisecond)
	a.toggleSidebar()
	tt.Frame()
	tt.Advance(time.Second)
	snapshot(t, tt, "m-end")
	// 动画都结束后不再要求画新的帧(不空转 CPU)
	if tt.FramePending() {
		t.Error("frames keep coming after every animation ended")
	}
}

// TestReduceMotion: 系统要求减少动画时, 删除照样完成, 界面不空转。
func TestReduceMotion(t *testing.T) {
	a, tt := testApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	n := a.store.Notes()[0]
	a.removeNote(n.ID)
	tt.Frame()
	tt.Advance(time.Second)
	if a.store.Note(n.ID) != nil {
		t.Fatal("not deleted with reduced motion")
	}
	if tt.FramePending() {
		t.Error("frames keep coming with reduced motion")
	}
}
