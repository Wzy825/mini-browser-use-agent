package cdp

import (
	"context"
	"fmt"
	"time"

	"github.com/gorilla/websocket"
)

// Dial 建立连接并启动唯一的读循环。
// 连不上时返回原始错误——分类（DNS/TLS/超时）属业务层，不放进协议层。
func Dial(ctx context.Context, wsURL string) (*Client, error) {
	d := websocket.Dialer{HandshakeTimeout: dialTimeout}
	conn, resp, err := d.DialContext(ctx, wsURL, nil)
	if err != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		return nil, err
	}
	conn.SetReadLimit(readLimit)

	// 四个 map 必须全部初始化：漏一个就是 panic: assignment to entry in nil map
	c := &Client{
		ws:       conn,
		pending:  map[int64]chan Frame{},
		handlers: map[string][]Handler{},
		queues:   map[string]chan Frame{},
		dropped:  map[string]int64{},
		done:     make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

// Close 幂等：调多少次都安全。
// ① 记下退出原因 ② close(done) 唤醒所有等待者 ③ 关掉 socket 让读循环退出。
func (c *Client) Close() error {
	c.shutdown(ErrConnClosed)
	return nil
}

// Err 返回读循环退出的原因（正常 Close 之后就是 ErrConnClosed）。
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.readErr
}

func (c *Client) write(f Frame) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
	if err := c.ws.WriteJSON(f); err != nil {
		return fmt.Errorf("cdp 写 %s 失败: %w", f.Method, err)
	}
	return nil
}

func (c *Client) readLoop() {
	for {
		var f Frame
		if err := c.ws.ReadJSON(&f); err != nil {
			c.shutdown(err) // 不是直接 return：要先叫醒所有在等的人
			return
		}

		if f.ID != 0 {
			// 回信：槽位可能已被超时的调用方摘掉，
			// select+default 既不 panic，也不会卡住读循环
			c.mu.Lock()
			ch := c.pending[f.ID]
			c.mu.Unlock()
			if ch != nil {
				select {
				case ch <- f:
				default:
				}
			}
			continue
		}

		c.enqueue(f)
	}
}

// shutdown 只执行一次（sync.Once），这是"重复 Close 不 panic"的关键。
func (c *Client) shutdown(err error) {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.readErr = err
		c.mu.Unlock()

		close(c.done)    // 广播：所有 <-c.done 的等待者立刻醒来
		_ = c.ws.Close() // 踢醒卡在 ReadJSON 上的读循环
	})
}
