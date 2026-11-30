package neno

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// GitHub 同步引擎, 与网页版 syncEngine.js 的流程相同, 两者可以同时使用同一个仓库:
//
//  1. 读取默认分支的最新提交(带 ETag, 空闲时只有这一个请求且不计配额)
//  2. 远端有变化时一次取得完整的文件树, 与上次同步时记录的文件 sha(BaseShas)对比,
//     只下载变化的文件, 并按笔记合并: 两端都修改时保留修改时间较新的一份
//  3. 把待推送的本地改动合并成一次提交, 通过 GraphQL createCommitOnBranch 推送,
//     expectedHeadOid 保证远端在此期间被其他设备修改时提交失败, 重新拉取合并后再推送

const (
	maxCommitBytes        = 8 * 1024 * 1024 // 单次提交的大小限制, 超过时拆成多次提交
	maxCommitFiles        = 200
	fetchConcurrency      = 6 // 并行下载的文件数
	maxAttempts           = 3 // 两端同时提交导致冲突时的重试次数
	maxIncrementalChanges = 50
	pushDelay             = time.Second // 本地修改后多久推送, 连续修改会合并成一次提交
	activePollInterval    = 3 * time.Second
	idlePollInterval      = 30 * time.Second
	backgroundInterval    = 2 * time.Minute
	idleAfter             = 2 * time.Minute
)

// SyncStatus 是同步状态。
type SyncStatus struct {
	Syncing bool
	// AuthError 表示 Token 已失效, 同步暂停直到重新配置。
	AuthError  bool
	Error      string
	LastSyncAt time.Time
	// Total, Done 是正在下载或上传的文件数, Pulling 表示正在从远端下载新的内容。
	Total, Done int
	Pulling     bool
}

type conflictError struct{ msg string }

func (e *conflictError) Error() string { return e.msg }

// Engine 在后台与 GitHub 仓库同步。
type Engine struct {
	store *Store

	mu       sync.Mutex
	cfg      GitHubConfig
	status   SyncStatus
	refCache struct{ key, etag, sha string }
	onStatus []func(SyncStatus)

	kick         chan struct{}
	pushTimer    *time.Timer
	lastActivity atomic.Int64
	foreground   atomic.Bool
	running      sync.Mutex // 同一时间只有一次同步
}

// NewEngine 创建同步引擎, Start 后开始工作。
func NewEngine(store *Store) *Engine {
	e := &Engine{store: store, kick: make(chan struct{}, 1)}
	e.foreground.Store(true)
	e.lastActivity.Store(time.Now().UnixNano())
	store.OnChange(func(c Change) {
		if c.Local {
			e.MarkActivity()
			e.Schedule(pushDelay)
		}
	})
	return e
}

// OnStatus 注册同步状态变化的监听, 在同步的 goroutine 上调用。
func (e *Engine) OnStatus(fn func(SyncStatus)) {
	e.mu.Lock()
	e.onStatus = append(e.onStatus, fn)
	e.mu.Unlock()
}

// Status 返回当前的同步状态。
func (e *Engine) Status() SyncStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.status
}

func (e *Engine) updateStatus(fn func(*SyncStatus)) {
	e.mu.Lock()
	fn(&e.status)
	s := e.status
	ls := append([]func(SyncStatus){}, e.onStatus...)
	e.mu.Unlock()
	for _, l := range ls {
		l(s)
	}
}

