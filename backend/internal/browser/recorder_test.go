package browser

import (
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func TestGIFKeepsTimelineAfterSampling(t *testing.T) {
	var frame bytes.Buffer
	if err := jpeg.Encode(&frame, image.NewGray(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	// 151 帧触发隔帧采样，最后一帧仍只占 250 ms。
	frames := make([][]byte, 151)
	for i := range frames {
		frames[i] = frame.Bytes()
	}
	dir := t.TempDir()
	rec, err := encodeGIF(frames, dir)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, rec.File))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	g, err := gif.DecodeAll(f)
	if err != nil {
		t.Fatal(err)
	}
	var duration int
	for _, delay := range g.Delay {
		duration += delay
	}
	if duration != 3775 || g.Delay[len(g.Delay)-1] != 25 {
		t.Fatalf("expected 37.75 s with last frame 250 ms, got %d and %d centiseconds", duration, g.Delay[len(g.Delay)-1])
	}
}
