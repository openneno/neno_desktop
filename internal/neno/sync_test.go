package neno

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGitHub 是内存中的 GitHub 仓库, 实现同步引擎用到的接口。
type fakeGitHub struct {
	mu       sync.Mutex
	blobs    map[string][]byte
	commits  map[string]map[string]string // 提交 -> 路径 -> blob sha
	messages []string
	head     string
	n        int
	commitsN int
	// beforeCommit 在处理 createCommitOnBranch 之前调用, 模拟其他设备同时推送。
	beforeCommit func(g *fakeGitHub)
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	g := &fakeGitHub{blobs: map[string][]byte{}, commits: map[string]map[string]string{}}
	g.commit("init", map[string][]byte{"README.md": []byte("# notes\n")}, nil)
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	old := apiBase
	apiBase = srv.URL
	t.Cleanup(func() { apiBase = old })
	return g
}

// commit 在 head 上创建一个提交, 调用时持有锁(或在初始化时)。
func (g *fakeGitHub) commit(msg string, add map[string][]byte, del []string) string {
	files := map[string]string{}
	for p, s := range g.commits[g.head] {
		files[p] = s
	}
	for p, data := range add {
		sha := GitBlobSha(data)
		g.blobs[sha] = data
		files[p] = sha
	}
	for _, p := range del {
		delete(files, p)
	}
	g.n++
	sha := fmt.Sprintf("%040x", g.n)
	g.commits[sha] = files
	g.head = sha
	g.messages = append(g.messages, msg)
	return sha
}

func (g *fakeGitHub) file(path string) ([]byte, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	sha, ok := g.commits[g.head][path]
	if !ok {
		return nil, false
	}
	return g.blobs[sha], true
}

func (g *fakeGitHub) paths() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var list []string
	for p := range g.commits[g.head] {
		list = append(list, p)
	}
	sort.Strings(list)
	return list
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !strings.HasPrefix(r.Header.Get("Authorization"), "token ") {
		w.WriteHeader(401)
		return
	}
	write := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	path := r.URL.Path
	switch {
	case r.Method == "POST" && path == "/graphql":
		var body struct {
			Variables struct {
				Input struct {
					ExpectedHeadOid string `json:"expectedHeadOid"`
					Message         struct {
						Headline string `json:"headline"`
					} `json:"message"`
					FileChanges struct {
						Additions []struct{ Path, Contents string } `json:"additions"`
						Deletions []struct{ Path string }           `json:"deletions"`
					} `json:"fileChanges"`
				} `json:"input"`
			} `json:"variables"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if g.beforeCommit != nil {
			hook := g.beforeCommit
			g.beforeCommit = nil
			hook(g)
		}
		in := body.Variables.Input
		if in.ExpectedHeadOid != g.head {
			write(map[string]any{"errors": []map[string]string{{"message": "Expected branch to point to " + in.ExpectedHeadOid, "type": "STALE_DATA"}}})
			return
		}
		add := map[string][]byte{}
		for _, a := range in.FileChanges.Additions {
			data, _ := base64.StdEncoding.DecodeString(a.Contents)
			add[a.Path] = data
		}
		var del []string
		for _, d := range in.FileChanges.Deletions {
			del = append(del, d.Path)
		}
		g.commitsN++
		sha := g.commit(in.Message.Headline, add, del)
		write(map[string]any{"data": map[string]any{"createCommitOnBranch": map[string]any{"commit": map[string]string{"oid": sha}}}})
	case path == "/repos/me/notes":
		write(map[string]string{"default_branch": "main"})
	case path == "/repos/me/notes/git/ref/heads/main":
		etag := `"` + g.head + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", etag)
		write(map[string]any{"object": map[string]string{"sha": g.head}})
	case strings.HasPrefix(path, "/repos/me/notes/git/trees/"):
		files := g.commits[strings.TrimPrefix(path, "/repos/me/notes/git/trees/")]
		var tree []map[string]string
		for p, sha := range files {
			tree = append(tree, map[string]string{"path": p, "type": "blob", "sha": sha})
		}
		write(map[string]any{"tree": tree, "truncated": false})
	case strings.HasPrefix(path, "/repos/me/notes/git/blobs/"):
		data := g.blobs[strings.TrimPrefix(path, "/repos/me/notes/git/blobs/")]
		enc := base64.StdEncoding.EncodeToString(data)
		// GitHub 的 base64 每 60 个字符换行
		var b strings.Builder
		for len(enc) > 60 {
			b.WriteString(enc[:60] + "\n")
			enc = enc[60:]
		}
		b.WriteString(enc)
		write(map[string]string{"content": b.String(), "encoding": "base64"})
	default:
		w.WriteHeader(404)
	}
}

func device(t *testing.T) (*Store, *Engine) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine(s)
	e.SetConfig(GitHubConfig{AccessToken: "ghp_test", GithubName: "me", RepoName: "notes"})
	return s, e
}

func syncOK(t *testing.T, e *Engine) {
	t.Helper()
	e.run(context.Background())
	if st := e.Status(); st.Error != "" {
		t.Fatalf("sync failed: %s", st.Error)
	}
}

