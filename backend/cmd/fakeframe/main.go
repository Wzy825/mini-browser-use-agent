package main

// 假帧源：不连 Chromium，用固定画面循环推 16 字节头 + JPEG，给前端的播放器开工用。
// 用法：go run ./cmd/fakeframe 然后打开 http://127.0.0.1:8099/
import (
	"bytes"
	"encoding/binary"
	"flag"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	FrameHeaderSize = 16
	FrameMagic      = 'F'
	FrameVersion    = 1
	FlagKeyframe    = uint16(1 << 0)
	FlagRepeat      = uint16(1 << 1) // 假源不发，字段留作与真流对照

	W, H = 1440, 900
	FPS  = 20
)

type hello struct {
	Type      string         `json:"type"`
	SessionID string         `json:"session_id"`
	URL       string         `json:"url"`
	Title     string         `json:"title"`
	Viewport  map[string]int `json:"viewport"`
	Seq       uint32         `json:"seq"`
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		o := r.Header.Get("Origin")
		return o == "" ||
			strings.HasPrefix(o, "http://127.0.0.1") ||
			strings.HasPrefix(o, "http://localhost")
	},
}

var (
	renderMu sync.Mutex
	frameImg = image.NewRGBA(image.Rect(0, 0, W, H))
	frameBuf bytes.Buffer
)

// renderFrame 复用同一块画布与 buffer，避免每帧 5MB 分配。
func renderFrame(seq uint32) []byte {
	renderMu.Lock()
	defer renderMu.Unlock()

	bg := color.RGBA{R: uint8(16 + seq%40), G: 22, B: 34, A: 255}
	draw.Draw(frameImg, frameImg.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)

	y := int(seq*12) % H
	bar := image.Rect(0, y, W, y+90)
	draw.Draw(frameImg, bar, &image.Uniform{C: color.RGBA{R: 250, G: 250, B: 250, A: 255}}, image.Point{}, draw.Src)

	frameBuf.Reset()
	_ = jpeg.Encode(&frameBuf, frameImg, &jpeg.Options{Quality: 70})
	out := make([]byte, frameBuf.Len())
	copy(out, frameBuf.Bytes())
	return out
}

func pack(seq uint32, flags uint16, ts int64, jpg []byte) []byte {
	out := make([]byte, FrameHeaderSize+len(jpg))
	out[0] = FrameMagic
	out[1] = FrameVersion
	binary.BigEndian.PutUint16(out[2:4], flags)
	binary.BigEndian.PutUint32(out[4:8], seq)
	binary.BigEndian.PutUint64(out[8:16], uint64(ts))
	copy(out[16:], jpg)
	return out
}

func live(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(1 << 20) // 单条消息上限 1MB
	// 读循环：客户端关页后 WriteMessage 立刻失败，不留半开连接。
	go func() {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				conn.Close()
				return
			}
		}
	}()

	// 规则 1：第一条必须是 attached 文本帧
	if err := conn.WriteJSON(hello{
		Type: "attached", SessionID: "session_fake",
		URL: "https://example.test/demo", Title: "假帧源",
		Viewport: map[string]int{"w": W, "h": H, "dpr": 1},
		Seq:      1,
	}); err != nil {
		return
	}

	var seq uint32 = 1
	ticker := time.NewTicker(time.Second / FPS)
	defer ticker.Stop()

	for range ticker.C {
		flags := uint16(0)
		if seq == 1 {
			flags |= FlagKeyframe // attached 之后第一帧必须是关键帧
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, pack(seq, flags, time.Now().UnixMilli(), renderFrame(seq))); err != nil {
			return
		}
		seq++
	}
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8099", "监听地址；本期只做本机联调")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", live)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(playerHTML))
	})

	log.Printf("假帧源:http://%s/  (WS /ws,%dx%d,%dfps)", *addr, W, H, FPS)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

// playerHTML 只验"能出画面 + 帧头对不对"。重连、page 重置、键鼠一律不在这里做。
const playerHTML = `<!doctype html>
<html lang="zh-CN"><meta charset="utf-8">
<title>假帧源 · 最小播放页</title>
<style>
  body{margin:0;background:#0f1115;color:#e6e8eb;font:14px/1.7 -apple-system,"Segoe UI","Microsoft YaHei",sans-serif}
  header{padding:8px 14px;border-bottom:1px solid #262a33;font-variant-numeric:tabular-nums}
  canvas{display:block;max-width:100%;height:auto;margin:10px auto;background:#000}
</style>
<header><span id="st">等待连接…</span></header>
<canvas id="cv" width="1440" height="900"></canvas>
<script>
const EXPECT_SID = 'session_fake';
const MAGIC = 0x46, VER = 1, FLAG_KEY = 1, FLAG_REPEAT = 2;

const cv  = document.getElementById('cv');
const ctx = cv.getContext('2d');
const st  = document.getElementById('st');

let lastSeq = 0, frames = 0, dropped = 0, decoding = false, t0 = performance.now();

const ws = new WebSocket('ws://' + location.host + '/ws');
ws.binaryType = 'arraybuffer';

ws.onmessage = async (ev) => {
  // 文本帧：只认 attached
  if (typeof ev.data === 'string') {
    const m = JSON.parse(ev.data);
    if (m.type !== 'attached') return;
    if (m.session_id !== EXPECT_SID) { st.textContent = '会话编号不符，断开'; ws.close(); return; }
    lastSeq = (m.seq || 1) - 1;
    st.textContent = '已连接 ' + m.session_id + '，等待关键帧';
    return;
  }

  // 二进制帧:16 字节头 + JPEG
  const buf = new DataView(ev.data);
  if (buf.getUint8(0) !== MAGIC) return;
  if (buf.getUint8(1) !== VER)   { st.textContent = '版本不符，断开'; ws.close(); return; }

  const flags = buf.getUint16(2);
  const seq   = buf.getUint32(4);
  const ts    = Number(buf.getBigUint64(8));

  if (flags & FLAG_REPEAT) return;          // 保活重发的旧帧，不解码
  if (seq <= lastSeq)      { dropped++; return; }
  if (decoding)            { dropped++; return; }   // 上一帧还在解码，丢掉，免得画到旧帧

  lastSeq = seq;
  decoding = true;
  try {
    const bmp = await createImageBitmap(new Blob([ev.data.slice(16)], { type: 'image/jpeg' }));
    ctx.drawImage(bmp, 0, 0, cv.width, cv.height);
    bmp.close();

    frames++;
    const now = performance.now();
    if (now - t0 > 1000) {
      st.textContent = 'seq ' + seq + ' · ' + (frames * 1000 / (now - t0)).toFixed(1) + ' fps · 延迟 ' +
        (Date.now() - ts) + ' ms · 丢 ' + dropped + ((flags & FLAG_KEY) ? ' · 关键帧' : '');
      frames = 0; t0 = now;
    }
  } finally {
    decoding = false;
  }
};

ws.onclose = () => { st.textContent = '预览断开'; };
ws.onerror = () => { st.textContent = '连接失败：后端没起，或地址/端口不对'; };
</script>
</html>`
