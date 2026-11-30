package neno

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// Image 是笔记引用的一张图片, 文件保存在 picData/<Key>.<SuffixName>。
type Image struct {
	SuffixName string `json:"suffixName"`
	Key        string `json:"key"`
	TimeStamp  any    `json:"timeStamp,omitempty"`
}

// Audio 是笔记引用的一段录音, 文件保存在 audioData/<Key>.<SuffixName>。
type Audio struct {
	Key        string `json:"key"`
	SuffixName string `json:"suffixName"`
	DurationMS int64  `json:"duration_ms"`
	Text       string `json:"text"`
}

// Note 是一条笔记。字段与网页版保存的 JSON 一致:
//
//	{content, pureContent, _id, parentId, source, tags, images, audios, created_at, update_at}
//
// content 是 html, pureContent 是纯文本。Note 是不可变的值, 修改时生成新的 Note。
type Note struct {
	ID          string
	Content     string
	PureContent string
	ParentID    string
	Source      string
	Tags        []string
	Images      []Image
	Audios      []Audio
	CreatedAt   string
	UpdateAt    string

	obj *object // 原始字段及顺序
}

// ParseNote 读取仓库或备份中的一条笔记。
func ParseNote(data []byte) (*Note, error) {
	obj, err := parseObject(data)
	if err != nil {
		return nil, err
	}
	return noteFromObject(obj)
}

func noteFromObject(obj *object) (*Note, error) {
	// 界面上使用的关联字段不保存
	obj.delete("parent")
	obj.delete("children")
	n := &Note{obj: obj}
	obj.get("_id", &n.ID)
	if n.ID == "" {
		return nil, errInvalidNote
	}
	obj.get("content", &n.Content)
	obj.get("pureContent", &n.PureContent)
	obj.get("parentId", &n.ParentID)
	obj.get("source", &n.Source)
	obj.get("tags", &n.Tags)
	obj.get("images", &n.Images)
	obj.get("audios", &n.Audios)
	obj.get("created_at", &n.CreatedAt)
	obj.get("update_at", &n.UpdateAt)
	if len(n.CreatedAt) < 10 {
		return nil, errInvalidNote
	}
	return n, nil
}

type noteError string

func (e noteError) Error() string { return string(e) }

const errInvalidNote = noteError("笔记格式不正确")

// Serialize 返回写入仓库的内容, 与网页版 serializeNote 逐字节一致。
func (n *Note) Serialize() []byte {
	return n.obj.indent()
}

// Date 返回创建日期 YYYY-MM-DD。
func (n *Note) Date() string { return n.CreatedAt[:10] }

// Path 返回笔记在仓库中的路径。
func (n *Note) Path() string { return n.Date() + "/" + n.ID + ".json" }

// Time 返回笔记的修改时间, 两端都修改时据此保留较新的一份。
func (n *Note) Time() time.Time {
	if n == nil {
		return time.Time{}
	}
	if t, ok := ParseTime(n.UpdateAt); ok {
		return t
	}
	t, _ := ParseTime(n.CreatedAt)
	return t
}

// Created 返回创建时间。
func (n *Note) Created() time.Time {
	t, _ := ParseTime(n.CreatedAt)
	return t
}

// PlainText 返回笔记的纯文本, 旧数据可能没有 pureContent。
func (n *Note) PlainText() string {
	if n.PureContent != "" {
		return n.PureContent
	}
	return HTMLText(n.Content)
}

// Summary 是提交信息中的摘要。
func (n *Note) Summary() string {
	s := strings.Join(strings.Fields(n.PlainText()), " ")
	if r := []rune(s); len(r) > 60 {
		return string(r[:60]) + "..."
	}
	return s
}

// Draft 是编辑器提交的内容。
type Draft struct {
	Content     string
	PureContent string
	ParentID    string
	Images      []Image
	Audios      []Audio
}

// newNote 按网页版 addNeno 的方式生成笔记: 字段顺序与网页版一致。
func newNote(id string, d Draft, createdAt, updateAt string, base *Note) *Note {
	obj := newObject()
	obj.set("content", d.Content)
	obj.set("pureContent", d.PureContent)
	obj.set("_id", id)
	obj.set("parentId", d.ParentID)
	obj.set("source", "desktop")
	tags := ExtractTags(d.PureContent)
	obj.set("tags", tags)
	images := d.Images
	if images == nil {
		images = []Image{}
	}
	obj.set("images", images)
	audios := d.Audios
	if audios == nil {
		audios = []Audio{}
	}
	obj.set("audios", audios)
	// 其他工具写入的字段保留
	if base != nil {
		for _, k := range base.obj.keys {
			if !obj.has(k) && k != "created_at" && k != "update_at" {
				obj.setRaw(k, base.obj.vals[k])
			}
		}
	}
	obj.set("created_at", createdAt)
	if updateAt != "" {
		obj.set("update_at", updateAt)
	}
	n, _ := noteFromObject(obj)
	return n
}

// withFields 返回修改了部分字段的副本, 保持字段顺序(重命名标签时使用)。
func (n *Note) withFields(fields map[string]any) *Note {
	obj := n.obj.clone()
	for k, v := range fields {
		obj.set(k, v)
	}
	c, _ := noteFromObject(obj)
	return c
}

// FormatTime 按 dayjs().format() 的格式输出时间: 2006-01-02T15:04:05+08:00。
func FormatTime(t time.Time) string {
	return t.Format("2006-01-02T15:04:05-07:00")
}

var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05-07:00",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05",
	"2006-01-02",
}

// ParseTime 读取笔记中的时间, 不带时区的按本地时间。
func ParseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range timeLayouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// JavaScript 的 \s 包含 Unicode 空白, Go 的 \s 只有 ASCII 空白, 这里补全。
const jsSpace = `\s\x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}\v`

var (
	tagPattern     = regexp.MustCompile(`#[^` + jsSpace + `]*`)
	tagWordPattern = regexp.MustCompile(`#[^` + jsSpace + `]+`)
)

// ExtractTags 与网页版一致: 纯文本中所有 #开头 的片段。
func ExtractTags(text string) []string {
	tags := tagPattern.FindAllString(text, -1)
	if tags == nil {
		return []string{}
	}
	return tags
}

// TagSpans 返回文本中属于 tags 的 #标签 的位置 (字节偏移)。
func TagSpans(text string, tags []string) [][2]int {
	if len(tags) == 0 {
		return nil
	}
	set := map[string]bool{}
	for _, t := range tags {
		if t != "" {
			set[t] = true
		}
	}
	var spans [][2]int
	for _, m := range tagWordPattern.FindAllStringIndex(text, -1) {
		if set[text[m[0]:m[1]]] {
			spans = append(spans, [2]int{m[0], m[1]})
		}
	}
	return spans
}

// NoteJSON 是导出备份时的笔记对象。
func (n *Note) MarshalJSON() ([]byte, error) { return n.obj.compact(), nil }

func (n *Note) UnmarshalJSON(data []byte) error {
	c, err := ParseNote(data)
	if err != nil {
		return err
	}
	*n = *c
	return nil
}

var _ json.Marshaler = (*Note)(nil)
