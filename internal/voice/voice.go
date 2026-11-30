// Package voice 是语音输入: 从麦克风录音(16kHz 单声道 16 位 PCM WAV, 与网页版相同),
// 以及调用 DeepSeek 语音识别把录音转为文字。
package voice

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

const (
	// SampleRate 是录音的采样率。DeepSeek 语音识别只接受 16 位 PCM WAV 或 Ogg Opus。
	SampleRate = 16000
	// MaxDuration 是单次录音的最长时间, 语音识别单次最长 120 秒。
	MaxDuration = 120 * time.Second
	// MinDuration 以下的录音当作误触, 不保存。
	MinDuration = 500 * time.Millisecond
)

// ErrUnsupported 表示这个平台还不能录音。
var ErrUnsupported = errors.New("这个系统暂不支持录音")

// Recorder 是一次录音。
type Recorder interface {
	// Level 返回最近一段声音的音量 0~1。
	Level() float64
	// Elapsed 返回已经录了多久。
	Elapsed() time.Duration
	// Stop 结束录音, 返回 WAV 数据和时长。
	Stop() ([]byte, time.Duration, error)
	// Cancel 放弃录音。
	Cancel()
}

// EncodeWAV 把 16 位单声道 PCM 编码为 WAV, 与网页版 encodeWav 相同。
func EncodeWAV(pcm []byte, sampleRate int) []byte {
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	w(uint32(36 + len(pcm)))
	b.WriteString("WAVE")
	b.WriteString("fmt ")
	w(uint32(16))
	w(uint16(1)) // PCM
	w(uint16(1)) // 单声道
	w(uint32(sampleRate))
	w(uint32(sampleRate * 2))
	w(uint16(2))
	w(uint16(16))
	b.WriteString("data")
	w(uint32(len(pcm)))
	b.Write(pcm)
	return b.Bytes()
}

// level 返回 16 位 PCM 的音量 0~1(均方根, 放大后便于显示)。
func level(pcm []byte) float64 {
	n := len(pcm) / 2
	if n == 0 {
		return 0
	}
	var sum float64
	for i := 0; i < n; i++ {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[i*2:]))) / 32768
		sum += v * v
	}
	return math.Min(1, math.Sqrt(sum/float64(n))*4)
}

// ---------- DeepSeek 语音识别 ----------

// ASREndpoint 是 DeepSeek 语音识别的地址, 文档 https://api-docs.deepseek.com/guides/asr/
var ASREndpoint = "https://api.deepseek.com/v1/tools/asr"

// MaxAudioBytes 是识别的音频最大大小。
const MaxAudioBytes = 8 * 1024 * 1024

var asrMessages = map[int]string{
	400: "音频格式不支持",
	401: "API Key 无效, 请在设置中检查",
	402: "DeepSeek 账户余额不足",
	408: "上传超时, 请重试",
	413: "录音文件太大(最大 8 MB)",
	429: "请求太多, 请稍后重试",
	503: "识别服务繁忙, 请稍后重试",
	504: "识别超时, 请重试",
}

var asrClient = &http.Client{Timeout: 2 * time.Minute}

// Transcribe 返回识别出的文字(录音里没有说话时可能为空)。语言自动识别。
func Transcribe(ctx context.Context, wav []byte, apiKey, filename string) (string, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return "", errors.New("请先在设置中填写 DeepSeek API Key")
	}
	if len(wav) > MaxAudioBytes {
		return "", errors.New(asrMessages[413])
	}
	if filename == "" {
		filename = "speech.wav"
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	fw.Write(wav)
	mw.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ASREndpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := asrClient.Do(req)
	if err != nil {
		return "", errors.New("网络错误, 请重试")
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if msg, ok := asrMessages[resp.StatusCode]; ok {
			return "", errors.New(msg)
		}
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			Message string `json:"message"`
		}
		json.Unmarshal(data, &e)
		if e.Error.Message != "" {
			return "", errors.New(e.Error.Message)
		}
		if e.Message != "" {
			return "", errors.New(e.Message)
		}
		return "", fmt.Errorf("识别失败(%d)", resp.StatusCode)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", errors.New("识别失败")
	}
	return strings.TrimSpace(out.Text), nil
}

// Silence 返回一段静音的 WAV, 用于检测 API Key 是否可用。
func Silence(d time.Duration) []byte {
	return EncodeWAV(make([]byte, int(d.Seconds()*SampleRate)*2), SampleRate)
}
