package voice

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Windows 上通过 winmm 的 waveIn 接口录音(不需要 cgo): 系统的 wave mapper 把麦克风的
// 声音转换为 16kHz 单声道 16 位 PCM, 几个缓冲区轮流填充, 后台 goroutine 取出已填满的缓冲区。

var (
	winmm                 = syscall.NewLazyDLL("winmm.dll")
	waveInOpen            = winmm.NewProc("waveInOpen")
	waveInClose           = winmm.NewProc("waveInClose")
	waveInPrepareHeader   = winmm.NewProc("waveInPrepareHeader")
	waveInUnprepareHeader = winmm.NewProc("waveInUnprepareHeader")
	waveInAddBuffer       = winmm.NewProc("waveInAddBuffer")
	waveInStart           = winmm.NewProc("waveInStart")
	waveInStop            = winmm.NewProc("waveInStop")
	waveInReset           = winmm.NewProc("waveInReset")
)

const (
	waveMapper    = 0xFFFFFFFF
	waveFormatPCM = 1
	whdrDone      = 0x1
	bufferCount   = 8
	bufferBytes   = SampleRate * 2 / 10 // 100ms
)

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	CbSize         uint16
}

type waveHdr struct {
	Data          uintptr
	BufferLength  uint32
	BytesRecorded uint32
	User          uintptr
	Flags         uint32
	Loops         uint32
	Next          uintptr
	Reserved      uintptr
}

type winRecorder struct {
	handle  uintptr
	headers [bufferCount]*waveHdr
	buffers [bufferCount][]byte
	next    int
	start   time.Time

	mu       sync.Mutex
	pcm      []byte
	level    float64
	stopped  bool
	done     chan struct{}
	finished chan struct{}
}

func mmError(op string, r uintptr) error {
	if r == 0 {
		return nil
	}
	if op == "waveInOpen" && (r == 2 || r == 6) { // MMSYSERR_BADDEVICEID, MMSYSERR_NODRIVER
		return errors.New("没有找到可用的麦克风")
	}
	if op == "waveInOpen" && r == 4 { // MMSYSERR_ALLOCATED
		return errors.New("麦克风正在被其他程序使用")
	}
	return fmt.Errorf("%s 失败(%d)", op, r)
}

// Start 开始录音。
func Start() (Recorder, error) {
	wfx := waveFormatEx{
		FormatTag: waveFormatPCM, Channels: 1, SamplesPerSec: SampleRate,
		AvgBytesPerSec: SampleRate * 2, BlockAlign: 2, BitsPerSample: 16,
	}
	r := &winRecorder{done: make(chan struct{}), finished: make(chan struct{})}
	ret, _, _ := waveInOpen.Call(uintptr(unsafe.Pointer(&r.handle)), waveMapper, uintptr(unsafe.Pointer(&wfx)), 0, 0, 0)
	runtime.KeepAlive(&wfx)
	if err := mmError("waveInOpen", ret); err != nil {
		return nil, err
	}
	hdrSize := unsafe.Sizeof(waveHdr{})
	for i := range r.headers {
		r.buffers[i] = make([]byte, bufferBytes)
		h := &waveHdr{Data: uintptr(unsafe.Pointer(&r.buffers[i][0])), BufferLength: bufferBytes}
		r.headers[i] = h
		if ret, _, _ := waveInPrepareHeader.Call(r.handle, uintptr(unsafe.Pointer(h)), hdrSize); ret != 0 {
			r.close()
			return nil, mmError("waveInPrepareHeader", ret)
		}
		if ret, _, _ := waveInAddBuffer.Call(r.handle, uintptr(unsafe.Pointer(h)), hdrSize); ret != 0 {
			r.close()
			return nil, mmError("waveInAddBuffer", ret)
		}
	}
	if ret, _, _ := waveInStart.Call(r.handle); ret != 0 {
		r.close()
		return nil, mmError("waveInStart", ret)
	}
	r.start = time.Now()
	go r.loop()
	return r, nil
}

// collect 取出按顺序已经填满的缓冲区, requeue 时放回去继续录。
func (r *winRecorder) collect(requeue bool) {
	hdrSize := unsafe.Sizeof(waveHdr{})
	for i := 0; i < bufferCount; i++ {
		h := r.headers[r.next]
		// 由录音线程写入, 这里只读取标志
		if atomic.LoadUint32(&h.Flags)&whdrDone == 0 {
			return
		}
		data := r.buffers[r.next][:h.BytesRecorded]
		r.mu.Lock()
		r.pcm = append(r.pcm, data...)
		if len(data) > 0 {
			r.level = level(data)
		}
		r.mu.Unlock()
		if requeue {
			h.Flags &^= whdrDone
			h.BytesRecorded = 0
			waveInAddBuffer.Call(r.handle, uintptr(unsafe.Pointer(h)), hdrSize)
		}
		r.next = (r.next + 1) % bufferCount
	}
}

func (r *winRecorder) loop() {
	defer close(r.finished)
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-r.done:
			return
		case <-t.C:
			r.collect(true)
		}
	}
}

func (r *winRecorder) Level() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.level
}

func (r *winRecorder) Elapsed() time.Duration { return time.Since(r.start) }

func (r *winRecorder) finish() []byte {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return nil
	}
	r.stopped = true
	r.mu.Unlock()
	close(r.done)
	<-r.finished
	waveInStop.Call(r.handle)
	waveInReset.Call(r.handle) // 把正在填充的缓冲区标记为完成
	r.collect(false)
	r.close()
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pcm
}

func (r *winRecorder) close() {
	hdrSize := unsafe.Sizeof(waveHdr{})
	for _, h := range r.headers {
		if h != nil {
			waveInUnprepareHeader.Call(r.handle, uintptr(unsafe.Pointer(h)), hdrSize)
		}
	}
	waveInClose.Call(r.handle)
	runtime.KeepAlive(r)
}

func (r *winRecorder) Stop() ([]byte, time.Duration, error) {
	pcm := r.finish()
	if pcm == nil {
		return nil, 0, errors.New("录音已结束")
	}
	d := time.Duration(len(pcm)/2) * time.Second / SampleRate
	return EncodeWAV(pcm, SampleRate), d, nil
}

func (r *winRecorder) Cancel() { r.finish() }

// Supported 返回这个平台能否录音。
func Supported() bool { return winmm.Load() == nil }