func TestSyncTwoDevices(t *testing.T) {
	g := newFakeGitHub(t)
	a, ea := device(t)
	b, eb := device(t)

	// A: 两条笔记, 一张图片, 置顶标签
	img, _ := a.AddImage([]byte("\x89PNG fake image"), "png")
	n1, _ := a.Save("", Draft{Content: "<p>第一条 #读书</p>", PureContent: "第一条 #读书", Images: []Image{img}})
	n2, _ := a.Save("", Draft{Content: "<p>第二条</p>", PureContent: "第二条"})
	a.TogglePin("#读书")
	syncOK(t, ea)

	data, ok := g.file(n1.Path())
	if !ok || string(data) != string(a.Note(n1.ID).Serialize()) {
		t.Fatalf("remote note differs: %s", data)
	}
	if _, ok := g.file(MediaPath(KindPic, img.Key, "png")); !ok {
		t.Fatal("image not pushed")
	}
	if _, ok := g.file(PinTagsPath); !ok {
		t.Fatal("pinTags not pushed")
	}
	if a.HasDirty() {
		t.Fatalf("dirty left: %+v", a.DirtyList())
	}
	if g.commitsN != 1 {
		t.Fatalf("want 1 commit, got %d: %v", g.commitsN, g.messages)
	}

	// B: 拉取得到同样的数据
	syncOK(t, eb)
	if b.Count() != 2 || string(b.Note(n1.ID).Serialize()) != string(data) {
		t.Fatal("B did not receive notes")
	}
	if got, ok := b.ReadMedia(KindPic, img.Key); !ok || string(got) != "\x89PNG fake image" {
		t.Fatal("B did not receive image")
	}
	if !b.TagSettings().IsPinned("#读书") {
		t.Fatal("B did not receive pinTags")
	}
	if g.commitsN != 1 {
		t.Fatalf("B pushed unnecessary commits: %v", g.messages)
	}

	// B 修改 n1, 删除 n2; A 拉取后一致
	time.Sleep(1100 * time.Millisecond)
	b.Save(n1.ID, Draft{Content: "<p>第一条 修改 #读书</p>", PureContent: "第一条 修改 #读书", Images: []Image{img}})
	b.Delete(n2.ID)
	syncOK(t, eb)
	if !strings.HasPrefix(g.messages[len(g.messages)-1], "[MODIFY]") && !strings.HasPrefix(g.messages[len(g.messages)-1], "[DELETE]") {
		t.Fatalf("message: %v", g.messages)
	}
	syncOK(t, ea)
	if a.Note(n2.ID) != nil || a.Note(n1.ID).PureContent != "第一条 修改 #读书" {
		t.Fatal("A did not apply B's changes")
	}

	// 两端同时修改 n1: 保留修改时间较新的一份
	a.Save(n1.ID, Draft{Content: "<p>A 的修改</p>", PureContent: "A 的修改", Images: []Image{img}})
	time.Sleep(1100 * time.Millisecond)
	b.Save(n1.ID, Draft{Content: "<p>B 的修改(更新)</p>", PureContent: "B 的修改(更新)", Images: []Image{img}})
	syncOK(t, eb)
	syncOK(t, ea)
	if got := a.Note(n1.ID).PureContent; got != "B 的修改(更新)" {
		t.Fatalf("A kept %q, want B's newer edit", got)
	}
	syncOK(t, eb)
	if got := b.Note(n1.ID).PureContent; got != "B 的修改(更新)" {
		t.Fatalf("B has %q", got)
	}

	// 推送时远端被其他设备修改: 重新拉取合并后再推送
	n3, _ := a.Save("", Draft{Content: "<p>第三条</p>", PureContent: "第三条"})
	other := newNote("ffffffffffffffffffffffff", Draft{Content: "<p>其他设备</p>", PureContent: "其他设备"}, FormatTime(time.Now()), "", nil)
	g.beforeCommit = func(g *fakeGitHub) {
		g.commit("[ADD] 其他设备", map[string][]byte{other.Path(): other.Serialize()}, nil)
	}
	syncOK(t, ea)
	if _, ok := g.file(n3.Path()); !ok {
		t.Fatal("n3 not pushed after conflict")
	}
	if a.Note(other.ID) == nil {
		t.Fatal("A did not pull the other device's note")
	}

	// 没有变化时只有一个条件请求, 不提交
	before := g.commitsN
	syncOK(t, ea)
	syncOK(t, ea)
	if g.commitsN != before {
		t.Fatal("idle sync committed")
	}

	// 远端删除图片所在的笔记后, 两端的图片都被删除
	b.Delete(n1.ID)
	syncOK(t, eb)
	syncOK(t, ea)
	if _, ok := a.ReadMedia(KindPic, img.Key); ok {
		t.Fatal("image not deleted on A")
	}
	if _, ok := g.file(MediaPath(KindPic, img.Key, "png")); ok {
		t.Fatal("image not deleted on remote")
	}
}

func TestSyncUploadsLocalNotesOnFirstSync(t *testing.T) {
	g := newFakeGitHub(t)
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	n, _ := s.Save("", Draft{Content: "<p>离线写的</p>", PureContent: "离线写的"})
	// 模拟同步前已经清除了待推送记录(例如从备份恢复的数据)
	for _, d := range s.DirtyList() {
		s.ClearDirty(d)
	}
	e := NewEngine(s)
	e.SetConfig(GitHubConfig{AccessToken: "ghp_test", GithubName: "me", RepoName: "notes"})
	syncOK(t, e)
	if _, ok := g.file(n.Path()); !ok {
		t.Fatalf("local-only note not uploaded: %v", g.paths())
	}
}

func TestSyncAuthError(t *testing.T) {
	newFakeGitHub(t)
	s, _ := Open(t.TempDir())
	e := NewEngine(s)
	e.SetConfig(GitHubConfig{AccessToken: " ", GithubName: "me", RepoName: "notes"})
	e.run(context.Background())
	if !e.Status().AuthError {
		t.Fatalf("want auth error, got %+v", e.Status())
	}
}
