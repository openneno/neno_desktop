package neno

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime"
	"strings"
)

// 备份文件与网页版「导出备份」的格式相同, 两边可以互相导入:
//
//	{"body": {"allNeno": [...], "allNenoCount": [...], "allNenoPinTags": [...],
//	          "allNenoPic": [{"_id", "file": "data:image/png;base64,..."}], "allNenoAudio": [...]}}

type backupFile struct {
	ID   string `json:"_id"`
	File string `json:"file"`
}

type backupBody struct {
	AllNeno        []json.RawMessage `json:"allNeno"`
	AllNenoCount   []map[string]any  `json:"allNenoCount"`
	AllNenoPinTags []json.RawMessage `json:"allNenoPinTags"`
	AllNenoPic     []backupFile      `json:"allNenoPic"`
	AllNenoAudio   []backupFile      `json:"allNenoAudio"`
}

// Export 导出所有笔记、标签设置、图片和语音。
func (s *Store) Export() ([]byte, error) {
	notes := s.Notes()
	body := backupBody{AllNeno: []json.RawMessage{}, AllNenoPic: []backupFile{}, AllNenoAudio: []backupFile{}}
	// 按 _id 升序, 与网页版从 IndexedDB 读出的顺序一致
	for i := len(notes) - 1; i >= 0; i-- {
		body.AllNeno = append(body.AllNeno, notes[i].obj.compact())
	}
	counts := map[string]any{"_id": "countDate", "created_at": "countDate"}
	for d, c := range s.CountByDate() {
		counts[d] = c
	}
	body.AllNenoCount = []map[string]any{counts}
	tags := s.TagSettings()
	pin := map[string]any{"_id": "pinTags", "tags": tags.Tags, "icons": tags.Icons}
	raw, _ := json.Marshal(pin)
	body.AllNenoPinTags = []json.RawMessage{raw}
	seen := map[string]bool{}
	for _, n := range notes {
		for _, img := range n.Images {
			if seen[img.Key] {
				continue
			}
			seen[img.Key] = true
			if data, ok := s.ReadMedia(KindPic, img.Key); ok {
				body.AllNenoPic = append(body.AllNenoPic, backupFile{img.Key, dataURL(MediaType(KindPic, img.SuffixName), data)})
			}
		}
		for _, a := range n.Audios {
			if seen[a.Key] {
				continue
			}
			seen[a.Key] = true
			if data, ok := s.ReadMedia(KindAudio, a.Key); ok {
				body.AllNenoAudio = append(body.AllNenoAudio, backupFile{a.Key, dataURL(MediaType(KindAudio, a.SuffixName), data)})
			}
		}
	}
	return marshalJS(map[string]any{"body": body}), nil
}

func dataURL(mimeType string, data []byte) string {
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func parseDataURL(s string) ([]byte, string, error) {
	rest, ok := strings.CutPrefix(s, "data:")
	if !ok {
		return nil, "", errors.New("不是 data URL")
	}
	meta, payload, ok := strings.Cut(rest, ",")
	if !ok {
		return nil, "", errors.New("data URL 格式不正确")
	}
	mimeType := strings.Split(meta, ";")[0]
	if strings.HasSuffix(meta, ";base64") {
		data, err := base64.StdEncoding.DecodeString(payload)
		return data, mimeType, err
	}
	return []byte(payload), mimeType, nil
}

// ImportResult 是导入的数量。
type ImportResult struct {
	Notes, Images, Audios int
}

// Import 从备份恢复, 导入的数据会同步到仓库, 内容与仓库一致的文件不会产生提交。
func (s *Store) Import(data []byte) (ImportResult, error) {
	var file struct {
		Body backupBody `json:"body"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return ImportResult{}, errors.New("无法识别的备份文件")
	}
	b := file.Body
	var res ImportResult
	suffixes := map[string]string{}
	audioSuffixes := map[string]string{}
	s.mu.Lock()
	for _, raw := range b.AllNeno {
		n, err := ParseNote(raw)
		if err != nil {
			continue
		}
		if err := s.writeNote(n); err != nil {
			s.mu.Unlock()
			return res, err
		}
		s.notes[n.ID] = n
		s.markDirty(KindNote, n.ID, DirtyEntry{})
		res.Notes++
		for _, img := range n.Images {
			suffixes[img.Key] = img.SuffixName
		}
		for _, a := range n.Audios {
			audioSuffixes[a.Key] = a.SuffixName
		}
	}
	s.reindex()
	// 已有的图标优先, 备份里的只补充没有设置过的
	t := s.tags.clone()
	changedTags := false
	for _, raw := range b.AllNenoPinTags {
		pt, err := ParsePinTags(raw)
		if err != nil {
			continue
		}
		for _, tag := range pt.Tags {
			if !t.IsPinned(tag) {
				t.Tags = append(t.Tags, tag)
				changedTags = true
			}
		}
		for tag, icon := range pt.Icons {
			if _, ok := t.Icons[tag]; !ok {
				t.Icons[tag] = icon
				changedTags = true
			}
		}
	}
	if changedTags {
		s.setTags(t)
		s.markDirty(KindPinTags, "pinTags", DirtyEntry{})
	}
	importMedia := func(kind Kind, files []backupFile, known map[string]string) int {
		count := 0
		for _, f := range files {
			data, mimeType, err := parseDataURL(f.File)
			if err != nil {
				continue
			}
			suffix := known[f.ID]
			if suffix == "" {
				if exts, _ := mime.ExtensionsByType(mimeType); len(exts) > 0 {
					suffix = strings.TrimPrefix(exts[0], ".")
				} else {
					suffix = "png"
				}
			}
			s.removeMedia(kind, f.ID)
			if writeFileAtomic(s.mediaFile(kind, f.ID, suffix), data) != nil {
				continue
			}
			if known[f.ID] != "" {
				s.markDirty(kind, f.ID, DirtyEntry{Suffix: suffix})
			}
			count++
		}
		return count
	}
	res.Images = importMedia(KindPic, b.AllNenoPic, suffixes)
	res.Audios = importMedia(KindAudio, b.AllNenoAudio, audioSuffixes)
	s.mu.Unlock()
	s.emit(Change{Type: ChangeData, Local: true})
	return res, nil
}
