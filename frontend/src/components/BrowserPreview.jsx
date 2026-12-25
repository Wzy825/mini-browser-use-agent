import './BrowserPreview.css'
import useRemoteInput from '../hooks/useRemoteInput'
import { createControlChannel } from '../api/controlChannel'
import { isTerminalRun } from '../constants/runControl'
import { useEffect, useRef, useState } from 'react'

// 每次连接独立管理画面和错误，避免旧连接影响新会话。
const DISCONNECT_GRACE_MS = 3000

// 静态画面使用独立的临时地址，实时连接关闭后仍能显示。
function LastFrame({ blob }) {
  const imageRef = useRef(null)
  useEffect(() => {
    const url = URL.createObjectURL(blob)
    imageRef.current.src = url
    return () => URL.revokeObjectURL(url)
  }, [blob])

  return <img ref={imageRef} className="browser-preview__image" alt="浏览器最后一帧（静态）" />
}

function PreviewStream({
  previewUrl,
  sessionId,
  onRetry,
  onDisconnect,
  lastFrame,
  isControlling,
  simulateControl,
  onControlChannel,
  onControlError,
  releaseOnClose = false,
}) {
  const [connectionError, setConnectionError] = useState('')
  const [hasFrame, setHasFrame] = useState(false)
  const [controlChannel, setControlChannel] = useState(null)

  //保存显示浏览器画面的img元素
  const imageRef = useRef(null)
  //保存当前图片的临时url,用于释放旧图片资源
  const imageUrlRef = useRef(null)
  const canSend = isControlling && hasFrame && !connectionError && (simulateControl || controlChannel?.held)
  useRemoteInput(imageRef, Boolean(canSend), simulateControl ? undefined : controlChannel?.sendInput)

  useEffect(() => {
    const image = imageRef.current
    let pendingFrame
    let receivedFrame = false
    let isAttached = false
    let stopped = false
    let disconnectTimer
    let socket
    let channel
    const timer = setTimeout(() => fail('等待预览首帧超时'), 15000)

    // 主动离开时只释放资源，不显示断线提示。
    function revokeControl() {
      if (releaseOnClose && channel?.held) { try { channel.release() } catch { /* 断线时由后端清理租约 */ } }
      channel?.close()
      onControlChannel?.(null)
    }

    function stop() {
      stopped = true
      revokeControl()
      clearTimeout(disconnectTimer)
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
      channel = createControlChannel(socket, sessionId)
    } catch {
      fail('无法打开预览地址，请检查连接配置')
      return
    }

    // 只缓存成功显示的图片。用 ref 更新每一帧，避免频繁重渲染。
    image.onload = () => {
      lastFrame.current = pendingFrame
      if (!receivedFrame) {
        receivedFrame = true
        clearTimeout(timer)
        setHasFrame(true)
        setControlChannel(channel)
        onControlChannel?.(channel)
      }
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
        if (message.type === 'closed') {
          fail('浏览器会话已关闭')
          return
        }
        if (message.type !== 'attached') {
          if (isAttached && onControlChannel) {
            const notice = channel.handle(message)
            if (notice) onControlError?.(notice)
          }
          return
        }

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
        pendingFrame = { sessionId, blob }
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
    
    function handleDisconnect() {
      // 同一次断线可能先触发 error，再触发 close，只查询一次。
      if (stopped || disconnectTimer !== undefined) return
      revokeControl()
      setControlChannel(null)
      const message = isAttached ? '预览连接已断开' : '无法连接预览服务'
      if (!onDisconnect) return fail(message)

      // 等待任务状态更新，暂时保留最后一帧。任务结束时卸载组件会取消提示。
      clearTimeout(timer)
      disconnectTimer = setTimeout(() => fail(message), DISCONNECT_GRACE_MS)
      onDisconnect()
    }

    socket.onerror = handleDisconnect
    socket.onclose = handleDisconnect
    return stop
  }, [previewUrl, sessionId, onDisconnect, lastFrame, onControlChannel, onControlError, releaseOnClose])

  if (connectionError) {
    const snapshot = lastFrame.current?.sessionId === sessionId ? lastFrame.current.blob : null
    return (
      <>
        {snapshot && <LastFrame blob={snapshot} />}
        <div className={`${snapshot ? 'browser-preview__notice' : 'browser-preview__placeholder'} browser-preview__placeholder--failed`}>
          <strong role="alert">{connectionError}</strong>
          <button type="button" className="secondary-button" onClick={onRetry}>
            重新连接
          </button>
        </div>
      </>
    )
  }

  return (
    <>
      {!hasFrame && <div className="browser-preview__placeholder" role="status">正在连接预览…</div>}
      <img
        ref={imageRef}
        hidden={!hasFrame}
        className="browser-preview__image"
        alt="浏览器实时画面"
        tabIndex={canSend ? 0 : undefined}
        draggable={false}
      />
    </>
  )
}

export default function BrowserPreview({
  session,
  error,
  address,
  runStatus,
  waitReason,
  onDisconnect,
  blockedReason,
  isControlling = false,
  simulateControl = false,
  onControlChannel,
  onControlError,
  releaseOnClose = false,
}) {
  const lastFrame = useRef(null)
  const [attempt, setAttempt] = useState(0)
  // 任务结束后，会话信息仍可能是 ready。此时卸载 PreviewStream，让它清理连接。
  const completed = runStatus === 'succeeded'
  const canceled = runStatus === 'canceled'
  const terminal = isTerminalRun({ status: runStatus, waitReason })
  const taskFailed = runStatus === 'failed'
  const isFailed = !completed && (taskFailed || Boolean(error) || session?.status === 'failed')
  const isReady = !terminal && !isFailed && session?.status === 'ready'
  const previewUrl = session?.previewUrl
  const sessionId = session?.sessionId
  const streaming = isReady && previewUrl && sessionId
  const snapshot = (terminal || blockedReason) &&
    (!sessionId || lastFrame.current?.sessionId === sessionId) && lastFrame.current?.blob

  let title = '正在启动浏览器'
  let description = ''

  if (completed) {
    title = '任务已完成，实时预览已结束'
  } else if (canceled) {
    title = '任务已停止，实时预览已结束'
  } else if (taskFailed) {
    title = '任务执行失败'
    description = error?.message || (typeof error === 'string' && error) || '未提供失败原因'
  } else if (isFailed) {
    title = '浏览器启动失败'
    description = error?.message || (typeof error === 'string' && error) || '浏览器会话启动失败'
  } else if (runStatus === 'blocked') {
    title = '任务执行受阻'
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


      {blockedReason && (
        <div className="browser-preview__notice" role="status">
          <strong>{waitReason === 'human' ? '等待人工协助' : waitReason === 'approval' ? '等待审批' : '任务执行受阻'}</strong>
          <p>{blockedReason}</p>
        </div>
      )}
      {streaming ? (
        <PreviewStream
          lastFrame={lastFrame}
          key={JSON.stringify([sessionId, previewUrl, attempt])}
          sessionId={sessionId}
          previewUrl={previewUrl}
          onDisconnect={onDisconnect}
          onRetry={() => setAttempt(count => count + 1)}
          isControlling={isControlling}
          simulateControl={simulateControl}
          onControlChannel={onControlChannel}
          onControlError={onControlError}
          releaseOnClose={releaseOnClose}
        />
      ) : snapshot && <LastFrame blob={snapshot} />}

      {!streaming && !blockedReason && (
        <div
          className={`${snapshot ? 'browser-preview__notice' : 'browser-preview__placeholder'} ${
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
