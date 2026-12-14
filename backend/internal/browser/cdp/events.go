package cdp

import (
	"log"
)

func (c *Client) On(method string, h Handler) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.handlers[method] = append(c.handlers[method], h)
}
func (c *Client) enqueue(f Frame) {
	c.mu.Lock()
	q, ok := c.queues[f.SessionID]
	if !ok {
		q = make(chan Frame, EventQueueSize) // 注意是 =，不是 :=
		c.queues[f.SessionID] = q
		go c.sessionLoop(f.SessionID, q)
	}
	c.mu.Unlock()

	// 先尝试正常入队
	select {
	case q <- f:
		return
	default:
	}

	// 只有队列满了才丢最旧、保最新
	select {
	case <-q:
	default:
	}
	c.mu.Lock()
	c.dropped[f.SessionID]++
	c.mu.Unlock()
	select {
	case q <- f:
	default:
	}
}
func (c *Client) sessionLoop(sessionID string, q chan Frame) {
	for {
		select {
		case f := <-q:
			c.invoke(sessionID, f)
		case <-c.done:
			return
		}
	}
}
func (c *Client) invoke(sessionID string, f Frame) {
	c.mu.Lock()
	hs := c.handlers[f.Method]
	c.mu.Unlock()

	for _, h := range hs {
		// 单个 handler panic 不能带走消费协程，否则该 session 从此不再收事件
		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("cdp: handler %s panic: %v", f.Method, r)
				}
			}()
			h(sessionID, f.Params)
		}()
	}
}