// Config 返回同步配置。
func (e *Engine) Config() GitHubConfig {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

// SetConfig 修改同步配置, 切换仓库时重新开始同步。
func (e *Engine) SetConfig(cfg GitHubConfig) {
	e.mu.Lock()
	changed := e.cfg.RepoKey() != cfg.RepoKey()
	e.cfg = cfg
	e.refCache.key = ""
	e.mu.Unlock()
	if changed {
		e.store.ResetSyncState()
	}
	e.updateStatus(func(s *SyncStatus) { s.AuthError, s.Error = false, "" })
	e.Schedule(0)
}

// MarkActivity 记录用户的操作: 最近有操作时更频繁地检查远端。
func (e *Engine) MarkActivity() {
	prev := e.lastActivity.Swap(time.Now().UnixNano())
	if time.Since(time.Unix(0, prev)) > idleAfter {
		// 从空闲中回来时尽快检查一次
		e.Schedule(300 * time.Millisecond)
	}
}

// SetForeground 告诉引擎窗口是否在前台: 后台时降低检查频率, 切到后台时立即推送。
func (e *Engine) SetForeground(on bool) {
	if e.foreground.Swap(on) != on {
		e.Schedule(300 * time.Millisecond)
	}
}

// Schedule 在 delay 之后同步一次。
func (e *Engine) Schedule(delay time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.pushTimer != nil {
		e.pushTimer.Stop()
	}
	e.pushTimer = time.AfterFunc(delay, func() {
		select {
		case e.kick <- struct{}{}:
		default:
		}
	})
}

// SyncNow 立即同步一次。
func (e *Engine) SyncNow() { e.Schedule(0) }

func (e *Engine) pollInterval() time.Duration {
	if !e.foreground.Load() {
		return backgroundInterval
	}
	if time.Since(time.Unix(0, e.lastActivity.Load())) > idleAfter {
		return idlePollInterval
	}
	return activePollInterval
}

// Start 在后台运行同步, 直到 ctx 结束。
func (e *Engine) Start(ctx context.Context) {
	go func() {
		e.Schedule(0)
		for {
			timer := time.NewTimer(e.pollInterval())
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-e.kick:
			case <-timer.C:
			}
			timer.Stop()
			e.run(ctx)
		}
	}()
}

func (e *Engine) run(ctx context.Context) {
	cfg := e.Config()
	if !cfg.Configured() || e.Status().AuthError {
		return
	}
	e.running.Lock()
	defer e.running.Unlock()
	e.updateStatus(func(s *SyncStatus) { s.Syncing = true })
	var err error
	for attempt := 1; ; attempt++ {
		err = e.syncOnce(ctx, cfg)
		var ce *conflictError
		if err == nil || !errors.As(err, &ce) || attempt >= maxAttempts {
			break
		}
	}
	e.updateStatus(func(s *SyncStatus) {
		s.Syncing = false
		s.Total, s.Done, s.Pulling = 0, 0, false
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("同步失败: %v", err)
			if StatusOf(err) == 401 {
				s.AuthError = true
			}
			s.Error = DescribeError(err)
		} else {
			s.Error = ""
			s.LastSyncAt = time.Now()
		}
	})
}

// ---------- 远端读取 ----------

type syncCtx struct {
	ctx   context.Context
	e     *Engine
	cfg   GitHubConfig
	state *SyncState
}

func (c *syncCtx) api(method, suffix string, query url.Values, body any, etag string) (*restResult, error) {
	return rest(c.ctx, c.cfg.AccessToken, method, repoPath(c.cfg, suffix), query, body, etag)
}

func (c *syncCtx) resolveHead(retried bool) (string, error) {
	st := c.state
	if st.Branch == "" {
		re, err := c.api("GET", "", nil, nil, "")
		if err != nil {
			return "", err
		}
		var repo struct {
			DefaultBranch string `json:"default_branch"`
		}
		json.Unmarshal(re.data, &repo)
		st.Branch = repo.DefaultBranch
	}
	key := c.cfg.RepoKey() + "#" + st.Branch
	e := c.e
	e.mu.Lock()
	etag := ""
	if e.refCache.key == key {
		etag = e.refCache.etag
	}
	e.mu.Unlock()
	re, err := c.api("GET", "/git/ref/heads/"+url.PathEscape(st.Branch), nil, nil, etag)
	if err == nil {
		e.mu.Lock()
		defer e.mu.Unlock()
		if re.notModified {
			return e.refCache.sha, nil
		}
		var ref struct {
			Object struct {
				Sha string `json:"sha"`
			} `json:"object"`
		}
		json.Unmarshal(re.data, &ref)
		e.refCache.key, e.refCache.etag, e.refCache.sha = key, re.etag, ref.Object.Sha
		return ref.Object.Sha, nil
	}
	if retried {
		return "", err
	}
	switch StatusOf(err) {
	case 409:
		// 空仓库没有分支, 先创建一个提交
		_, err := c.api("PUT", "/contents/README.md", nil, map[string]string{
			"message": "init neno",
			"content": base64.StdEncoding.EncodeToString([]byte("# NENO\n\nNENO 笔记数据仓库\n")),
		}, "")
		if err != nil {
			return "", err
		}
		st.Branch = ""
		return c.resolveHead(true)
	case 404:
		// 默认分支可能被改名
		st.Branch = ""
		return c.resolveHead(true)
	}
	return "", err
}

type treeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Sha  string `json:"sha"`
}

func (c *syncCtx) walkTree(sha, prefix string, out map[string]string) error {
	re, err := c.api("GET", "/git/trees/"+sha, nil, nil, "")
	if err != nil {
		return err
	}
	var t struct {
		Tree []treeEntry `json:"tree"`
	}
	json.Unmarshal(re.data, &t)
	for _, entry := range t.Tree {
		switch entry.Type {
		case "blob":
			out[prefix+entry.Path] = entry.Sha
		case "tree":
			if err := c.walkTree(entry.Sha, prefix+entry.Path+"/", out); err != nil {
				return err
			}
		}
	}
	return nil
}

// fetchTree 返回 路径 -> blob sha。
func (c *syncCtx) fetchTree(commit string) (map[string]string, error) {
	re, err := c.api("GET", "/git/trees/"+commit, url.Values{"recursive": {"1"}}, nil, "")
	if err != nil {
		return nil, err
	}
	var t struct {
		Tree      []treeEntry `json:"tree"`
		Truncated bool        `json:"truncated"`
	}
	json.Unmarshal(re.data, &t)
	out := map[string]string{}
	if t.Truncated {
		// 文件非常多时 recursive 结果会被截断, 改为逐个目录读取
		return out, c.walkTree(commit, "", out)
	}
	for _, entry := range t.Tree {
		if entry.Type == "blob" {
			out[entry.Path] = entry.Sha
		}
	}
	return out, nil
}

func (c *syncCtx) fetchBlob(sha string) ([]byte, error) {
	re, err := c.api("GET", "/git/blobs/"+sha, nil, nil, "")
	if err != nil {
		return nil, err
	}
	var b struct {
		Content string `json:"content"`
	}
	json.Unmarshal(re.data, &b)
	// GitHub 返回的 base64 带有换行
	return base64.StdEncoding.DecodeString(strings.Join(strings.Fields(b.Content), ""))
}

func (c *syncCtx) progress(total int, pulling bool) (tick func(), end func()) {
	if total == 0 {
		return func() {}, func() {}
	}
	c.e.updateStatus(func(s *SyncStatus) { s.Total, s.Done, s.Pulling = total, 0, pulling })
	return func() { c.e.updateStatus(func(s *SyncStatus) { s.Done++ }) },
		func() { c.e.updateStatus(func(s *SyncStatus) { s.Total, s.Done, s.Pulling = 0, 0, false }) }
}

// ---------- 拉取与合并 ----------

type pullResult struct {
	changed     bool
	noteChanges []Change
}

