package main

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/openneno/neno_desktop/internal/neno"
)

type page int

const (
	pageNotes page = iota
	pageDaily
	pageLuck
	pageSettings
)

// App 是界面的全部状态, 只在主线程读写。数据的变化(本机操作或同步)通过
// Window.Update 回到主线程, 增加 version, 视图据此重新读取。
type App struct {
	win    *mygo.Window
	store  *neno.Store
	engine *neno.Engine
	cfg    *configStore
	ctx    context.Context

	// 从 store 读取的数据, version 变化时刷新
	version, loaded uint64
	notes           []*neno.Note
	allTags         []string
	tagSettings     neno.TagSettings
	counts          map[string]int
	firstDate       string
	status          neno.SyncStatus

	page          page
	sidebarHidden bool
	// 窗口太窄放不下侧栏时, 侧栏自动收起, 点击按钮后作为抽屉浮在内容上
	narrow     bool
	drawerOpen bool
	padX       float32 // 页面左右的留白

	// 笔记页
	search     string
	filterTag  string
	filterDate string
	composer   *composer
	editing    map[string]*composer // 正在原地编辑的笔记
	expanded   map[string]bool
	list       ui.ListState
	results    []*neno.Note // 当前列表显示的笔记
	resultsKey string
	rows       []listRow // 按天分组后的列表行
	rowsKey    string
	selected   string // 用键盘或点击选中的笔记
	contentW   float32
	// 编辑器平时收起, 点击或按 N 展开
	composerOpen  bool
	focusComposer bool
	blurAll       bool
	detailFocus   bool
	cardMenuOpen  map[string]*bool

	// 批注面板
	detailOpen bool
	detailID   string
	detailComp *composer

	// 查看图片
	viewer viewerState

	// 删除确认
	confirmDelete bool
	deleteID      string
	// 正在删除的笔记: 先淡出、收起, 动画结束后再从数据中删除
	leaving map[string]*leavingNote
	frame   int // 第几帧, 用来判断正在删除的笔记是否还显示着

	// 侧边栏的标签
	tagsOpen    map[string]bool
	tagFilter   string
	tagMenuOpen map[string]*bool
	renaming    string
	renameText  string
	renameOpen  bool
	iconTag     string
	iconText    string
	iconOpen    bool

	share   shareState
	palette paletteState
	capture captureState
	// 拖动文字到窗口上
	dropHint bool
	// 由 main 设置的桌面操作, 测试中为空操作
	showMain       func()
	notify         func(id, title, body string, onClick func())
	quitting       func() bool
	openAtLogin    bool
	setOpenAtLogin func(bool) error
	update         updateState
	// appVersion 是 mygo.json 中的版本, 开发时为空
	appVersion         string
	pendingUpdateToast string
	// quitForUpdate 退出程序以完成更新(由 main 设置)
	quitForUpdate func()
	daily         dailyState
	luck          luckState
	setup         syncSetup
	sets          settingsState

	// post 在主线程运行 fn 并刷新界面(Window.Update); 测试中替换为直接运行。
	post func(fn func())
	// isDark 返回系统当前是否为深色(跟随系统时使用); 测试中替换。
	isDark func() bool

	focusSearch  bool
	pendingToast string
	bitmapRetry  time.Time
	playing      *audioPlayer
	clipUIs      map[string]*clipUI
	clipSeq      int
	asrKeyCache  *string
	svc          ui.Services

	md         markdown.Options
	mdCache    map[string]mdEntry
	bitmaps    map[string]*bitmapEntry // 缩略图
	views      map[string]*bitmapEntry // 查看大图用的图片, 只保留几张
	catBitmap  *ui.Bitmap
	paletteKey string
	pal        palette
}

type mdEntry struct {
	key string
	md  string
}

func newApp(ctx context.Context, store *neno.Store, engine *neno.Engine, cfg *configStore) *App {
	a := &App{
		ctx: ctx, store: store, engine: engine, cfg: cfg,
		editing:      map[string]*composer{},
		expanded:     map[string]bool{},
		tagsOpen:     map[string]bool{},
		tagMenuOpen:  map[string]*bool{},
		cardMenuOpen: map[string]*bool{},
		clipUIs:      map[string]*clipUI{},
		mdCache:      map[string]mdEntry{},
		bitmaps:      map[string]*bitmapEntry{},
		views:        map[string]*bitmapEntry{},
		leaving:      map[string]*leavingNote{},
		version:      1,
	}
	a.isDark = mygo.Theme.IsDark
	a.sidebarHidden = cfg.s.SidebarHidden
	a.quitForUpdate = func() {}
	a.showMain = func() {}
	a.notify = systemNotify
	a.quitting = func() bool { return false }
	a.setOpenAtLogin = func(bool) error { return nil }
	a.composer = newComposer(a, "", "")
	a.md.OnLink = a.openLink
	a.catBitmap, _ = ui.DecodeBitmap(catPNG)
	// 列表的行: 编辑器、每天的标题和笔记、底部提示
	a.list.Key = func(i int) any {
		if i < len(a.rows) {
			return a.rows[i].key()
		}
		return i
	}
	return a
}

