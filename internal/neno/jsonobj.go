package neno

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// object 是保持键顺序的 JSON 对象。
//
// 笔记以 JSON.stringify(note, null, "\t") 的格式保存在仓库中, 键的顺序决定了文件内容,
// 也就决定了 git blob 的 sha。按原顺序读写, 未改动的笔记与仓库中的文件逐字节一致,
// 同步时不会产生多余的提交; 不认识的字段(其他工具写入的)也会原样保留。
type object struct {
	keys []string
	vals map[string]json.RawMessage
}

func newObject() *object {
	return &object{vals: map[string]json.RawMessage{}}
}

func parseObject(data []byte) (*object, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("不是 JSON 对象")
	}
	o := newObject()
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("无效的键 %v", tok)
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		o.setRaw(key, normalizeRaw(raw))
	}
	return o, nil
}

// normalizeRaw 把值改写成 JSON.stringify 输出的样子: 字符串去掉多余的转义(如 <),
// 对象保持键的顺序。这样从其他来源读到的笔记, 写出的内容也与网页版一致。
func normalizeRaw(raw json.RawMessage) json.RawMessage {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return raw
	}
	switch raw[0] {
	case '"':
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return raw
		}
		return marshalJS(s)
	case '{':
		o, err := parseObject(raw)
		if err != nil {
			return raw
		}
		return o.compact()
	case '[':
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return raw
		}
		var buf bytes.Buffer
		buf.WriteByte('[')
		for i, it := range items {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.Write(normalizeRaw(it))
		}
		buf.WriteByte(']')
		return buf.Bytes()
	}
	return raw
}

func (o *object) has(key string) bool {
	_, ok := o.vals[key]
	return ok
}

func (o *object) setRaw(key string, raw json.RawMessage) {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = raw
}

// set 写入一个值: 已有的键保持位置, 新的键追加在末尾, 与 JS 对象的行为一致。
func (o *object) set(key string, v any) {
	o.setRaw(key, marshalJS(v))
}

func (o *object) delete(key string) {
	if _, ok := o.vals[key]; !ok {
		return
	}
	delete(o.vals, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
}

func (o *object) get(key string, v any) bool {
	raw, ok := o.vals[key]
	if !ok {
		return false
	}
	return json.Unmarshal(raw, v) == nil
}

func (o *object) clone() *object {
	c := newObject()
	for _, k := range o.keys {
		c.setRaw(k, append(json.RawMessage(nil), o.vals[k]...))
	}
	return c
}

// compact 返回紧凑的 JSON。
func (o *object) compact() []byte {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.Write(marshalJS(k))
		buf.WriteByte(':')
		buf.Write(o.vals[k])
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

// indent 返回与 JSON.stringify(value, null, "\t") 相同格式的 JSON。
func (o *object) indent() []byte {
	var buf bytes.Buffer
	if err := json.Indent(&buf, o.compact(), "", "\t"); err != nil {
		return o.compact()
	}
	return buf.Bytes()
}

func (o *object) MarshalJSON() ([]byte, error) { return o.compact(), nil }

// marshalJS 按 JSON.stringify 的方式编码: 不转义 <, >, &。
func marshalJS(v any) json.RawMessage {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return json.RawMessage("null")
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}