func (c *syncCtx) pull(head string, dirty map[string]DirtyEntry) (*pullResult, error) {
	remote, err := c.fetchTree(head)
	if err != nil {
		return nil, err
	}
	store := c.e.store
	base := c.state.BaseShas
	res := &pullResult{}
	var mu sync.Mutex // 保护 dirty 和 res

	type job struct {
		path string
		info PathInfo
	}
	var jobs []job
	for path, sha := range remote {
		if sha == base[path] {
			continue
		}
		if info, ok := ClassifyPath(path); ok {
			jobs = append(jobs, job{path, info})
		}
	}
	dropDirty := func(d DirtyEntry) {
		store.ClearDirty(d)
		mu.Lock()
		delete(dirty, d.Key)
		mu.Unlock()
	}
	getDirty := func(info PathInfo) (DirtyEntry, bool) {
		mu.Lock()
		defer mu.Unlock()
		d, ok := dirty[string(info.Kind)+":"+info.ID]
		return d, ok
	}
	record := func(ch *Change) {
		mu.Lock()
		res.changed = true
		if ch != nil {
			res.noteChanges = append(res.noteChanges, *ch)
		}
		mu.Unlock()
	}

	handle := func(j job) error {
		sha := remote[j.path]
		d, isDirty := getDirty(j.info)
		switch j.info.Kind {
		case KindNote:
			local := store.Note(j.info.ID)
			// 没有同步记录时(首次同步)先比较内容, 一致就不用下载
			if local != nil && !isDirty && base[j.path] == "" && GitBlobSha(local.Serialize()) == sha {
				return nil
			}
			data, err := c.fetchBlob(sha)
			if err != nil {
				return err
			}
			rn, err := ParseNote(data)
			if err != nil {
				log.Printf("跳过无法读取的远端笔记 %s: %v", j.path, err)
				return nil
			}
			if isDirty && d.Deleted {
				// 本地删除后远端又修改了, 以较新的操作为准
				if rn.Time().UnixMilli() > d.At {
					if _, err := store.PutRemoteNote(rn); err != nil {
						return err
					}
					dropDirty(d)
					record(&Change{Type: ChangeAdd, Note: rn})
				}
				return nil
			}
			if isDirty && local != nil && !local.Time().Before(rn.Time()) {
				// 本地的修改更新, 保留本地, 稍后推送
				return nil
			}
			typ, err := store.PutRemoteNote(rn)
			if err != nil {
				return err
			}
			if isDirty {
				dropDirty(d)
			}
			record(&Change{Type: typ, Note: rn})
		case KindPic, KindAudio:
			// 本地新增或删除了这个文件, 以本地为准
			if isDirty {
				return nil
			}
			if data, ok := store.ReadMedia(j.info.Kind, j.info.ID); ok && GitBlobSha(data) == sha {
				return nil
			}
			data, err := c.fetchBlob(sha)
			if err != nil {
				return err
			}
			if err := store.PutMedia(j.info.Kind, j.info.ID, j.info.Suffix, data); err != nil {
				return err
			}
			record(nil)
		case KindPinTags:
			if !isDirty && base[j.path] == "" && GitBlobSha(SerializePinTags(store.TagSettings())) == sha {
				return nil
			}
			data, err := c.fetchBlob(sha)
			if err != nil {
				return err
			}
			rs, err := ParsePinTags(data)
			if err != nil {
				return nil
			}
			if isDirty {
				// 两端都修改了标签设置: 置顶标签取并集, 同一个标签的图标以本地为准
				local := store.TagSettings()
				merged := TagSettings{Tags: append([]string{}, local.Tags...), Icons: map[string]string{}}
				for _, t := range rs.Tags {
					if !merged.IsPinned(t) {
						merged.Tags = append(merged.Tags, t)
					}
				}
				for k, v := range rs.Icons {
					merged.Icons[k] = v
				}
				for k, v := range local.Icons {
					merged.Icons[k] = v
				}
				store.SetTagSettings(merged)
			} else {
				store.SetTagSettings(rs)
			}
			record(nil)
		}
		return nil
	}

	tick, end := c.progress(len(jobs), true)
	err = runLimited(c.ctx, jobs, fetchConcurrency, func(j job) error {
		defer tick()
		return handle(j)
	})
	end()
	if err != nil {
		return nil, err
	}

	// 远端删除的文件
	for path := range base {
		if _, ok := remote[path]; ok {
			continue
		}
		info, ok := ClassifyPath(path)
		if !ok || info.Kind == KindPinTags {
			continue
		}
		d, isDirty := getDirty(info)
		// 本地有新的修改时保留, 稍后重新推送
		if isDirty && !d.Deleted {
			continue
		}
		if isDirty {
			dropDirty(d)
		}
		if info.Kind == KindNote {
			if old := store.DeleteNoteLocal(info.ID); old != nil {
				record(&Change{Type: ChangeDelete, Note: old})
			}
		} else {
			store.DeleteMediaLocal(info.Kind, info.ID)
			record(nil)
		}
	}

	// 第一次与这个仓库同步: 把只存在于本地的笔记也上传, 避免数据只留在这台设备上
	if !c.state.Initialized {
		for _, n := range store.Notes() {
			if _, ok := remote[n.Path()]; !ok {
				if _, isDirty := dirty["note:"+n.ID]; !isDirty {
					store.MarkDirty(KindNote, n.ID, DirtyEntry{})
				}
			}
			mark := func(kind Kind, key, suffix string) {
				if _, ok := remote[MediaPath(kind, key, suffix)]; ok {
					return
				}
				if _, isDirty := dirty[string(kind)+":"+key]; isDirty {
					return
				}
				if store.MediaFile(kind, key) != "" {
					store.MarkDirty(kind, key, DirtyEntry{Suffix: suffix})
				}
			}
			for _, img := range n.Images {
				mark(KindPic, img.Key, img.SuffixName)
			}
			for _, a := range n.Audios {
				mark(KindAudio, a.Key, a.SuffixName)
			}
		}
		t := store.TagSettings()
		if _, ok := remote[PinTagsPath]; !ok && (len(t.Tags) > 0 || len(t.Icons) > 0) {
			store.MarkDirty(KindPinTags, "pinTags", DirtyEntry{})
		}
	}
	c.state.BaseShas = remote
	c.state.HeadOid = head
	c.state.Initialized = true
	return res, nil
}

