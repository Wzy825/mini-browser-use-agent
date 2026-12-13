// stream.go 定义画面流的线格式：帧头、标志位、关闭码。
// 帧头 16 字节，大端：magic 'F' | version 1 | flags 2B | seq 4B | ts 8B | jpeg。
package browser

const (
	FrameHeaderSize = 16
	FrameMagic      = 'F'
	FrameVersion    = 1

	FlagKeyframe uint16 = 1 << 0
	FlagRepeat   uint16 = 1 << 1
)

const (
	CloseNormal     = 1000
	CloseNotFound   = 4404 // 会话不存在
	CloseGone       = 4408 // 会话已回收
	CloseSuperseded = 4409 // 被新连接顶替
)
