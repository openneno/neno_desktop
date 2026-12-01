package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// 动效: 短、轻, 只用来交代东西从哪来、到哪去。
// 系统要求减少动画时(Preferences.ReduceMotion), 界面库让位置和大小直接到位, 只保留淡入淡出和颜色渐变。

const (
	motionFast = 120 * time.Millisecond // 悬停、颜色
	motionBase = 200 * time.Millisecond // 出现、消失、展开
	motionSlow = 260 * time.Millisecond // 面板、删除
)

var (
	// glide 是列表行、面板挪到新位置的弹簧: 不回弹, 比默认的快一些
	glide = ui.Animation{Spring: ui.SpringOptions{Duration: 380 * time.Millisecond}}

	// hoverFade: 悬停、选中时背景、边框、阴影渐变过去, 不跳变
	hoverFade = ui.ElementTransition{Duration: motionFast, Colors: true, Shadows: true}

	// noteEnter: 新笔记撑开自己的位置并淡入
	noteEnter = ui.ElementTransition{Duration: motionSlow, Enter: &ui.Motion{Collapse: true, Opacity: 0}}

	// pageEnter: 切换页面、切换详情中的笔记时, 新内容轻轻上浮淡入
	pageEnter = ui.ElementTransition{Duration: motionBase, Enter: &ui.Motion{Y: 6, Opacity: 0}}

	// popIn: 编辑器等就地出现的内容淡入
	popIn = ui.ElementTransition{Duration: motionBase, Enter: &ui.Motion{Y: -4, Opacity: 0}}
)

// fadeTo 让元素的不透明度平滑变到 target(悬停时出现的按钮)。减少动画时也照常淡入淡出。
func fadeTo(e ui.Element, key string, target float32) ui.Element {
	return e.Opacity(e.AnimateTo(key, target, ui.Animation{Duration: motionFast, NonMotion: true}))
}

// pressScale 让可点击的元素按下时轻轻缩小, 松开时弹回。
func pressScale(e ui.Element) ui.Element {
	s := float32(1)
	if e.Pressed() {
		s = 0.92
	}
	return e.AnimatePose(ui.Pose{Scale: s}, ui.Snappy)
}

// ---------- 删除笔记: 先淡出、收起, 再删除 ----------

// leavingNote 是正在删除的笔记。
type leavingNote struct {
	since   int  // 开始删除的那一帧
	started bool // 淡出已经开始
	seen    int  // 最近一次显示它的帧
	done    bool // 淡出结束
}

// removeNote 删除笔记: 显示着的卡片先淡出、收起, 动画结束后才真正删除。
func (a *App) removeNote(id string) {
	if a.leaving[id] == nil {
		a.leaving[id] = &leavingNote{since: a.frame}
	}
}

// heightGlide 是高度跟着内容变化时的过渡。
var heightGlide = ui.Animation{Duration: motionBase, Ease: ui.EaseOut}

// smoothHeight 在一个高度跟着内容平滑变化的盒子里构建 fn(展开编辑器、进入编辑、展开全文)。
// 做法和 ui.Collapsible 一样: 用内容上一帧的高度做目标, 过渡时裁掉多出的部分。
// 列表的行不能用 Transition 的 Height 过渡, 所以自己来。
func smoothHeight(c *ui.Context, fn func()) {
	noteBox(c, nil, fn)
}

// noteBox 和 smoothHeight 一样, 另外在笔记删除时(l 不为 nil)淡出并收起高度。
func noteBox(c *ui.Context, l *leavingNote, fn func()) {
	clip := ui.Column(c).Shrink(0)
	var inner ui.Element
	clip.Children(func() {
		inner = ui.Column(c).Shrink(0)
		inner.Children(fn)
	})
	h := inner.LayoutBounds().H
	if h <= 0 {
		return // 第一次显示, 还没有高度: 直接显示
	}
	cur := clip.AnimateTo("h", h, heightGlide)
	// 删除: 淡出的同时收起
	keep := float32(1)
	if l != nil {
		keep = 0
		if !l.started {
			clip.Jump("leave", 1)
			clip.Jump("fade", 1)
			l.started = true
		}
	}
	shown := clip.AnimateTo("leave", keep, ui.Animation{Duration: motionSlow, Ease: ui.EaseInOut})
	fade := clip.AnimateTo("fade", keep, ui.Animation{Duration: motionBase, NonMotion: true})
	if cur != h || shown < 1 {
		clip.ClipY().Height(cur * shown)
	}
	if fade < 1 {
		clip.Opacity(fade)
	}
	if l != nil && shown <= 0.001 && fade <= 0.001 {
		l.done = true
	}
	// 内容的高度变了: 再画一帧, 从这一帧的高度过渡到新的高度
	inner.Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.H != h {
			c.Invalidate()
		}
	})
}

