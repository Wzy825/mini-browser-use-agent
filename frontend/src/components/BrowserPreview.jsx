import './BrowserPreview.css'

export default function BrowserPreview({ session, error }) {
  // 优先判断失败：失败任务也可能没有分配到会话。
  const isFailed = Boolean(error) || session?.status === 'failed'
  const isReady = !isFailed && session?.status === 'ready'

  let title = '浏览器启动中'
  let description = '正在准备浏览器会话，请稍候…'

  if (isFailed) {
    title = '浏览器启动失败'
    description = error?.message ?? '浏览器会话启动失败'
  } else if (isReady) {
    title = '浏览器会话已就绪'
    description = '当前为模拟预览，尚未连接真实浏览器画面。'
  }

  return (
    <section className="browser-preview">
      <header className="browser-preview__header">
        <h2>浏览器预览</h2>
      </header>

      <div
        className={`browser-preview__placeholder ${
          isFailed ? 'browser-preview__placeholder--failed' : ''
        }`}
        role={isFailed ? 'alert' : 'status'}
      >
        <strong>{title}</strong>
        <p>{description}</p>
        {isReady && <p>会话编号：{session.sessionId}</p>}
      </div>
    </section>
  )
}
