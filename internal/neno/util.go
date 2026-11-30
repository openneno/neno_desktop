package neno

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

// ---------- ObjectId ----------

// 与网页版相同的 24 位十六进制 id: 时间戳(8) + 机器(6) + 进程(4) + 自增(6),
// 按字符串排序即按创建时间排序。
var objectID = struct {
	sync.Mutex
	machine, pid, inc uint32
}{}

func init() {
	var b [10]byte
	rand.Read(b[:])
	objectID.machine = binary.BigEndian.Uint32(b[0:4]) & 0xffffff
	objectID.pid = uint32(binary.BigEndian.Uint16(b[4:6]))
	objectID.inc = binary.BigEndian.Uint32(b[6:10]) & 0xffffff
}

// NewObjectID 返回一个新的 id。
func NewObjectID() string {
	objectID.Lock()
	inc := objectID.inc
	objectID.inc = (objectID.inc + 1) & 0xffffff
	objectID.Unlock()
	return fmt.Sprintf("%08x%06x%04x%06x", uint32(time.Now().Unix()), objectID.machine, objectID.pid, inc)
}

// ---------- git ----------

// GitBlobSha 与 git hash-object 相同, 用于判断文件是否已经和远端一致。
func GitBlobSha(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// ---------- html ----------

// HTMLText 返回 html 的文字内容, 块级元素之间换行。
func HTMLText(s string) string {
	nodes, err := html.ParseFragment(strings.NewReader(s), &html.Node{Type: html.ElementNode, Data: "div"})
	if err != nil {
		return s
	}
	var b strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)
		case html.ElementNode:
			switch n.Data {
			case "script", "style":
				return
			case "br":
				b.WriteByte('\n')
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "p", "div", "li", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "pre":
				if !strings.HasSuffix(b.String(), "\n") {
					b.WriteByte('\n')
				}
			}
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	return strings.TrimRight(b.String(), "\n")
}

// ---------- 文件 ----------

// writeFileAtomic 先写临时文件再改名, 写到一半退出也不会损坏原文件。
func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ---------- 媒体类型 ----------

var imageTypes = map[string]string{
	"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif",
	"bmp": "image/bmp", "webp": "image/webp", "apng": "image/apng",
}

var audioTypes = map[string]string{
	"wav": "audio/wav", "ogg": "audio/ogg", "opus": "audio/ogg", "m4a": "audio/mp4",
	"mp3": "audio/mpeg", "webm": "audio/webm",
}

// MediaType 返回图片或语音的 MIME 类型。
func MediaType(kind Kind, suffix string) string {
	m := imageTypes
	if kind == KindAudio {
		m = audioTypes
	}
	if t, ok := m[strings.ToLower(suffix)]; ok {
		return t
	}
	return "application/octet-stream"
}
