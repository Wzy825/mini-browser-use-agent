import { useEffect, useState } from 'react'
import BrowserPreview from '../components/BrowserPreview'
import useTakeover from '../hooks/useTakeover'
import ApprovalPanel from '../components/ApprovalPanel'
import { approvalFields, approvalMessages } from '../mocks/approvals'
import { Link, useParams } from 'react-router-dom'
import RunStatusBadge from '../components/RunStatusBadge'
import { POLLING_STATUSES } from '../constants/runStatus'
import './RunDetailPage.css'
import { runsApi, useGetRunQuery, useSubmitRunActionMutation } from '../api/runsApi'
import {Button, Space, Divider} from 'antd'
import { Pause, Square, Play, Hand, Undo2} from 'lucide-react'

function RunToggleButton({ runId, status, stale }) {
  const [submitAction, { isLoading, isSuccess, error }] = useSubmitRunActionMutation()
  const [delayed, setDelayed] = useState(false)
  const isPaused = status === 'paused'
  const label = isPaused ? '恢复' : '暂停'

  // 请求成功只表示已受理。等轮询确认状态变化后，父组件会重置按钮。
  const waiting = isLoading || isSuccess
  const canToggle = !stale && !waiting && (status === 'running' || isPaused)

  useEffect(() => {
    if (!isSuccess) return
    const timer = setTimeout(() => setDelayed(true), 15000)
    return () => clearTimeout(timer)
  }, [isSuccess])

  function handleToggle() {
    if (!canToggle) return
    submitAction({ runId, action: isPaused ? 'resume' : 'pause' })
  }

  return (
    <div>
      <Button
        shape="round"
        disabled={!canToggle}
        loading={waiting}
        onClick={handleToggle}
        icon={isPaused
          ? <Play size={16} fill="currentColor" />
          : <Pause size={16} fill="currentColor" />}
      >
        {waiting ? `${label}中…` : label}
      </Button>
      {error && <p role="alert" className="inline-error">{error.message || '操作失败，请稍后重试'}</p>}
      {delayed && <p role="status">已受理，仍在等待状态更新。可刷新页面核对。</p>}
    </div>
  )
}

