package cdp

import (
	"context"
	"encoding/json"
	"fmt"
)

// Call 是唯一的命令出口。
//
//	sessionID 为空 = browser 级命令
//	sessionID 非空 = 该页面会话级命令（扁平模式）
//
// ctx 必须带超时：导航类 30s、查询类 5s，别一律 10s。
func (c *Client) Call(ctx context.Context, sessionID, method string, params, out any) error {
	// ① 占格子（顺手检查挂起上限）
	c.mu.Lock()
	if len(c.pending) >= MaxPending {
		c.mu.Unlock()
		return ErrTooManyPending
	}
	c.id++
	id := c.id
	ch := make(chan Frame, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	// ② 用完还格子（成功/失败/超时都走这里）
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	// ③ 参数转原始 JSON
	var raw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		raw = b
	}

	// ④ 发
	if err := c.write(Frame{ID: id, Method: method, Params: raw, SessionID: sessionID}); err != nil {
		// 写的时候连接可能已经断了 —— 归一成 ErrConnClosed
		select {
		case <-c.done:
			return fmt.Errorf("cdp %s: %w", method, ErrConnClosed)
		default:
		}
		return err
	}

	// ⑤ 等自己那条回信
	select {
	case f := <-ch:
		if f.Error != nil {
			return f.Error // 保留 CDP 原始 code
		}
		if out != nil && len(f.Result) > 0 {
			return json.Unmarshal(f.Result, out)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("cdp %s: %w", method, ctx.Err())
	case <-c.done:
		return fmt.Errorf("cdp %s: %w", method, ErrConnClosed)
	}
}
