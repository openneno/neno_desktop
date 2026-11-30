package neno

import (
	"encoding/json"
	"regexp"
	"strings"
)

// 笔记仓库的文件结构, 与网页版及 utools/cli/notion action 等扩展工具保持一致:
//
//	YYYY-MM-DD/<笔记 _id>.json   一条笔记
//	picData/<图片 _id>.<后缀>     一张图片
//	audioData/<语音 _id>.<后缀>   一段语音(笔记的 audios 字段引用)
//	pinTags/pinTags.json          置顶标签和标签图标
//	countDate/countDate.json      旧版本的每日计数, 现在由本地计算, 不再读写

// Kind 是仓库中文件的种类。
type Kind string

const (
	KindNote    Kind = "note"
	KindPic     Kind = "pic"
	KindAudio   Kind = "audio"
	KindPinTags Kind = "pinTags"
)

// PinTagsPath 是标签设置的路径。
const PinTagsPath = "pinTags/pinTags.json"

var (
	notePathRE  = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})/([0-9a-zA-Z]+)\.json$`)
	picPathRE   = regexp.MustCompile(`^picData/([^/.]+)\.([0-9a-zA-Z]+)$`)
	audioPathRE = regexp.MustCompile(`^audioData/([^/.]+)\.([0-9a-zA-Z]+)$`)
)

// PathInfo 描述仓库中的一个文件。
type PathInfo struct {
	Kind   Kind
	ID     string
	Suffix string
}

// ClassifyPath 识别仓库中的路径, 不认识的文件返回 false。
func ClassifyPath(path string) (PathInfo, bool) {
	if m := notePathRE.FindStringSubmatch(path); m != nil {
		return PathInfo{Kind: KindNote, ID: m[2]}, true
	}
	if m := picPathRE.FindStringSubmatch(path); m != nil {
		return PathInfo{Kind: KindPic, ID: m[1], Suffix: m[2]}, true
	}
	if m := audioPathRE.FindStringSubmatch(path); m != nil {
		return PathInfo{Kind: KindAudio, ID: m[1], Suffix: m[2]}, true
	}
	if path == PinTagsPath {
		return PathInfo{Kind: KindPinTags, ID: "pinTags"}, true
	}
	return PathInfo{}, false
}

// MediaPath 返回图片或语音在仓库中的路径。
func MediaPath(kind Kind, id, suffix string) string {
	if kind == KindAudio {
		return "audioData/" + id + "." + suffix
	}
	return "picData/" + id + "." + suffix
}

// TagSettings 是置顶标签和标签图标 {"#读书": "📚"}。
type TagSettings struct {
	Tags  []string          `json:"tags"`
	Icons map[string]string `json:"icons"`
}

func (s TagSettings) clone() TagSettings {
	c := TagSettings{Tags: append([]string{}, s.Tags...), Icons: map[string]string{}}
	for k, v := range s.Icons {
		c.Icons[k] = v
	}
	return c
}

// IsPinned 返回标签是否置顶。
func (s TagSettings) IsPinned(tag string) bool {
	for _, t := range s.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// SerializePinTags 与网页版一致: 没有图标时不写 icons, 文件内容与旧版本完全一致。
func SerializePinTags(s TagSettings) []byte {
	obj := newObject()
	obj.set("_id", "pinTags")
	obj.set("created_at", "pinTags")
	tags := s.Tags
	if tags == nil {
		tags = []string{}
	}
	obj.set("tags", tags)
	if len(s.Icons) > 0 {
		// JSON.stringify 按插入顺序输出, Go 的 map 按键排序; 只影响有图标时的格式
		obj.set("icons", s.Icons)
	}
	return obj.indent()
}

// ParsePinTags 读取标签设置。
func ParsePinTags(data []byte) (TagSettings, error) {
	var raw struct {
		Tags  []string                   `json:"tags"`
		Icons map[string]json.RawMessage `json:"icons"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return TagSettings{}, err
	}
	s := TagSettings{Tags: raw.Tags, Icons: map[string]string{}}
	if s.Tags == nil {
		s.Tags = []string{}
	}
	for tag, v := range raw.Icons {
		var icon string
		if json.Unmarshal(v, &icon) == nil && strings.TrimSpace(icon) != "" {
			s.Icons[tag] = strings.TrimSpace(icon)
		}
	}
	return s, nil
}