// attach 在窗口创建后连接数据变化的通知。
func (a *App) attach(win *mygo.Window) {
	a.win = win
	a.post = win.Update
	a.watch()
	a.engine.OnStatus(func(s neno.SyncStatus) {
		a.post(func() { a.status = s })
	})
	win.OnFocus(func() { a.engine.SetForeground(true) })
	win.OnBlur(func() { a.engine.SetForeground(false) })
}

// watch 监听数据变化。
func (a *App) watch() {
	a.store.OnChange(func(c neno.Change) {
		a.post(func() {
			a.version++
			if c.Type == neno.ChangeDelete && c.Note != nil {
				delete(a.editing, c.Note.ID)
				if a.detailID == c.Note.ID {
					a.detailOpen = false
				}
			}
		})
	})
}

// refresh 在数据变化后重新读取。
func (a *App) refresh() {
	if a.loaded == a.version {
		return
	}
	a.loaded = a.version
	a.notes = a.store.Notes()
	a.allTags = a.store.AllTags()
	a.tagSettings = a.store.TagSettings()
	a.counts = a.store.CountByDate()
	a.firstDate = ""
	for d := range a.counts {
		if a.firstDate == "" || d < a.firstDate {
			a.firstDate = d
		}
	}
	a.resultsKey = ""
	a.rows = nil
}

// query 返回笔记页当前的筛选条件。
func (a *App) query() neno.Query {
	return neno.Query{Keyword: a.search, Date: a.filterDate, Tag: a.filterTag}
}

// visibleNotes 返回笔记页显示的笔记。
func (a *App) visibleNotes() []*neno.Note {
	q := a.query()
	key := q.Keyword + "\x00" + q.Date + "\x00" + q.Tag
	if a.resultsKey == key && a.results != nil {
		return a.results
	}
	a.resultsKey = key
	if q.Empty() {
		a.results = a.notes
	} else {
		a.results = nil
		for _, n := range a.notes {
			if q.Match(n) {
				a.results = append(a.results, n)
			}
		}
		if a.results == nil {
			a.results = []*neno.Note{}
		}
	}
	return a.results
}

