package voice

import (
	"os"
	"testing"
	"time"
)

// 需要麦克风: NENO_MIC_TEST=1 go test ./internal/voice -run Record
func TestRecord(t *testing.T) {
	if os.Getenv("NENO_MIC_TEST") == "" {
		t.Skip("设置 NENO_MIC_TEST=1 测试麦克风")
	}
	r, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	t.Logf("level %.3f elapsed %v", r.Level(), r.Elapsed())
	wav, d, err := r.Stop()
	if err != nil {
		t.Fatal(err)
	}
	if d < time.Second || len(wav) < 44+SampleRate*2 {
		t.Fatalf("duration %v, %d bytes", d, len(wav))
	}
	t.Logf("recorded %v, %d bytes", d, len(wav))
}

func TestEncodeWAV(t *testing.T) {
	w := Silence(time.Second)
	if len(w) != 44+SampleRate*2 || string(w[:4]) != "RIFF" || string(w[8:12]) != "WAVE" {
		t.Fatal("bad wav")
	}
}
