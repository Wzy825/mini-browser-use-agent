package browser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"math"
	"strings"
	"time"
)

// ── 协议 ──────────────────────────────────────────────────

// InputMessage 是前端通过 /live ws 上行的键鼠/控制消息。
type InputMessage struct {
	Type      string  `json:"type"`    // mouse|wheel|keyboard|text|input|control
	Action    string  `json:"action"`  // move|down|up|takeover|release|reset
	X         float64 `json:"x"`       // 0~1 归一化
	Y         float64 `json:"y"`       // 0~1
	Buttons   int     `json:"buttons"` // CDP 位掩码：1 左 2 右 4 中
	Button    string  `json:"button"`  // left|right|middle
	DeltaX    float64 `json:"deltaX"`
	DeltaY    float64 `json:"deltaY"`
	Modifiers int     `json:"modifiers"` // alt=1 ctrl=2 meta=4 shift=8
	Key       string  `json:"key"`
	Code      string  `json:"code"`
	Text      string  `json:"text"`
	UserID    string  `json:"user_id"`
	Seq       int64   `json:"seq"`
}

// InputReply 是回给该连接的文本消息。
type InputReply struct {
	Type    string `json:"type"` // input_error|control|control_error
	Seq     int64  `json:"seq,omitempty"`
	Action  string `json:"action,omitempty"` // taken|released
	Holder  string `json:"holder,omitempty"`
	Conn    string `json:"conn,omitempty"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

func (r InputReply) JSON() []byte {
	b, _ := json.Marshal(r)
	return b
}

// Lease 是会话的控制权租约：谁在操作 + 哪个 ws 连接。
type Lease struct {
	Holder string // "agent" 或 "human:<userId>"
	ConnID string
	Since  time.Time
}

func NewConnID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "c_" + hex.EncodeToString(b[:])
}

func replyErr(seq int64, code, msg string) *InputReply {
	return &InputReply{Type: "input_error", Seq: seq, Code: code, Message: msg}
}

func (s *Session) Holder() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.lease.Holder == "" {
		return HolderAgent
	}
	return s.lease.Holder
}

func (s *Session) isHumanHolder(connID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lease.ConnID == connID && strings.HasPrefix(s.lease.Holder, HolderHumanPrefix)
}

// Takeover 把控制权交给这个 ws 连接对应的用户。
// Takeover 把控制权交给这个 ws 连接对应的用户。与 Agent 动作/键鼠共用 inputMu。
func (s *Session) Takeover(connID, userID string) *InputReply {
	if s.State() != SessionRunning {
		return &InputReply{Type: "control_error", Code: ErrSessionNotReady, Message: "会话不在运行中"}
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return &InputReply{Type: "control_error", Code: ErrInvalidInput, Message: "user_id 必填"}
	}

	s.inputMu.Lock()
	defer s.inputMu.Unlock()

	s.mu.Lock()
	holder := HumanHolder(userID)
	if strings.HasPrefix(s.lease.Holder, HolderHumanPrefix) {
		if s.lease.ConnID == connID && s.lease.Holder == holder {
			s.mu.Unlock()
			return &InputReply{Type: "control", Action: "taken", Holder: holder, Conn: connID}
		}
		cur := s.lease.Holder
		s.mu.Unlock()
		return &InputReply{Type: "control_error", Code: ErrLeaseHeld,
			Message: "控制权在 " + cur, Holder: cur}
	}
	s.lease = Lease{Holder: holder, ConnID: connID, Since: time.Now()}
	s.mu.Unlock()

	s.invalidateElements() // 接管后 Agent 的旧编号作废
	return &InputReply{Type: "control", Action: "taken", Holder: holder, Conn: connID}
}

// Release 由当前持有连接归还控制权；归还后清空元素编号，让 Agent 重新 observe。
// Release 由当前持有连接归还控制权；归还前先松开按键，归还后清空元素编号。
func (s *Session) Release(ctx context.Context, connID string) *InputReply {
	s.inputMu.Lock()
	defer s.inputMu.Unlock()

	s.mu.Lock()
	if !strings.HasPrefix(s.lease.Holder, HolderHumanPrefix) {
		s.mu.Unlock()
		return &InputReply{Type: "control", Action: "released", Holder: HolderAgent}
	}
	if s.lease.ConnID != connID {
		holder := s.lease.Holder
		s.mu.Unlock()
		return &InputReply{Type: "control_error", Code: ErrLeaseHeld,
			Message: "控制权不在这个连接（当前: " + holder + "）", Holder: holder}
	}
	s.mu.Unlock()

	// 归还前先松开按键/鼠标，再交还控制权
	s.releaseInputsLocked(ctx, connID)

	s.mu.Lock()
	s.lease = Lease{Holder: HolderAgent, Since: time.Now()}
	s.mu.Unlock()
	s.invalidateElements()
	return &InputReply{Type: "control", Action: "released", Holder: HolderAgent}
}

// ReleaseConn 在 ws 断开/退出时调用：松开该连接的按键；若是持有者则归还控制权。
func (s *Session) ReleaseConn(ctx context.Context, connID string) {
	s.inputMu.Lock()
	defer s.inputMu.Unlock()

	s.releaseInputsLocked(ctx, connID)

	s.mu.Lock()
	wasHolder := s.lease.ConnID == connID && strings.HasPrefix(s.lease.Holder, HolderHumanPrefix)
	if wasHolder {
		s.lease = Lease{Holder: HolderAgent, Since: time.Now()}
	}
	s.mu.Unlock()
	if wasHolder {
		s.invalidateElements()
	}
}

func (s *Session) invalidateElements() {
	s.obsMu.Lock()
	s.elemByID = map[string]int{}
	s.elemAt = time.Time{}
	s.obsMu.Unlock()
}

// HandleWSMessage 处理一条上行文本消息；返回要回给该连接的回复（nil = 成功无需回）。
func (s *Session) HandleWSMessage(ctx context.Context, connID string, raw []byte) *InputReply {
	var m InputMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return replyErr(0, ErrInvalidInput, "消息不是合法 JSON")
	}

	if m.Type == "control" {
		switch m.Action {
		case "takeover":
			r := s.Takeover(connID, m.UserID)
			r.Seq = m.Seq
			return r
		case "release":
			r := s.Release(ctx, connID)
			r.Seq = m.Seq
			return r
		default:
			return replyErr(m.Seq, ErrInvalidInput, "未知 control 动作: "+m.Action)
		}
	}

	// reset 不归还租约，也不要求持有人校验（失焦/断线都要能松开按键）
	if m.Type == "input" && m.Action == "reset" {
		s.ReleaseInputs(ctx, connID)
		return nil
	}

	if s.State() != SessionRunning {
		return replyErr(m.Seq, ErrSessionNotReady, "会话不在运行中")
	}

	// 键鼠事件与 Agent 动作串行；租约检查放在锁内，避免与 takeover/release 竞态
	s.inputMu.Lock()
	defer s.inputMu.Unlock()
	if !s.isHumanHolder(connID) {
		return replyErr(m.Seq, ErrLeaseHeld, "控制权不在本连接（当前: "+s.Holder()+"）")
	}

	switch m.Type {
	case "mouse":
		return s.handleMouse(ctx, connID, m)
	case "wheel":
		return s.handleWheel(ctx, m)
	case "keyboard":
		return s.handleKeyboard(ctx, connID, m)
	case "text":
		return s.handleText(ctx, m)
	case "input":
		return replyErr(m.Seq, ErrInvalidInput, "未知 input 动作: "+m.Action)
	default:
		return replyErr(m.Seq, ErrInvalidInput, "未知消息类型: "+m.Type)
	}
}

// toViewportPoint 把归一化坐标换成实际视口坐标（CSS 像素）。
func (s *Session) toViewportPoint(m InputMessage) (int, int, *InputReply) {
	if math.IsNaN(m.X) || math.IsNaN(m.Y) || m.X < 0 || m.X > 1 || m.Y < 0 || m.Y > 1 {
		return 0, 0, replyErr(m.Seq, ErrInvalidInput, "x/y 必须在 0~1 之间")
	}
	w, h := s.Viewport.W, s.Viewport.H
	if w <= 0 {
		w = DefaultViewportW
	}
	if h <= 0 {
		h = DefaultViewportH
	}
	x := int(math.Round(m.X * float64(w)))
	y := int(math.Round(m.Y * float64(h)))
	if x >= w {
		x = w - 1
	}
	if y >= h {
		y = h - 1
	}
	return x, y, nil
}

func (s *Session) handleMouse(ctx context.Context, connID string, m InputMessage) *InputReply {
	x, y, bad := s.toViewportPoint(m)
	if bad != nil {
		return bad
	}
	var typ string
	switch m.Action {
	case "move":
		typ = "mouseMoved"
	case "down":
		typ = "mousePressed"
	case "up":
		typ = "mouseReleased"
	default:
		return replyErr(m.Seq, ErrInvalidInput, "未知鼠标动作: "+m.Action)
	}
	btn := m.Button
	if btn == "" {
		btn = "left"
	}
	if typ == "mouseMoved" {
		btn = "none"
	}

	s.mu.Lock()
	if s.lastPos == nil {
		s.lastPos = map[string][2]float64{}
	}
	s.lastPos[connID] = [2]float64{float64(x), float64(y)}
	if m.Action == "down" {
		if s.pressedButtons == nil {
			s.pressedButtons = map[string]map[string]bool{}
		}
		if s.pressedButtons[connID] == nil {
			s.pressedButtons[connID] = map[string]bool{}
		}
		s.pressedButtons[connID][btn] = true
	} else if m.Action == "up" {
		if s.pressedButtons[connID] != nil {
			delete(s.pressedButtons[connID], btn)
		}
	}
	s.mu.Unlock()

	params := map[string]any{
		"type": typ, "x": x, "y": y,
		"button": btn, "buttons": m.Buttons, "modifiers": m.Modifiers,
	}
	if typ != "mouseMoved" {
		params["clickCount"] = 1
	}
	if err := s.cdp.Call(ctx, s.pageSID, "Input.dispatchMouseEvent", params, nil); err != nil {
		return replyErr(m.Seq, ErrInvalidInput, "派发鼠标事件失败: "+err.Error())
	}
	return nil
}

func (s *Session) handleWheel(ctx context.Context, m InputMessage) *InputReply {
	x, y, bad := s.toViewportPoint(m)
	if bad != nil {
		return bad
	}
	if err := s.cdp.Call(ctx, s.pageSID, "Input.dispatchMouseEvent", map[string]any{
		"type": "mouseWheel", "x": x, "y": y,
		"deltaX": m.DeltaX, "deltaY": m.DeltaY, "modifiers": m.Modifiers,
	}, nil); err != nil {
		return replyErr(m.Seq, ErrInvalidInput, "派发滚轮失败: "+err.Error())
	}
	return nil
}

func (s *Session) handleKeyboard(ctx context.Context, connID string, m InputMessage) *InputReply {
	if m.Action != "down" && m.Action != "up" {
		return replyErr(m.Seq, ErrInvalidInput, "未知键盘动作: "+m.Action)
	}
	vk := virtualKey(m.Key, m.Code)
	key := m.Key
	if key == "" {
		key = keyFromCode(m.Code)
	}
	params := map[string]any{
		"key": key, "code": m.Code, "modifiers": m.Modifiers,
		"windowsVirtualKeyCode": vk, "nativeVirtualKeyCode": vk,
	}
	id := m.Key + "\x00" + m.Code
	if m.Action == "down" {
		text := keyText(key)
		if m.Modifiers&(2|1) != 0 {
			text = ""
		}
		if text != "" {
			params["type"] = "keyDown"
			params["text"] = text
		} else {
			params["type"] = "rawKeyDown"
		}
		s.mu.Lock()
		if s.pressedKeys == nil {
			s.pressedKeys = map[string]map[string]bool{}
		}
		if s.pressedKeys[connID] == nil {
			s.pressedKeys[connID] = map[string]bool{}
		}
		s.pressedKeys[connID][id] = true
		s.mu.Unlock()
	} else {
		params["type"] = "keyUp"
		s.mu.Lock()
		if s.pressedKeys[connID] != nil {
			delete(s.pressedKeys[connID], id)
		}
		s.mu.Unlock()
	}
	if err := s.cdp.Call(ctx, s.pageSID, "Input.dispatchKeyEvent", params, nil); err != nil {
		return replyErr(m.Seq, ErrInvalidInput, "派发键盘事件失败: "+err.Error())
	}
	return nil
}

func (s *Session) handleText(ctx context.Context, m InputMessage) *InputReply {
	if m.Text == "" {
		return replyErr(m.Seq, ErrInvalidInput, "text 不能为空")
	}
	if err := s.cdp.Call(ctx, s.pageSID, "Input.insertText", map[string]any{"text": m.Text}, nil); err != nil {
		return replyErr(m.Seq, ErrInvalidInput, "输入文本失败: "+err.Error())
	}
	return nil
}

// / ReleaseInputs 松开某个连接还按着的键/鼠标按钮（reset 或断线时调用）。
func (s *Session) ReleaseInputs(ctx context.Context, connID string) {
	s.inputMu.Lock()
	defer s.inputMu.Unlock()
	s.releaseInputsLocked(ctx, connID)
}

// releaseInputsLocked 同上，但调用方必须已持有 inputMu。
func (s *Session) releaseInputsLocked(ctx context.Context, connID string) {
	s.mu.Lock()
	keys := s.pressedKeys[connID]
	buttons := s.pressedButtons[connID]
	pos := s.lastPos[connID]
	delete(s.pressedKeys, connID)
	delete(s.pressedButtons, connID)
	s.mu.Unlock()

	if s.cdp == nil {
		return
	}
	for id := range keys {
		key, code := splitKeyID(id)
		vk := virtualKey(key, code)
		_ = s.cdp.Call(ctx, s.pageSID, "Input.dispatchKeyEvent", map[string]any{
			"type": "keyUp", "key": key, "code": code,
			"windowsVirtualKeyCode": vk, "nativeVirtualKeyCode": vk,
		}, nil)
	}
	for btn := range buttons {
		_ = s.cdp.Call(ctx, s.pageSID, "Input.dispatchMouseEvent", map[string]any{
			"type": "mouseReleased", "x": pos[0], "y": pos[1],
			"button": btn, "buttons": 0, "clickCount": 1,
		}, nil)
	}
}

// ── 键盘映射 ──────────────────────────────────────────────

func keyText(key string) string {
	switch key {
	case "Enter":
		return "\r"
	case "Tab":
		return "\t"
	case " ":
		return " "
	}
	if len([]rune(key)) == 1 {
		return key
	}
	return ""
}

func virtualKey(key, code string) int {
	if vk := vkByName(key); vk != 0 {
		return vk
	}
	return vkByCode(code)
}

func vkByName(k string) int {
	switch k {
	case "Enter":
		return 13
	case "Tab":
		return 9
	case "Escape":
		return 27
	case "Backspace":
		return 8
	case "Delete":
		return 46
	case " ":
		return 32
	case "ArrowLeft":
		return 37
	case "ArrowUp":
		return 38
	case "ArrowRight":
		return 39
	case "ArrowDown":
		return 40
	case "Home":
		return 36
	case "End":
		return 35
	case "PageUp":
		return 33
	case "PageDown":
		return 34
	case "Insert":
		return 45
	case "Shift":
		return 16
	case "Control":
		return 17
	case "Alt":
		return 18
	case "Meta":
		return 91
	}
	if len(k) == 1 {
		r := []rune(k)[0]
		if r >= 'a' && r <= 'z' {
			return int(r - 32)
		}
		if r >= 'A' && r <= 'Z' {
			return int(r)
		}
		if r >= '0' && r <= '9' {
			return int(r)
		}
	}
	return 0
}

func vkByCode(code string) int {
	if len(code) == 4 && strings.HasPrefix(code, "Key") {
		c := code[3]
		if c >= 'A' && c <= 'Z' {
			return int(c)
		}
	}
	if len(code) == 6 && strings.HasPrefix(code, "Digit") {
		if code[5] >= '0' && code[5] <= '9' {
			return int(code[5])
		}
	}
	if strings.HasPrefix(code, "F") {
		n := 0
		ok := len(code) > 1
		for _, c := range code[1:] {
			if c < '0' || c > '9' {
				ok = false
				break
			}
			n = n*10 + int(c-'0')
		}
		if ok && n >= 1 && n <= 12 {
			return 111 + n
		}
	}
	return 0
}

func keyFromCode(code string) string {
	switch code {
	case "Enter":
		return "Enter"
	case "Tab":
		return "Tab"
	case "Escape":
		return "Escape"
	case "Backspace":
		return "Backspace"
	case "Delete":
		return "Delete"
	case "Space":
		return " "
	case "ArrowLeft", "ArrowUp", "ArrowRight", "ArrowDown":
		return code
	case "Home", "End", "PageUp", "PageDown", "Insert":
		return code
	case "ShiftLeft", "ShiftRight":
		return "Shift"
	case "ControlLeft", "ControlRight":
		return "Control"
	case "AltLeft", "AltRight":
		return "Alt"
	case "MetaLeft", "MetaRight":
		return "Meta"
	}
	if len(code) == 4 && code[:3] == "Key" {
		return strings.ToLower(code[3:])
	}
	if len(code) == 6 && code[:5] == "Digit" {
		return code[5:]
	}
	return code
}

func splitKeyID(id string) (key, code string) {
	parts := strings.SplitN(id, "\x00", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return id, ""
}