func runLimited[T any](ctx context.Context, items []T, limit int, fn func(T) error) error {
	if len(items) == 0 {
		return nil
	}
	ch := make(chan T)
	var wg sync.WaitGroup
	var firstErr error
	var once sync.Once
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for i := 0; i < min(limit, len(items)); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range ch {
				if ctx.Err() != nil {
					continue
				}
				if err := fn(item); err != nil {
					once.Do(func() { firstErr = err; cancel() })
				}
			}
		}()
	}
	for _, item := range items {
		ch <- item
	}
	close(ch)
	wg.Wait()
	if firstErr == nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return firstErr
}

// ---------- 推送 ----------

const commitMutation = `mutation($input: CreateCommitOnBranchInput!) {
    createCommitOnBranch(input: $input) { commit { oid } }
}`

type fileAddition struct {
	Path     string `json:"path"`
	Contents string `json:"contents"`
}

type fileDeletion struct {
	Path string `json:"path"`
}

func (c *syncCtx) createCommit(branch, expectedHead, headline string, additions []fileAddition, deletions []fileDeletion) (string, error) {
	if additions == nil {
		additions = []fileAddition{}
	}
	if deletions == nil {
		deletions = []fileDeletion{}
	}
	var out struct {
		CreateCommitOnBranch struct {
			Commit struct {
				Oid string `json:"oid"`
			} `json:"commit"`
		} `json:"createCommitOnBranch"`
	}
	err := graphql(c.ctx, c.cfg.AccessToken, commitMutation, map[string]any{
		"input": map[string]any{
			"branch":          map[string]string{"repositoryNameWithOwner": c.cfg.RepoKey(), "branchName": branch},
			"message":         map[string]string{"headline": headline},
			"expectedHeadOid": expectedHead,
			"fileChanges":     map[string]any{"additions": additions, "deletions": deletions},
		},
	}, &out)
	if err != nil {
		// 判断是否是远端已经有了新的提交
		if StatusOf(err) == 200 {
			if re, rerr := c.api("GET", "/git/ref/heads/"+url.PathEscape(branch), nil, nil, ""); rerr == nil {
				var ref struct {
					Object struct {
						Sha string `json:"sha"`
					} `json:"object"`
				}
				json.Unmarshal(re.data, &ref)
				if ref.Object.Sha != expectedHead {
					return "", &conflictError{err.Error()}
				}
			}
		}
		return "", err
	}
	return out.CreateCommitOnBranch.Commit.Oid, nil
}