// noteBox 为笔记 id 构建 fn, 记下它还显示着。
func (a *App) noteBox(c *ui.Context, id string, fn func()) {
	l := a.leaving[id]
	if l != nil {
		l.seen = a.frame
	}
	noteBox(c, l, fn)
}

// isFresh 返回笔记是否刚刚写好(新出现时撑开位置并淡入)。
func isFresh(created time.Time) bool { return time.Since(created) < 3*time.Second }

// finishLeaving 在每帧最后删除淡出结束的笔记, 以及已经不显示的(没有动画可等)。
func (a *App) finishLeaving(c *ui.Context) {
	for id, l := range a.leaving {
		hidden := l.seen < a.frame && a.frame > l.since+1
		if l.done || hidden {
			delete(a.leaving, id)
			a.store.Delete(id)
			continue
		}
		c.Invalidate()
	}
}

// ---------- 对话框 ----------

var (
	// backdropFade: 对话框背后的遮罩淡入淡出
	backdropFade = ui.ElementTransition{Duration: motionBase, Enter: &ui.Motion{Opacity: 0}, Exit: &ui.Motion{Opacity: 0}, ExitDuration: motionFast + 30*time.Millisecond}
	// dialogPop: 对话框轻微放大淡入, 关闭时缩小淡出
	dialogPop = ui.ElementTransition{Animation: &ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.12}},
		Enter: &ui.Motion{Scale: 0.95, Y: 8, Opacity: 0}, Exit: &ui.Motion{Scale: 0.97, Opacity: 0},
		ExitDuration: motionFast + 30*time.Millisecond}
)

// modal 和 ui.Modal 的样子一样, 打开、关闭时有过渡。面板的边距和内边距见 dialogInset。
func (a *App) modal(c *ui.Context, open *bool, fn func()) {
	w, h := c.Size()
	ui.DialogBase(c, open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.4)).Transition(backdropFade)
		panel.Padding(20).Gap(12).Radius(10).Background(a.pal.canvas).MaxWidth(w-40).MaxHeight(h-40).
			Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, 0.3)).Transition(dialogPop)
		fn()
	})
}

// ---------- 面板和侧边栏 ----------

var (
	// panelSlide: 右侧详情面板宽度从 0 撑开并淡入, 旁边的列表同时变窄
	// (退出的面板不再占位置, 由旁边的内容用 widthGlide 平滑变宽)
	panelSlide = ui.ElementTransition{Animation: &glide, Width: true,
		Enter: &ui.Motion{Collapse: true, Opacity: 0}, Exit: &ui.Motion{X: 32, Opacity: 0}, ExitDuration: motionBase}
	// sidebarSlide: 侧边栏收起、展开
	sidebarSlide = ui.ElementTransition{Animation: &glide, Width: true,
		Enter: &ui.Motion{Collapse: true}, Exit: &ui.Motion{X: -40, Opacity: 0}, ExitDuration: motionBase}
	// widthGlide: 旁边的面板、侧边栏出现或消失时, 内容区的宽度跟着平滑变化(拖动窗口大小时不动画)
	widthGlide = ui.ElementTransition{Animation: &glide, Width: true}
	// drawerSlide: 窄窗口的侧边栏抽屉从左边滑出
	drawerSlide = ui.ElementTransition{Duration: motionSlow,
		Enter: &ui.Motion{XPercent: -100}, Exit: &ui.Motion{XPercent: -100}, ExitDuration: motionBase}
)
