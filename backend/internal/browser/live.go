package browser

import "time"

// LiveFrame 一帧画面：JPEG 字节 + 采集时刻。
type LiveFrame struct {
	JPG      []byte
	Captured time.Time
}

func (s *Session) SubscribeLive() chan LiveFrame {
	ch := make(chan LiveFrame, 8)
	s.liveMu.Lock()
	if s.liveSubs == nil {
		s.liveSubs = map[chan LiveFrame]struct{}{}
	}
	s.liveSubs[ch] = struct{}{}
	s.liveMu.Unlock()
	return ch
}

func (s *Session) UnsubscribeLive(ch chan LiveFrame) {
	s.liveMu.Lock()
	delete(s.liveSubs, ch)
	s.liveMu.Unlock()
}

func (s *Session) broadcastFrame(jpg []byte, captured time.Time) {
	f := LiveFrame{JPG: jpg, Captured: captured}
	s.liveMu.Lock()
	s.lastFrame = &f
	for ch := range s.liveSubs {
		select {
		case ch <- f:
		default: // 慢观看者丢帧，不阻塞事件循环
		}
	}
	s.liveMu.Unlock()
}

// LastFrame 返回最近一帧（首帧补发 / 保活用）。
func (s *Session) LastFrame() (LiveFrame, bool) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.lastFrame == nil {
		return LiveFrame{}, false
	}
	return *s.lastFrame, true
}

// ClearLastFrame 切页时清掉旧画面，避免重连看到上一页。
func (s *Session) ClearLastFrame() {
	s.liveMu.Lock()
	s.lastFrame = nil
	s.liveMu.Unlock()
}