type fileChange struct {
	entry    DirtyEntry
	path     string
	data     []byte
	sha      string
	note     *Note
	isNew    bool
	deletion bool
}

// commitMessage 保持旧版本的提交信息格式, notion 同步的 action 依赖 "[ADD]" 判断是否有新笔记。
func commitMessage(changes []fileChange) string {
	var added, modified, deleted []fileChange
	notes := 0
	pinTags := false
	allAudio := true
	for _, ch := range changes {
		switch ch.entry.Kind {
		case KindNote:
			notes++
			switch {
			case ch.deletion:
				deleted = append(deleted, ch)
			case ch.isNew:
				added = append(added, ch)
			default:
				modified = append(modified, ch)
			}
		case KindPinTags:
			pinTags = true
		}
		if ch.entry.Kind != KindAudio {
			allAudio = false
		}
	}
	if notes == 1 {
		switch {
		case len(added) == 1:
			return "[ADD] " + added[0].note.Summary()
		case len(modified) == 1:
			return "[MODIFY] " + modified[0].note.Summary()
		}
		return "[DELETE] 删除 1 条笔记"
	}
	if notes == 0 {
		if pinTags {
			return "update pinTags"
		}
		if allAudio {
			return "update audio"
		}
		return "update pictures"
	}
	var parts []string
	if len(added) > 0 {
		parts = append(parts, fmt.Sprintf("新增 %d 条", len(added)))
	}
	if len(modified) > 0 {
		parts = append(parts, fmt.Sprintf("修改 %d 条", len(modified)))
	}
	if len(deleted) > 0 {
		parts = append(parts, fmt.Sprintf("删除 %d 条", len(deleted)))
	}
	tag := "[DELETE]"
	if len(added) > 0 {
		tag = "[ADD]"
	} else if len(modified) > 0 {
		tag = "[MODIFY]"
	}
	return tag + " " + strings.Join(parts, ", ") + "笔记"
}

// collectChanges 把待推送的记录转换成文件改动, 内容与远端一致的直接清除。
func (c *syncCtx) collectChanges() []fileChange {
	store := c.e.store
	base := c.state.BaseShas
	var changes []fileChange
	for _, d := range store.DirtyList() {
		var ch *fileChange
		switch d.Kind {
		case KindNote:
			if d.Deleted {
				if len(d.CreatedAt) >= 10 {
					path := d.CreatedAt[:10] + "/" + d.ID + ".json"
					if base[path] != "" {
						ch = &fileChange{entry: d, path: path, deletion: true}
					}
				}
			} else if n := store.Note(d.ID); n != nil {
				data := n.Serialize()
				sha := GitBlobSha(data)
				if base[n.Path()] != sha {
					ch = &fileChange{entry: d, path: n.Path(), data: data, sha: sha, note: n, isNew: base[n.Path()] == ""}
				}
			}
		case KindPic, KindAudio:
			path := MediaPath(d.Kind, d.ID, d.Suffix)
			if d.Deleted {
				if base[path] != "" {
					ch = &fileChange{entry: d, path: path, deletion: true}
				}
			} else if data, ok := store.ReadMedia(d.Kind, d.ID); ok {
				sha := GitBlobSha(data)
				if base[path] != sha {
					ch = &fileChange{entry: d, path: path, data: data, sha: sha}
				}
			}
		case KindPinTags:
			data := SerializePinTags(store.TagSettings())
			sha := GitBlobSha(data)
			if base[PinTagsPath] != sha {
				ch = &fileChange{entry: d, path: PinTagsPath, data: data, sha: sha}
			}
		}
		if ch != nil {
			changes = append(changes, *ch)
		} else {
			store.ClearDirty(d)
		}
	}
	return changes
}