func (a *App) dayCount() int {
	if a.firstDate == "" {
		return 0
	}
	first, err := time.ParseInLocation("2006-01-02", a.firstDate, time.Local)
	if err != nil {
		return 0
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	return int(today.Sub(first).Hours() / 24)
}

// markdownOf 返回笔记展示用的 Markdown, 按内容缓存。
func (a *App) markdownOf(n *neno.Note) string {
	key := n.CreatedAt + "|" + n.UpdateAt + "|" + strings.Join(n.Tags, ",") + "|" + n.Content
	if e, ok := a.mdCache[n.ID]; ok && e.key == key {
		return e.md
	}
	md := noteMarkdown(n)
	a.mdCache[n.ID] = mdEntry{key, md}
	return md
}

// openLink 处理笔记中链接的点击: #标签 筛选笔记, 网址在浏览器中打开。
func (a *App) openLink(link string) {
	if tag, ok := tagFromLink(link); ok {
		a.showTag(tag)
		return
	}
	if ui.SafeToOpen(link) {
		go mygo.Shell.OpenExternal(link)
	}
}

func (a *App) showTag(tag string) {
	a.page = pageNotes
	a.filterTag = tag
	a.filterDate = ""
	a.search = ""
	a.detailOpen = false
	a.list.ScrollTo(0, ui.Start)
}

func (a *App) showDate(date string) {
	a.page = pageNotes
	a.filterDate = date
	a.filterTag = ""
	a.search = ""
	a.list.ScrollTo(0, ui.Start)
}

func (a *App) clearFilter() {
	a.filterDate, a.filterTag, a.search = "", "", ""
}

func (a *App) openDetail(id string) {
	if a.detailID != id || a.detailComp == nil || a.detailComp.empty() {
		a.detailComp = newComposer(a, "", id)
	}
	a.detailID = id
	a.detailOpen = true
	a.detailFocus = true
}

func (a *App) startEdit(n *neno.Note) {
	a.editing[n.ID] = editComposer(a, n)
}

func (a *App) askDelete(id string) {
	a.deleteID = id
	a.confirmDelete = true
}

// asrKey 返回 DeepSeek API Key(读取一次后缓存)。
func (a *App) asrKey() string {
	if a.asrKeyCache == nil {
		k := a.cfg.asrKey()
		a.asrKeyCache = &k
	}
	return *a.asrKeyCache
}

func (a *App) setAsrKey(k string) {
	k = strings.TrimSpace(k)
	a.cfg.setAsrKey(k)
	a.asrKeyCache = &k
}

// ---------- 视图 ----------

// prepareFrame 是每个窗口每一帧开始时的公共部分: 数据、主题、提示。
func (a *App) prepareFrame(c *ui.Context) {
	a.refresh()
	dark := a.cfg.s.ThemeMode == "dark" || (a.cfg.s.ThemeMode == "system" && a.isDark())
	key := a.cfg.s.ThemeColor + "|" + map[bool]string{true: "d", false: "l"}[dark]
	if key != a.paletteKey {
		a.paletteKey = key
		a.pal = makePalette(a.cfg.s.ThemeColor, dark)
		// 搜索关键词的高亮
		a.md.Theme = &markdown.Theme{Mark: a.pal.primary.Alpha(0.28)}
	}
	c.SetTheme(a.pal.uiTheme())
	a.svc = c.Services()
	a.engine.MarkActivity()
	if v := a.pendingUpdateToast; v != "" {
		a.pendingUpdateToast = ""
		c.ToastAction("发现新版本 "+v, "安装并重启", a.installUpdate)
	}
	if a.blurAll {
		// 让输入框失去焦点, 回到列表的键盘操作
		a.blurAll = false
		c.Root().Focusable().Focus()
	}
	if a.pendingToast != "" {
		c.Toast(a.pendingToast)
		a.pendingToast = ""
	}
	if !a.bitmapRetry.IsZero() {
		if d := time.Until(a.bitmapRetry); d > 0 {
			c.After(d)
		} else {
			a.bitmapRetry = time.Time{}
		}
	}
}

func (a *App) view(c *ui.Context) {
	a.frame++
	a.prepareFrame(c)
	a.shortcuts(c)
	p := a.pal
	w, _ := c.Size()
	a.narrow = w < sidebarWidth+minContentWidth
	if !a.narrow {
		a.drawerOpen = false
	}
	a.contentW = w - a.sidebarSpace()
	a.padX = 28
	if w-a.sidebarSpace() < minContentWidth+40 {
		a.padX = 16
	}
	root := ui.Row(c).Fill().AlignItems(ui.Stretch).Background(p.canvas)
	if !a.composerOpen {
		a.acceptDrop(c, root)
	} else {
		a.dropHint = false
	}
	root.Children(func() {
		if a.sidebarInline() {
			a.sidebar(c)
		}
		ui.Column(c.Key("page")).Grow(1).MinWidth(0).Transition(widthGlide).Children(func() {
			a.titleBar(c)
			// 切换页面时新页面轻轻上浮淡入
			ui.Column(c.Key(a.page)).Grow(1).MinHeight(0).Transition(pageEnter).Children(func() {
				switch a.page {
				case pageDaily:
					a.dailyPage(c)
				case pageLuck:
					a.luckPage(c)
				case pageSettings:
					a.settingsPage(c)
				default:
					a.notesPage(c)
				}
			})
		})
	})
	a.dropOverlay(c)
	a.sidebarDrawer(c)
	a.paletteDialog(c)
	a.detailDialog(c)
	a.pictureDialog(c)
	a.shareDialog(c)
	a.deleteDialog(c)
	a.tagDialogs(c)
	a.finishLeaving(c)
}

func (a *App) shortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		a.page = pageNotes
		a.focusSearch = true
	}
	if c.Shortcut(ui.Cmd, ui.KeyBackslash) {
		a.toggleSidebar()
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		if a.palette.open {
			a.palette.open = false
		} else {
			a.openPalette()
		}
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyV) && !c.FocusTakesText() {
		a.newFromClipboard()
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		a.page = pageSettings
	}
}

// ---------- 通用的界面元素 ----------

// card 是白色圆角卡片。
func (a *App) card(c *ui.Context) ui.Element {
	p := a.pal
	return ui.Column(c).Background(p.surface).Radius(12).Border(1, p.line).Shadow(0, 1, 2, 0, p.shadow)
}

// iconButton 是只有图标的按钮。
func (a *App) iconButton(c *ui.Context, ic *ui.SVG, label string) ui.Element {
	p := a.pal
	b := ui.Box(c).Size(30, 30).Center().Radius(8).Cursor(ui.CursorPointer).Label(label).Tooltip(label).
		Focusable().Role(ui.RoleButton).Transition(hoverFade)
	pressScale(b)
	if b.Hovered() {
		b.Background(p.surface3)
	}
	b.Children(func() {
		ui.Icon(c, ic).FontSize(17).TextColor(p.ink2)
	})
	return b
}

// pill 是一个小标签: 文字 + 可选的关闭按钮。
func (a *App) muted(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(12).TextColor(a.pal.ink3)
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
