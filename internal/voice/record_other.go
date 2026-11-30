//go:build !windows

package voice

// Start 开始录音。macOS 和 Linux 上暂不支持(mygo 还没有麦克风接口)。
func Start() (Recorder, error) { return nil, ErrUnsupported }

// Supported 返回这个平台能否录音。
func Supported() bool { return false }
