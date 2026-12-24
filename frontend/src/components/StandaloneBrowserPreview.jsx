import { useCallback, useRef, useState } from 'react'
import { Alert, Button } from 'antd'
import BrowserPreview from './BrowserPreview'

// 独立会话不关联 Agent 任务：只在同一条预览连接上申请和归还键鼠租约。
export default function StandaloneBrowserPreview({ session }) {
  const [channel, setChannel] = useState(null)
  const [userId] = useState(() => crypto.randomUUID())
  const [phase, setPhase] = useState('idle')
  const [error, setError] = useState('')
  const current = useRef(null)

  const onChannel = useCallback(next => {
    current.current = next
    setChannel(next)
    setPhase('idle')
  }, [])

  const onError = useCallback(message => {
    setError(message)
    if (!current.current?.held) setPhase('idle')
  }, [])

  async function take() {
    if (!channel?.available || phase !== 'idle') return
    const connection = channel
    setError('')
    setPhase('taking')
    try {
      await connection.takeover(userId)
      if (current.current !== connection || !connection.held) return
      setPhase('held')
    } catch (failure) {
      if (current.current !== connection) return
      setPhase('idle')
      setError(failure.message)
    }
  }

  function release() {
    if (!channel?.held) return
    setError('')
    try { channel.release() }
    catch (failure) { setError(failure.message) }
    finally { setPhase('idle') }
  }

  const controlling = phase === 'held' && channel?.held && channel?.sessionId === session.sessionId
  return (
    <>
      <div className="session-actions">
        <Button type="primary" disabled={!channel?.available || channel?.held || phase === 'taking'}
          loading={phase === 'taking'} onClick={take}>开启键鼠操作</Button>
        <Button disabled={!channel?.held} onClick={release}>结束键鼠操作</Button>
        <span role="status">{controlling ? '可点击预览画面进行键鼠操作' : '当前仅预览，未开启键鼠操作'}</span>
      </div>
      {error && <Alert showIcon type="warning" title={error} />}
      <BrowserPreview address={session.url}
        session={{ ...session, status: session.status === 'running' ? 'ready' : session.status }}
        error={session.reason ? { message: session.reason } : null}
        isControlling={Boolean(controlling)} onControlChannel={onChannel}
        onControlError={onError} releaseOnClose />
    </>
  )
}
