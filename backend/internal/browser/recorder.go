package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	recordingFPS       = 4
	recordingMaxFrames = 600
	recordingMaxBytes  = 64 << 20
)

// SessionRecording 一次会话产出的录像。
type SessionRecording struct {
	File      string
	Format    string // mp4 | gif
	StartedAt time.Time
	EndedAt   time.Time
	Size      int64
}

func (s *Session) startRecording() {
	s.recMu.Lock()
	if s.recStop != nil {
		s.recMu.Unlock()
		return
	}
	s.recStart = time.Now()
	s.recStop = make(chan struct{})
	s.recDone = make(chan struct{})
	s.recMu.Unlock()
	go s.recordingLoop()
}

func (s *Session) recordingLoop() {
	defer close(s.recDone)
	tk := time.NewTicker(time.Second / recordingFPS)
	defer tk.Stop()
	baseCtx, cancelLoop := context.WithCancel(context.Background())
	defer cancelLoop()
	go func() {
		select {
		case <-s.recStop:
			cancelLoop()
		case <-baseCtx.Done():
		}
	}()
	total := 0
	// 采样首帧；只读任务可能在一帧内结束。
	// 首帧不可被停止信号取消：短任务（建会话→observe→立即停）也至少采到一帧；
	// 后续帧才跟随 recStop 取消。
	for first := true; s.State() == SessionRunning; first = false {
		parent := baseCtx
		if first {
			parent = context.Background()
		}
		ctx, cancel := context.WithTimeout(parent, 2*time.Second)
		jpg, err := s.CaptureScreenshot(ctx)
		cancel()
		if err == nil && len(jpg) > 0 {
			if total+len(jpg) >= recordingMaxBytes {
				return
			}
			s.recMu.Lock()
			s.recFrames = append(s.recFrames, jpg)
			full := len(s.recFrames) >= recordingMaxFrames
			s.recMu.Unlock()
			total += len(jpg)
			if full {
				return
			}
		}
		select {
		case <-s.recStop:
			return
		case <-tk.C:
		}
	}
}

// takeRecording 停抓帧并取出帧与起点（不编码）——必须在关 CDP 之前调用。
func (s *Session) takeRecording() ([][]byte, time.Time, bool) {
	s.recMu.Lock()
	stop, done := s.recStop, s.recDone
	s.recMu.Unlock()
	if stop == nil {
		return nil, time.Time{}, false
	}
	close(stop)
	<-done
	s.recMu.Lock()
	s.recStop = nil
	frames := s.recFrames
	started := s.recStart
	s.recMu.Unlock()
	if len(frames) == 0 {
		return nil, started, false
	}
	return frames, started, true
}

// encodeRecordingAsync 后台编码并写入 recResult；返回完成信号。
func (s *Session) encodeRecordingAsync(frames [][]byte, started time.Time) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		dir := s.SessionArtifactsDir()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return
		}
		rec, err := encodeRecording(frames, dir)
		if err != nil {
			return
		}
		rec.StartedAt = started
		rec.EndedAt = time.Now()
		s.recMu.Lock()
		s.recResult = &rec
		s.recMu.Unlock()
	}()
	return done
}

// Recording 返回已完成的录像（在 Stop 之后有效）。
func (s *Session) Recording() (SessionRecording, bool) {
	s.recMu.Lock()
	defer s.recMu.Unlock()
	if s.recResult == nil {
		return SessionRecording{}, false
	}
	return *s.recResult, true
}

func encodeRecording(frames [][]byte, dir string) (SessionRecording, error) {
	if bin := ffmpegPath(); bin != "" {
		if rec, err := encodeWithFFmpeg(bin, frames, dir); err == nil {
			return rec, nil
		}
	}
	return encodeGIF(frames, dir)
}

func ffmpegPath() string {
	if v := strings.TrimSpace(os.Getenv("MBA_FFMPEG")); v != "" {
		return v
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	return ""
}

func encodeWithFFmpeg(bin string, frames [][]byte, dir string) (SessionRecording, error) {
	tmp, err := os.MkdirTemp("", "mba-rec-*")
	if err != nil {
		return SessionRecording{}, err
	}
	defer os.RemoveAll(tmp)
	for i, f := range frames {
		name := filepath.Join(tmp, fmt.Sprintf("f%06d.jpg", i))
		if err := os.WriteFile(name, f, 0o644); err != nil {
			return SessionRecording{}, err
		}
	}
	outName := "recording.mp4"
	outPath := filepath.Join(dir, outName)
	cmd := exec.Command(bin,
		"-y", "-loglevel", "error",
		"-framerate", strconv.Itoa(recordingFPS),
		"-i", filepath.Join(tmp, "f%06d.jpg"),
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-movflags", "+faststart",
		outPath,
	)
	if err := cmd.Run(); err != nil {
		return SessionRecording{}, err
	}
	info, err := os.Stat(outPath)
	if err != nil {
		return SessionRecording{}, err
	}
	return SessionRecording{File: outName, Format: "mp4", Size: info.Size()}, nil
}

func encodeGIF(frames [][]byte, dir string) (SessionRecording, error) {
	const limit = 150
	stride := max(1, (len(frames)+limit-1)/limit)
	g := &gif.GIF{}
	for i := 0; i < len(frames); i += stride {
		img, err := jpeg.Decode(bytes.NewReader(frames[i]))
		if err != nil {
			return SessionRecording{}, fmt.Errorf("decode recording frame %d: %w", i, err)
		}
		small := scaleToFit(img, 720, 450)
		pal := image.NewPaletted(small.Bounds(), palette.Plan9)
		draw.FloydSteinberg.Draw(pal, pal.Bounds(), small, image.Point{})
		g.Image = append(g.Image, pal)
		// GIF 以百分之一秒计时。抽帧只降低画面频率，不能缩短时间轴。
		span := min(stride, len(frames)-i)
		g.Delay = append(g.Delay, span*100/recordingFPS)
	}
	if len(g.Image) == 0 {
		return SessionRecording{}, errors.New("no frames")
	}
	outName := "recording.gif"
	outPath := filepath.Join(dir, outName)
	f, err := os.Create(outPath)
	if err != nil {
		return SessionRecording{}, err
	}
	if err := gif.EncodeAll(f, g); err != nil {
		f.Close()
		os.Remove(outPath)
		return SessionRecording{}, err
	}
	if err := f.Close(); err != nil {
		return SessionRecording{}, err
	}
	info, err := os.Stat(outPath)
	if err != nil {
		return SessionRecording{}, err
	}
	return SessionRecording{File: outName, Format: "gif", Size: info.Size()}, nil
}

func scaleToFit(src image.Image, maxW, maxH int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW && h <= maxH {
		return src
	}
	f := 1
	if w > maxW {
		f = (w + maxW - 1) / maxW
	}
	if h > maxH {
		if fh := (h + maxH - 1) / maxH; fh > f {
			f = fh
		}
	}
	nw, nh := w/f, h/f
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			dst.Set(x, y, src.At(b.Min.X+x*f, b.Min.Y+y*f))
		}
	}
	return dst
}
