package neno

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ChangeType 是笔记变化的种类。
type ChangeType string

const (
	ChangeAdd    ChangeType = "add"
	ChangeUpdate ChangeType = "update"
	ChangeDelete ChangeType = "delete"
	// ChangeData: 标签设置等不是单条笔记的变化, 或大量变化后整体刷新。
	ChangeData ChangeType = "data"
)

// Change 是一次数据变化的通知。
type Change struct {
	Type ChangeType
	Note *Note
	// Local 表示变化来自本机的操作(需要推送), 否则来自同步。
	Local bool
}

// DirtyEntry 是一条待推送的本地改动。同一个文件多次修改只保留一条记录,
// Rev 用于判断推送期间是否又有新的修改。
type DirtyEntry struct {
	Key       string `json:"key"`
	Kind      Kind   `json:"kind"`
	ID        string `json:"id"`
	Deleted   bool   `json:"deleted"`
	Suffix    string `json:"suffix,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	At        int64  `json:"at"`
	Rev       string `json:"rev"`
}

// SyncState 记录与远端仓库的同步进度。
type SyncState struct {
	Repo        string            `json:"repo"`
	Branch      string            `json:"branch"`
	HeadOid     string            `json:"headOid"`
	BaseShas    map[string]string `json:"baseShas"`
	Initialized bool              `json:"initialized"`
}

// Store 是本地数据: 笔记、图片、语音、标签设置, 以及同步需要的记录。
// 保存在 dir 下:
//
//	notes/<id>.json         笔记, 内容与仓库中的文件一致
//	media/pic/<id>.<后缀>    图片
//	media/audio/<id>.<后缀>  语音
//	tags.json               标签设置
//	dirty.json              待推送的改动
//	sync.json               同步进度
//
// 方法可以在任何 goroutine 调用。
type Store struct {
	dir string

	mu       sync.RWMutex
	notes    map[string]*Note
	order    []string // 按 _id 倒序(即创建时间倒序)
	children map[string][]string
	tags     TagSettings
	dirty    map[string]*DirtyEntry
	revSeq   int64

	listenMu  sync.Mutex
	listeners []func(Change)
}

// Open 打开(或新建)数据目录。
func Open(dir string) (*Store, error) {
	s := &Store{
		dir:      dir,
		notes:    map[string]*Note{},
		children: map[string][]string{},
		tags:     TagSettings{Tags: []string{}, Icons: map[string]string{}},
		dirty:    map[string]*DirtyEntry{},
	}
	for _, sub := range []string{"notes", "media/pic", "media/audio"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return nil, err
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "notes"))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, "notes", e.Name()))
		if err != nil {
			continue
		}
		n, err := ParseNote(data)
		if err != nil {
			log.Printf("跳过无法读取的笔记 %s: %v", e.Name(), err)
			continue
		}
		s.notes[n.ID] = n
	}
	s.reindex()
	if data, err := os.ReadFile(filepath.Join(dir, "tags.json")); err == nil {
		if t, err := ParsePinTags(data); err == nil {
			s.tags = t
		}
	}
	if data, err := os.ReadFile(filepath.Join(dir, "dirty.json")); err == nil {
		json.Unmarshal(data, &s.dirty)
		if s.dirty == nil {
			s.dirty = map[string]*DirtyEntry{}
		}
	}
	return s, nil
}

// Dir 返回数据目录。
func (s *Store) Dir() string { return s.dir }

// OnChange 注册数据变化的监听, 在发生变化的 goroutine 上调用。
func (s *Store) OnChange(fn func(Change)) {
	s.listenMu.Lock()
	s.listeners = append(s.listeners, fn)
	s.listenMu.Unlock()
}

func (s *Store) emit(c Change) {
	s.listenMu.Lock()
	ls := append([]func(Change){}, s.listeners...)
	s.listenMu.Unlock()
	for _, fn := range ls {
		fn(c)
	}
}

// reindex 重建排序和批注关系, 调用时持有写锁。
func (s *Store) reindex() {
	s.order = s.order[:0]
	s.children = map[string][]string{}
	for id, n := range s.notes {
		s.order = append(s.order, id)
		if n.ParentID != "" {
			s.children[n.ParentID] = append(s.children[n.ParentID], id)
		}
	}
	sort.Slice(s.order, func(i, j int) bool { return s.order[i] > s.order[j] })
	for _, ids := range s.children {
		sort.Strings(ids)
	}
}

// ---------- 读取 ----------

// Notes 返回所有笔记, 按创建时间倒序。
func (s *Store) Notes() []*Note {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]*Note, len(s.order))
	for i, id := range s.order {
		list[i] = s.notes[id]
	}
	return list
}

// Count 返回笔记数量。
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.notes)
}

// Note 返回一条笔记, 没有时返回 nil。
func (s *Store) Note(id string) *Note {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.notes[id]
}

// Children 返回笔记的批注, 按创建时间排序。
func (s *Store) Children(id string) []*Note {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []*Note
	for _, cid := range s.children[id] {
		if n := s.notes[cid]; n != nil {
			list = append(list, n)
		}
	}
	return list
}

// ChildCount 返回笔记的批注数量。
func (s *Store) ChildCount(id string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.children[id])
}

// CountByDate 返回每天的笔记数量。
func (s *Store) CountByDate() map[string]int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	counts := map[string]int{}
	for _, n := range s.notes {
		counts[n.Date()]++
	}
	return counts
}

// AllTags 返回所有笔记中出现过的标签, 按名称排序。
func (s *Store) AllTags() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	set := map[string]bool{}
	for _, n := range s.notes {
		for _, t := range n.Tags {
			if t != "" && t != "#" {
				set[t] = true
			}
		}
	}
	tags := make([]string, 0, len(set))
	for t := range set {
		tags = append(tags, t)
	}
	sort.Strings(tags)
	return tags
}

// Query 是笔记的筛选条件, 满足任意一项即匹配(与网页版一致)。
type Query struct {
	Keyword string // 在纯文本中查找, 忽略大小写
	Date    string // YYYY-MM-DD
	Tag     string
}

// Empty 返回是否没有任何条件。
func (q Query) Empty() bool {
	return strings.TrimSpace(q.Keyword) == "" && q.Date == "" && q.Tag == ""
}

// Match 返回笔记是否满足条件。
func (q Query) Match(n *Note) bool {
	if q.Date != "" && n.Date() == q.Date {
		return true
	}
	if q.Tag != "" {
		for _, t := range n.Tags {
			// 选中父标签时也显示子标签的笔记: #读书 包含 #读书/小说
			if t == q.Tag || strings.HasPrefix(t, q.Tag+"/") {
				return true
			}
		}
	}
	if kw := strings.ToLower(strings.TrimSpace(q.Keyword)); kw != "" {
		return strings.Contains(strings.ToLower(n.PlainText()), kw)
	}
	return false
}

// Search 返回满足条件的笔记, 按创建时间倒序。
func (s *Store) Search(q Query) []*Note {
	var list []*Note
	for _, n := range s.Notes() {
		if q.Match(n) {
			list = append(list, n)
		}
	}
	return list
}

// TagSettings 返回标签设置。
func (s *Store) TagSettings() TagSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tags.clone()
}

// ---------- 修改 ----------

// Save 保存编辑器提交的笔记: id 为空时新建, 否则修改。
func (s *Store) Save(id string, d Draft) (*Note, error) {
	now := FormatTime(time.Now())
	s.mu.Lock()
	var n *Note
	typ := ChangeAdd
	if id == "" {
		n = newNote(NewObjectID(), d, now, "", nil)
	} else {
		old := s.notes[id]
		if old == nil {
			s.mu.Unlock()
			return nil, errors.New("笔记不存在")
		}
		if d.ParentID == "" {
			d.ParentID = old.ParentID
		}
		n = newNote(id, d, old.CreatedAt, now, old)
		typ = ChangeUpdate
	}
	if err := s.writeNote(n); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.notes[n.ID] = n
	s.reindex()
	s.markDirty(KindNote, n.ID, DirtyEntry{})
	s.mu.Unlock()
	s.emit(Change{Type: typ, Note: n, Local: true})
	return n, nil
}

// Delete 删除笔记, 以及笔记中的图片和语音。
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	n := s.notes[id]
	if n == nil {
		s.mu.Unlock()
		return nil
	}
	for _, img := range n.Images {
		s.removeMedia(KindPic, img.Key)
		s.markDirty(KindPic, img.Key, DirtyEntry{Suffix: img.SuffixName, Deleted: true})
	}
	for _, a := range n.Audios {
		s.removeMedia(KindAudio, a.Key)
		s.markDirty(KindAudio, a.Key, DirtyEntry{Suffix: a.SuffixName, Deleted: true})
	}
	os.Remove(s.notePath(id))
	delete(s.notes, id)
	s.reindex()
	// 记录删除前的创建时间, 推送时据此找到仓库中的文件
	s.markDirty(KindNote, id, DirtyEntry{Deleted: true, CreatedAt: n.CreatedAt})
	s.mu.Unlock()
	s.emit(Change{Type: ChangeDelete, Note: n, Local: true})
	return nil
}

// AddImage 保存一张新图片, 返回笔记 images 中引用它的信息。
func (s *Store) AddImage(data []byte, suffix string) (Image, error) {
	suffix = strings.ToLower(strings.TrimPrefix(suffix, "."))
	if suffix == "" {
		suffix = "png"
	}
	id := NewObjectID()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := writeFileAtomic(s.mediaFile(KindPic, id, suffix), data); err != nil {
		return Image{}, err
	}
	s.markDirty(KindPic, id, DirtyEntry{Suffix: suffix})
	return Image{SuffixName: suffix, Key: id, TimeStamp: time.Now().UnixMilli()}, nil
}

// RemoveImages 删除编辑时去掉的图片。
func (s *Store) RemoveImages(images []Image) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, img := range images {
		s.removeMedia(KindPic, img.Key)
		s.markDirty(KindPic, img.Key, DirtyEntry{Suffix: img.SuffixName, Deleted: true})
	}
}

// AddAudio 保存一段新录音, 返回笔记 audios 中引用它的信息。
func (s *Store) AddAudio(data []byte, suffix string, duration time.Duration, text string) (Audio, error) {
	id := NewObjectID()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := writeFileAtomic(s.mediaFile(KindAudio, id, suffix), data); err != nil {
		return Audio{}, err
	}
	s.markDirty(KindAudio, id, DirtyEntry{Suffix: suffix})
	return Audio{Key: id, SuffixName: suffix, DurationMS: duration.Milliseconds(), Text: text}, nil
}

// RemoveAudios 删除编辑时去掉的语音。
func (s *Store) RemoveAudios(audios []Audio) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range audios {
		s.removeMedia(KindAudio, a.Key)
		s.markDirty(KindAudio, a.Key, DirtyEntry{Suffix: a.SuffixName, Deleted: true})
	}
}

// TogglePin 置顶或取消置顶标签。
func (s *Store) TogglePin(tag string) {
	s.mu.Lock()
	t := s.tags.clone()
	if t.IsPinned(tag) {
		var tags []string
		for _, x := range t.Tags {
			if x != tag {
				tags = append(tags, x)
			}
		}
		t.Tags = tags
	} else {
		t.Tags = append(t.Tags, tag)
	}
	s.setTags(t)
	s.markDirty(KindPinTags, "pinTags", DirtyEntry{})
	s.mu.Unlock()
	s.emit(Change{Type: ChangeData, Local: true})
}

// SetTagIcon 设置或清除(icon 为空)标签的图标。
func (s *Store) SetTagIcon(tag, icon string) {
	s.mu.Lock()
	t := s.tags.clone()
	icon = strings.TrimSpace(icon)
	if icon != "" {
		t.Icons[tag] = icon
	} else {
		delete(t.Icons, tag)
	}
	s.setTags(t)
	s.markDirty(KindPinTags, "pinTags", DirtyEntry{})
	s.mu.Unlock()
	s.emit(Change{Type: ChangeData, Local: true})
}

// RenameTag 把所有笔记中的标签 oldTag 改为 newTag, 图标跟着标签走。
func (s *Store) RenameTag(oldTag, newTag string) error {
	if oldTag == newTag || newTag == "" {
		return nil
	}
	if !strings.HasPrefix(newTag, "#") {
		newTag = "#" + newTag
	}
	now := FormatTime(time.Now())
	s.mu.Lock()
	var changed []*Note
	for _, n := range s.notes {
		has := false
		for _, t := range n.Tags {
			if t == oldTag {
				has = true
				break
			}
		}
		if !has {
			continue
		}
		tags := append([]string{}, n.Tags...)
		content := renameInContent(n.Content, tags, oldTag, newTag)
		for i, t := range tags {
			if t == oldTag {
				tags[i] = newTag
			}
		}
		fields := map[string]any{"content": content, "tags": tags, "update_at": now}
		if n.obj.has("pureContent") {
			fields["pureContent"] = strings.ReplaceAll(n.PureContent, oldTag, newTag)
		}
		c := n.withFields(fields)
		if err := s.writeNote(c); err != nil {
			s.mu.Unlock()
			return err
		}
		s.notes[c.ID] = c
		s.markDirty(KindNote, c.ID, DirtyEntry{})
		changed = append(changed, c)
	}
	if icon, ok := s.tags.Icons[oldTag]; ok {
		t := s.tags.clone()
		t.Icons[newTag] = icon
		delete(t.Icons, oldTag)
		s.setTags(t)
		s.markDirty(KindPinTags, "pinTags", DirtyEntry{})
	}
	if s.tags.IsPinned(oldTag) {
		t := s.tags.clone()
		for i, x := range t.Tags {
			if x == oldTag {
				t.Tags[i] = newTag
			}
		}
		s.setTags(t)
		s.markDirty(KindPinTags, "pinTags", DirtyEntry{})
	}
	s.reindex()
	s.mu.Unlock()
	for _, n := range changed {
		s.emit(Change{Type: ChangeUpdate, Note: n, Local: true})
	}
	s.emit(Change{Type: ChangeData, Local: true})
	return nil
}

// renameInContent 与网页版相同: 按笔记标签的顺序在 html 中依次找到每个标签,
// 只替换 oldTag, 不会改到其他标签中包含的相同文字。
func renameInContent(content string, tags []string, oldTag, newTag string) string {
	raw := content
	var out strings.Builder
	consumed := 0
	for _, t := range tags {
		i := strings.Index(raw, t)
		if i < 0 {
			continue
		}
		if t == oldTag {
			out.WriteString(raw[:i])
			out.WriteString(newTag)
		} else {
			out.WriteString(raw[:i+len(t)])
		}
		consumed += i + len(t)
		raw = raw[i+len(t):]
	}
	out.WriteString(content[consumed:])
	return out.String()
}

// ---------- 磁盘 ----------

func (s *Store) notePath(id string) string { return filepath.Join(s.dir, "notes", id+".json") }

func (s *Store) mediaFile(kind Kind, id, suffix string) string {
	return filepath.Join(s.dir, "media", string(kind), id+"."+suffix)
}

// MediaFile 返回本地的图片或语音文件, 还没有同步下来时返回空。
func (s *Store) MediaFile(kind Kind, id string) string {
	matches, _ := filepath.Glob(filepath.Join(s.dir, "media", string(kind), id+".*"))
	for _, m := range matches {
		if !strings.Contains(filepath.Base(m), ".tmp-") {
			return m
		}
	}
	return ""
}

// ReadMedia 读取本地的图片或语音。
func (s *Store) ReadMedia(kind Kind, id string) ([]byte, bool) {
	path := s.MediaFile(kind, id)
	if path == "" {
		return nil, false
	}
	data, err := os.ReadFile(path)
	return data, err == nil
}

func (s *Store) removeMedia(kind Kind, id string) {
	matches, _ := filepath.Glob(filepath.Join(s.dir, "media", string(kind), id+".*"))
	for _, m := range matches {
		os.Remove(m)
	}
}

func (s *Store) writeNote(n *Note) error {
	return writeFileAtomic(s.notePath(n.ID), n.Serialize())
}

func (s *Store) setTags(t TagSettings) {
	s.tags = t
	data, _ := json.MarshalIndent(t, "", "  ")
	if err := writeFileAtomic(filepath.Join(s.dir, "tags.json"), data); err != nil {
		log.Printf("保存标签设置失败: %v", err)
	}
}

// ---------- 待推送的改动 ----------

// markDirty 记录一个待推送的改动, 调用时持有写锁。
func (s *Store) markDirty(kind Kind, id string, extra DirtyEntry) {
	s.revSeq++
	now := time.Now().UnixMilli()
	e := extra
	e.Key = string(kind) + ":" + id
	e.Kind = kind
	e.ID = id
	e.At = now
	e.Rev = fmt.Sprintf("%d-%d", now, s.revSeq)
	s.dirty[e.Key] = &e
	s.saveDirty()
}

func (s *Store) saveDirty() {
	data, _ := json.Marshal(s.dirty)
	if err := writeFileAtomic(filepath.Join(s.dir, "dirty.json"), data); err != nil {
		log.Printf("保存待同步记录失败: %v", err)
	}
}

// MarkDirty 记录待推送的改动(同步引擎使用)。
func (s *Store) MarkDirty(kind Kind, id string, extra DirtyEntry) {
	s.mu.Lock()
	s.markDirty(kind, id, extra)
	s.mu.Unlock()
}

// DirtyList 返回待推送的改动。
func (s *Store) DirtyList() []DirtyEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]DirtyEntry, 0, len(s.dirty))
	for _, e := range s.dirty {
		list = append(list, *e)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At < list[j].At })
	return list
}

// DirtyCount 返回待推送的改动数量。
func (s *Store) DirtyCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.dirty)
}

// HasDirty 返回是否有待推送的改动。
func (s *Store) HasDirty() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.dirty) > 0
}

// ClearDirty 清除一条改动, 只有在它没有被再次修改时才清除。
func (s *Store) ClearDirty(e DirtyEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.dirty[e.Key]; ok && cur.Rev == e.Rev {
		delete(s.dirty, e.Key)
		s.saveDirty()
	}
}

// ---------- 同步引擎读写 ----------

// PutRemoteNote 写入从远端拉取的笔记。
func (s *Store) PutRemoteNote(n *Note) (ChangeType, error) {
	s.mu.Lock()
	typ := ChangeAdd
	if s.notes[n.ID] != nil {
		typ = ChangeUpdate
	}
	if err := s.writeNote(n); err != nil {
		s.mu.Unlock()
		return typ, err
	}
	s.notes[n.ID] = n
	s.reindex()
	s.mu.Unlock()
	return typ, nil
}

// DeleteNoteLocal 删除本地的笔记(远端已删除)。
func (s *Store) DeleteNoteLocal(id string) *Note {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.notes[id]
	if n == nil {
		return nil
	}
	os.Remove(s.notePath(id))
	delete(s.notes, id)
	s.reindex()
	return n
}

// PutMedia 写入从远端拉取的图片或语音。
func (s *Store) PutMedia(kind Kind, id, suffix string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeMedia(kind, id)
	return writeFileAtomic(s.mediaFile(kind, id, suffix), data)
}

// DeleteMediaLocal 删除本地的图片或语音(远端已删除)。
func (s *Store) DeleteMediaLocal(kind Kind, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeMedia(kind, id)
}

// SetTagSettings 写入标签设置(同步引擎使用)。
func (s *Store) SetTagSettings(t TagSettings) {
	s.mu.Lock()
	s.setTags(t.clone())
	s.mu.Unlock()
}

// Notify 通知界面数据变化(同步引擎在拉取后调用)。
func (s *Store) Notify(c Change) { s.emit(c) }

// LoadSyncState 读取同步进度。
func (s *Store) LoadSyncState() *SyncState {
	var st SyncState
	if data, err := os.ReadFile(filepath.Join(s.dir, "sync.json")); err == nil {
		if json.Unmarshal(data, &st) == nil {
			if st.BaseShas == nil {
				st.BaseShas = map[string]string{}
			}
			return &st
		}
	}
	return nil
}

// SaveSyncState 保存同步进度。
func (s *Store) SaveSyncState(st *SyncState) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(s.dir, "sync.json"), data)
}

// ResetSyncState 清除同步进度(断开仓库时)。
func (s *Store) ResetSyncState() {
	os.Remove(filepath.Join(s.dir, "sync.json"))
}
