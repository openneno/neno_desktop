package neno

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// jsStringify 用 node 运行网页版的 serializeNote: JSON.stringify(data, null, "\t")。
func jsStringify(t *testing.T, src string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("没有 node")
	}
	script := `const fs=require("fs");const s=fs.readFileSync(0,"utf8");const o=JSON.parse(s);const {parent,children,...d}=o;process.stdout.write(JSON.stringify(d,null,"\t"))`
	cmd := exec.Command(node, "-e", script)
	cmd.Stdin = strings.NewReader(src)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestSerializeMatchesWeb(t *testing.T) {
	samples := []string{
		`{"content":"<p>今天读了 <strong>#读书</strong> &amp; <a href=\"https://a.b/?x=1&y=2\">链接</a></p>","pureContent":"今天读了 #读书 & 链接","_id":"6740a1b2c3d4e5f601020304","parentId":"","source":"web","tags":["#读书"],"images":[{"suffixName":"png","key":"6740a1b2c3d4e5f601020305","timeStamp":1732950000000}],"audios":[],"created_at":"2024-11-30T17:14:00+08:00"}`,
		`{"_id":"abc123","content":"<p>x</p>","created_at":"2021-02-01 11:12:24","tags":[],"extra":{"a":[1,2.5,{"b":null}]},"update_at":"2021-02-02T01:00:00+08:00","parent":{"_id":"zzz"},"children":[]}`,
		`{"content":"<p>😀 \"引号\" \\ 反斜杠\ttab</p>","pureContent":"😀","_id":"0f","parentId":"p","source":"web","tags":["#a/b","#"],"images":[],"audios":[{"key":"k","suffixName":"wav","duration_ms":1234,"text":"你好"}],"created_at":"2025-01-01T00:00:00+00:00"}`,
	}
	for _, src := range samples {
		n, err := ParseNote([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(n.Serialize()), jsStringify(t, src); got != want {
			t.Errorf("serialize mismatch\n got: %s\nwant: %s", got, want)
		}
	}
}

func TestNewNoteFieldOrder(t *testing.T) {
	n := newNote("6740a1b2c3d4e5f601020304", Draft{Content: "<p>#a b</p>", PureContent: "#a b"}, "2024-11-30T17:14:00+08:00", "", nil)
	got := string(n.Serialize())
	if got != jsStringify(t, got) {
		t.Fatal("not stable")
	}
	want := []string{`"content"`, `"pureContent"`, `"_id"`, `"parentId"`, `"source"`, `"tags"`, `"images"`, `"audios"`, `"created_at"`}
	last := -1
	for _, k := range want {
		i := strings.Index(got, k)
		if i <= last {
			t.Fatalf("field %s out of order in %s", k, got)
		}
		last = i
	}
	if !reflect.DeepEqual(n.Tags, []string{"#a"}) {
		t.Fatal(n.Tags)
	}
}

func TestExtractTags(t *testing.T) {
	got := ExtractTags("读书 #读书/小说　后面 #a,b # 结尾#x")
	want := []string{"#读书/小说", "#a,b", "#", "#x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestRenameInContent(t *testing.T) {
	content := "<p>#ab and #a here #a</p>"
	got := renameInContent(content, []string{"#ab", "#a", "#a"}, "#a", "#c")
	if got != "<p>#ab and #c here #c</p>" {
		t.Fatal(got)
	}
}

func TestNenoToken(t *testing.T) {
	cfg := GitHubConfig{AccessToken: "ghp_x", RepoName: "neno-data", GithubName: "me"}
	got, err := DecodeNenoToken(SyncLink(cfg))
	if err != nil || got != cfg {
		t.Fatal(got, err)
	}
	got, err = DecodeNenoToken(EncodeNenoToken(cfg))
	if err != nil || got != cfg {
		t.Fatal(got, err)
	}
}

func TestPinTagsFormat(t *testing.T) {
	got := string(SerializePinTags(TagSettings{Tags: []string{"#a"}}))
	want := jsStringify(t, `{"_id":"pinTags","created_at":"pinTags","tags":["#a"]}`)
	if got != want {
		t.Fatalf("%s\n%s", got, want)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.Save("", Draft{Content: "<p>hello #x</p>", PureContent: "hello #x"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Save("", Draft{Content: "<p>reply</p>", PureContent: "reply", ParentID: n.ID})
	if err != nil {
		t.Fatal(err)
	}
	if s.ChildCount(n.ID) != 1 || s.Children(n.ID)[0].ID != c.ID {
		t.Fatal("children")
	}
	if err := s.RenameTag("#x", "#y"); err != nil {
		t.Fatal(err)
	}
	if got := s.Note(n.ID); got.Content != "<p>hello #y</p>" || got.Tags[0] != "#y" || got.UpdateAt == "" {
		t.Fatal(got.Content, got.Tags)
	}
	backup, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	s2, _ := Open(filepath.Join(dir, "other"))
	res, err := s2.Import(backup)
	if err != nil || res.Notes != 2 {
		t.Fatal(res, err)
	}
	if string(s2.Note(n.ID).Serialize()) != string(s.Note(n.ID).Serialize()) {
		t.Fatal("import changed note")
	}
	s3, _ := Open(dir)
	if s3.Count() != 2 || len(s3.DirtyList()) == 0 {
		t.Fatal("reload")
	}
	s.Delete(n.ID)
	if _, err := os.Stat(filepath.Join(dir, "notes", n.ID+".json")); !os.IsNotExist(err) {
		t.Fatal("not deleted")
	}
}
