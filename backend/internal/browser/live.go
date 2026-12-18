package browser

func (s *Session) SubscribeLive() chan []byte {
	ch := make(chan []byte, 8)
	s.liveMu.Lock()
	if s.liveSubs == nil {
		s.liveSubs = map[chan []byte]struct{}{}
	}
	s.liveSubs[ch] = struct{}{}
	s.liveMu.Unlock()
	return ch
}

func (s *Session) UnsubscribeLive(ch chan []byte) {
	s.liveMu.Lock()
	delete(s.liveSubs, ch)
	s.liveMu.Unlock()
}

func (s *Session) broadcastFrame(jpg []byte) {
	s.liveMu.Lock()
	s.lastFrame = jpg
	for ch := range s.liveSubs {
		select {
		case ch <- jpg:
		default:
		}
	}
	s.liveMu.Unlock()

}
func (s *Session) LastFrame() []byte {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	return s.lastFrame
}
