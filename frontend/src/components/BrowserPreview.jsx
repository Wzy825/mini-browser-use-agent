import './BrowserPreview.css'
import { useEffect, useRef, useState } from 'react'

// 每次连接独立管理画面和错误，避免旧连接影响新会话。
function PreviewStream({ previewUrl, sessionId, onRetry }) {
  const [connectionError, setConnectionError] = useState('')
  const [hasFrame, setHasFrame] = useState(false)
  //保存显示浏览器画面的img元素
  const imageRef = useRef(null)
  //保存当前图片的临时url,用于释放旧图片资源
  const imageUrlRef = useRef(null)

  useEffect(() => {
    const image = imageRef.current
    let isAttached = false
    let stopped = false
    let socket
    const timer = setTimeout(() => fail('等待预览首帧超时'), 15000)

    // 主动离开时只释放资源，不显示断线提示。
    function stop() {
      stopped = true
      clearTimeout(timer)
      if (socket) {
        socket.onmessage = null
        socket.onerror = null
        socket.onclose = null
        socket.close()
      }
      image.onload = null
      image.onerror = null
      image.removeAttribute('src')
      if (imageUrlRef.current) {
        URL.revokeObjectURL(imageUrlRef.current)
        imageUrlRef.current = null
      }
    }

    function fail(message) {
      if (stopped) return
      stop()
      setConnectionError(message)
    }

    try {
      socket = new WebSocket(previewUrl)
    } catch {
      fail('无法打开预览地址，请检查连接配置')
      return
    }

    // 仅在第一张图片加载成功后更新 React 状态。
    image.onload = () => {
      clearTimeout(timer)
      image.onload = null
      setHasFrame(true)
    }
    image.onerror = () => fail('预览图片解码失败')

    //接收服务端消息
    socket.onmessage = (event) => {
      //接收文本消息
      if (typeof event.data === "string") {
        let message
        try {
          message = JSON.parse(event.data)
        } catch {
          fail('预览消息格式错误')
          return
        }
        if (!message?.type) return
        if (message.type !== 'attached') return

        if (message.session_id !== sessionId) {
          fail('浏览器会话编号不匹配')
          return
        }

        isAttached = true
        console.log('浏览器会话校验成功')
        return
      }

      //处理二进制图片数据
      if (isAttached && event.data instanceof Blob) {
        if (event.data.size <= 16) return fail('预览图片数据不完整')
        // 去掉 16 字节的帧头，提取 JPEG 图片
        const blob = event.data.slice(16, event.data.size, 'image/jpeg')
        //创建新图片的临时地址
        const newUrl = URL.createObjectURL(blob)
        //保存上一帧的图片地址
        const oldUrl = imageUrlRef.current
        //更新图片
        image.src = newUrl
        //保存最新图片地址
        imageUrlRef.current = newUrl
        //释放上一帧的图片资源
        if (oldUrl) {
          URL.revokeObjectURL(oldUrl)
        }
      }
    }
    
    socket.onerror = () => fail(isAttached ? '预览连接已断开' : '无法连接预览服务')
    socket.onclose = () => fail('预览连接已断开')
    return stop
  }, [previewUrl, sessionId])

  if (connectionError) {
    return (
      <div className="browser-preview__placeholder browser-preview__placeholder--failed">
        <strong role="alert">{connectionError}</strong>
        <button type="button" className="secondary-button" onClick={onRetry}>
          重新连接
        </button>
      </div>
    )
  }

  return (
    <>
      {!hasFrame && <div className="browser-preview__placeholder" role="status">正在连接预览…</div>}
      <img ref={imageRef} hidden={!hasFrame} className="browser-preview__image" alt="浏览器实时画面" />
    </>
  )
}

export default function BrowserPreview({ session, error, address, blocked = false }) {
  const [attempt, setAttempt] = useState(0)
  const isFailed = Boolean(error) || session?.status === 'failed'
  const isReady = !isFailed && session?.status === 'ready'
  const previewUrl = session?.previewUrl
  const sessionId = session?.sessionId

  let title = '浏览器启动中'
  let description = ''

  if (isFailed) {
    title = '浏览器启动失败'
    description = error?.message ?? '浏览器会话启动失败'
  } else if (blocked) {
    title = '任务执行受阻，暂无实时画面'
  } else if (isReady) {
    title = '浏览器会话已就绪'
  }

  return (
    <section className="browser-preview">
      <header className="browser-preview__header">
        <h2>浏览器预览</h2>
        <span className="preview-label">{sessionId === 'session_fake' ? '模拟预览' : '会话预览'}</span>
      </header>

      {address && (
        <div className="browser-address">
          <span>起始地址</span>
          <span className="browser-address__field">{address}</span>
        </div>
      )}


      {/*会话就绪且存在预览地址时展示画面 */}
      {isReady && previewUrl && sessionId ? (
        <PreviewStream
          key={JSON.stringify([sessionId, previewUrl, attempt])}
          sessionId={sessionId}
          previewUrl={previewUrl}
          onRetry={() => setAttempt(count => count + 1)}
        />
      ) : (
        <div
          className={`browser-preview__placeholder ${
            isFailed ? 'browser-preview__placeholder--failed' : ''
          }`}
          role={isFailed ? 'alert' : 'status'}
        >
          <strong>{title}</strong>
          {description && <p>{description}</p>}
          {isReady && <p>会话编号：{session.sessionId}</p>}
        </div>
      )}
    </section>
  )
}
