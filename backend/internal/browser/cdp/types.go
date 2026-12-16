package cdp

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	MaxPending     = 256 // 同时挂起的命令上限，满了直接拒，避免信箱变内存泄漏
	EventQueueSize = 256 // 每个 session 的事件队列长度，满了丢最旧

	writeTimeout = 5 * time.Second  // 单条命令写 socket 的超时
	dialTimeout  = 10 * time.Second // 握手超时
	readLimit    = 32 << 20         // 单条消息上限，screencastFrame 可能上 MB
)

var (
	ErrConnClosed     = errors.New("cdp: connection closed")
	ErrTooManyPending = errors.New("cdp: too many pending commands")
)

type Frame struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Error     *Error          `json:"error,omitempty"`
}
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("cdp:%d %s", e.Code, e.Message)
}

type Client struct {
	ws *websocket.Conn

	writeMu sync.Mutex
	mu      sync.Mutex

	id      int64
	pending map[int64]chan Frame

	handlers map[string][]Handler
	queues   map[string]chan Frame

	done      chan struct{}
	closeOnce sync.Once

	readErr error
	dropped map[string]int64
}
type Handler func(sessionID string, params json.RawMessage)