export default function RunDetailPage() {
  const { runId } = useParams()

  // 只读缓存来决定轮询间隔，这个 Hook 本身不会发请求。
  const { currentData, error: queryError } = runsApi.endpoints.getRun.useQueryState(runId)
  const shouldPoll = POLLING_STATUSES.includes(currentData?.status)
    && queryError?.status !== 404

  // 首次进入立即查询。任务结束后间隔变为 0，离开详情页时自动取消订阅。
  const {
    currentData: run,
    refetch,
    isFetching,
    error,
  } = useGetRunQuery(runId, {
    pollingInterval: shouldPoll ? 2000 : 0,
    refetchOnMountOrArgChange: true,
  })

  // 样例仅影响预览显示，不修改保存的任务。
  const [previewExample, setPreviewExample] = useState('current')
  // 模拟只用于本地样例；真实会话必须通过 HTTP + 当前 WS 租约确认。
  const isMockRun = import.meta.env.VITE_USE_MOCK === 'true' || runId.startsWith('demo_') || runId.startsWith('mock_')
  const realControl = !isMockRun && previewExample === 'current'
  const takeover = useTakeover({runId, run, refetch, enabled: realControl, stale: Boolean(error)})
  const [isControlling, setIsControlling] = useState(false)
  //切换人工接管状态
  function handleToggleControl() {
    setIsControlling(prev => !prev)
  }

  // 切换任务或预览样例时，回到仅观看模式。
  useEffect(() => {
    setIsControlling(false)
  }, [runId, previewExample])

  // 已有任务数据时，后台请求不会打断浏览器预览。
  if (!run && isFetching) {
    return <div className="page-message" role="status">正在加载任务…</div>
  }

  if (!run || error?.status === 404) {
    return (
      <div className="page-message">
        <h1>无法加载任务</h1>
        <p role="alert" className="inline-error">
          {error?.message ?? '未找到任务'}
        </p>
        <Link to="/runs">← 返回任务列表</Link>
      </div>
    )
  }

  // 默认展示任务查询结果；切换样例时只替换传给预览组件的数据。
  let previewSession = run.session
  // Agent 受阻不代表浏览器启动失败。
  const blocked = run.status === 'blocked'
  const reason = run.error?.message || (typeof run.error === 'string' && run.error)
  const blockedReason = reason && reason !== 'blocked'
    ? reason
    : run.result?.outputs?.at(-1)?.summary || '任务执行受阻，请查看执行步骤。'
  let previewError = blocked ? null : run.error

  if (previewExample === 'starting') {
    previewSession = null
    previewError = null
  } else if (previewExample === 'ready') {
    previewSession = {
      sessionId: 'session_fake',
      status: 'ready',
      previewUrl:'ws://127.0.0.1:8099/ws'
    }
    previewError = null
  } else if (previewExample === 'failed') {
    previewSession = null
    previewError = {
      code: 'BROWSER_START_TIMEOUT',
      message: '浏览器启动超时，请稍后重新创建任务。',
    }
  }
  return (
    <main className="run-detail-page">
      {error && (
        <p role="alert" className="inline-error">
          更新失败，当前显示上次查询的结果。{error.message}
        </p>
      )}
      <Link className="breadcrumb" to="/runs">← 任务 / 任务详情</Link>
      <header className="run-heading">

        {/* 左侧：任务标题、状态、运行时间 */}
        <div className="run-heading-info">

          <h1>Mini Browser Use Agent</h1>

          <RunStatusBadge status={run.status} />

          {/* 垂直分割线 */}
          <Divider orientation="vertical" />

          {/* 暂时使用静态时间 */}
          <span className="run-duration">已运行 02:37</span>

        </div>

        {/* 右侧：任务操作按钮 */}
        <Space size={16}>

          {/* 切换任务或状态变化时，仅重置按钮，不打断浏览器预览。 */}
          <RunToggleButton
            key={`${runId}:${run.status}`}
            runId={runId}
            status={run.status}
            stale={Boolean(error) || takeover.busy || takeover.controlling || run.controlOwner === 'human'}
          />

          <Button
            shape="round"
            disabled
            icon={<Square size={14} fill="currentColor" />}
          >
            停止
          </Button>

        </Space>

</header>

      {/* 产品方案：浏览器为左侧主工作区，右侧展示任务和进度。 */}
      <div className="run-workspace">
        <BrowserPreview
          //传递人工接管状态
          isControlling={realControl ? takeover.controlling : import.meta.env.DEV && isControlling}
          simulateControl={!realControl && import.meta.env.DEV}
          onControlChannel={realControl ? takeover.setChannel : undefined}
          onControlError={realControl ? takeover.setControlError : undefined}
          key={JSON.stringify([runId, previewExample])}
          session={previewSession}
          error={previewError}
          blockedReason={blocked && previewExample === 'current' ? blockedReason : undefined}
          runStatus={previewExample === 'current' ? run.status : undefined}
          onDisconnect={previewExample === 'current' && !isMockRun ? refetch : undefined}
          address={previewExample === 'current' ? run.startUrl : undefined} />
        <aside className="run-information" aria-label="任务信息">
          {realControl && (
            <section aria-label="人工接管">
              <Button type={takeover.controlling ? 'default' : 'primary'}
                size="large" block loading={takeover.busy}
                disabled={!takeover.canTake && !takeover.canRelease}
                icon={takeover.controlling ? <Undo2 /> : <Hand />}
                onClick={takeover.canRelease ? takeover.release : takeover.take}>
                {takeover.phase === 'taking' ? '正在接管…' : takeover.phase === 'releasing' ? '正在归还…' : takeover.canRelease ? '归还控制权' : '人工接管'}
              </Button>
              {takeover.controlling && <p role="status">你已接管浏览器，点击左侧实时画面后操作键鼠。</p>}
              {takeover.canResume && <Button block onClick={takeover.resume}>继续执行（不接管）</Button>}
              {takeover.controlError && <p role="alert" className="inline-error">{takeover.controlError}</p>}
            </section>
          )}
          {/*开发阶段模拟人工接管 */}
          {!realControl && import.meta.env.DEV && (
            <Button
              type={isControlling ? 'default' : 'primary'}
              icon={isControlling ? <Undo2 /> : <Hand />}
              onClick={handleToggleControl}
              size="large"
              block
            >
              {isControlling ? '归还控制权（模拟）':'人工接管（模拟）'}
            </Button>
          )}
          {import.meta.env.DEV && (
            <details className="run-information-section approval-demo">
              <summary>审批样例（仅预览）</summary>
              <ApprovalPanel messages={approvalMessages} fields={approvalFields} />
            </details>
          )}
          <section className="run-information-section">
            <p className="section-eyebrow">任务</p>
            <h2>{run.goal || '浏览器任务'}</h2>
            <dl className="run-metadata">
              <dt>运行编号</dt><dd>{run.runId}</dd>
              {!isMockRun && 
                <>
                  <dt>测评</dt>
                  <dd><Link to={`/evaluation?runId=${encodeURIComponent(runId)}`}>查看本次测评</Link></dd>
                </>
              }
              <dt>测试页地址</dt><dd>{run.startUrl || '未记录'}</dd>
            </dl>
          </section>
          <section className="run-information-section">
            <h3>执行进度</h3>
            {/* 暂无总步数时不伪造百分比。 */}
            {run.steps.length === 0 ? <div className="steps-empty"><span className="waiting-dot" /><p>暂无执行步骤</p></div> : <ol className="step-list">{run.steps.map(step => <li key={step.step}><strong>{step.summary || step.action}</strong><small>步骤 {step.step} · {step.status}</small></li>)}</ol>}
          </section>
          <section className="run-information-section preview-samples">
        <label htmlFor="preview-example">联调样例 · 预览状态</label>
        <select
          id="preview-example"
          disabled={takeover.busy || takeover.controlling}
          value={previewExample}
          onChange={(event) => setPreviewExample(event.target.value)}
        >
          <option value="current">当前任务</option>
          <option value="starting">启动中</option>
          <option value="ready">会话就绪</option>
          <option value="failed">启动失败</option>
        </select>
          </section>
        </aside>
      </div>
    </main>
  )
}