func chunkChanges(changes []fileChange) [][]fileChange {
	var chunks [][]fileChange
	var cur []fileChange
	size := 0
	for _, ch := range changes {
		chSize := len(ch.data) * 4 / 3
		if len(cur) > 0 && (len(cur) >= maxCommitFiles || size+chSize > maxCommitBytes) {
			chunks = append(chunks, cur)
			cur, size = nil, 0
		}
		cur = append(cur, ch)
		size += chSize
	}
	if len(cur) > 0 {
		chunks = append(chunks, cur)
	}
	return chunks
}

func (c *syncCtx) push(head string) (string, error) {
	changes := c.collectChanges()
	if len(changes) == 0 {
		return head, nil
	}
	store := c.e.store
	tick, end := c.progress(len(changes), false)
	defer end()
	for _, chunk := range chunkChanges(changes) {
		var additions []fileAddition
		var deletions []fileDeletion
		for _, ch := range chunk {
			if ch.deletion {
				deletions = append(deletions, fileDeletion{ch.path})
			} else {
				additions = append(additions, fileAddition{ch.path, base64.StdEncoding.EncodeToString(ch.data)})
			}
		}
		oid, err := c.createCommit(c.state.Branch, head, commitMessage(chunk), additions, deletions)
		if err != nil {
			return head, err
		}
		head = oid
		for _, ch := range chunk {
			if ch.deletion {
				delete(c.state.BaseShas, ch.path)
			} else {
				c.state.BaseShas[ch.path] = ch.sha
			}
			store.ClearDirty(ch.entry)
			tick()
		}
		c.state.HeadOid = head
		store.SaveSyncState(c.state)
	}
	return head, nil
}

// ---------- 同步流程 ----------

func (e *Engine) loadState(cfg GitHubConfig) *SyncState {
	if st := e.store.LoadSyncState(); st != nil && st.Repo == cfg.RepoKey() {
		return st
	}
	// 切换了仓库, 重新开始
	return &SyncState{Repo: cfg.RepoKey(), BaseShas: map[string]string{}}
}

func (e *Engine) syncOnce(ctx context.Context, cfg GitHubConfig) error {
	c := &syncCtx{ctx: ctx, e: e, cfg: cfg, state: e.loadState(cfg)}
	head, err := c.resolveHead(false)
	if err != nil {
		return err
	}
	dirtyList := e.store.DirtyList()
	if head != c.state.HeadOid || !c.state.Initialized {
		dirty := map[string]DirtyEntry{}
		for _, d := range dirtyList {
			dirty[d.Key] = d
		}
		res, err := c.pull(head, dirty)
		if err != nil {
			return err
		}
		if err := e.store.SaveSyncState(c.state); err != nil {
			return err
		}
		if res.changed {
			// 少量变化逐条更新列表; 首次同步等大量变化时整体刷新
			if len(res.noteChanges) <= maxIncrementalChanges && len(res.noteChanges) > 0 {
				for _, ch := range res.noteChanges {
					e.store.Notify(ch)
				}
			}
			e.store.Notify(Change{Type: ChangeData})
		}
	} else if len(dirtyList) == 0 {
		return nil
	}
	head, err = c.push(head)
	c.state.HeadOid = head
	if serr := e.store.SaveSyncState(c.state); err == nil {
		err = serr
	}
	return err
}

// CommitTextFiles 直接提交若干文本文件(用于写入 notion 同步的 workflow)。
func (e *Engine) CommitTextFiles(ctx context.Context, files map[string]string, headline string) error {
	cfg := e.Config()
	if !cfg.Configured() {
		return errors.New("请先配置同步")
	}
	e.running.Lock()
	defer e.running.Unlock()
	c := &syncCtx{ctx: ctx, e: e, cfg: cfg, state: e.loadState(cfg)}
	head, err := c.resolveHead(false)
	if err != nil {
		return err
	}
	var additions []fileAddition
	for path, text := range files {
		additions = append(additions, fileAddition{path, base64.StdEncoding.EncodeToString([]byte(text))})
	}
	_, err = c.createCommit(c.state.Branch, head, headline, additions, nil)
	return err
}
