package browser

// 实时画面：把 Page.screencastFrame 的帧广播给所有 ws 观看者。

func (s *Session) SubscribeLive() chan string {
	ch := make(chan string, 8)
	s.liveMu.Lock()
	if s.liveSubs == nil {
		s.liveSubs = map[chan string]struct{}{}
	}
	s.liveSubs[ch] = struct{}{}
	s.liveMu.Unlock()
	return ch
}

func (s *Session) UnsubscribeLive(ch chan string) {
	s.liveMu.Lock()
	delete(s.liveSubs, ch)
	s.liveMu.Unlock()
}

func (s *Session) broadcastFrame(data string) {
	s.liveMu.Lock()
	for ch := range s.liveSubs {
		select {
		case ch <- data: // 有缓冲 8
		default: // 观看者慢就丢这一帧，绝不阻塞事件循环
		}
	}
	s.liveMu.Unlock()
}
