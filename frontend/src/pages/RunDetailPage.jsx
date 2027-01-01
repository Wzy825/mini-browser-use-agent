import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import RunDuration from '../components/RunDuration'
import BrowserPreview from '../components/BrowserPreview'
import useTakeover from '../hooks/useTakeover'
import ApprovalPanel from '../components/ApprovalPanel'
import RunApproval from '../components/RunApproval'
import { approvalFields, approvalMessages } from '../mocks/approvals'
import { Link, useParams } from 'react-router-dom'
import RunStatusBadge from '../components/RunStatusBadge'
import { POLLING_STATUSES } from '../constants/runStatus'
import { isTerminalRun } from '../constants/runControl'
import './RunDetailPage.css'
import { runsApi, useGetRunsQuery, useGetRunQuery } from '../api/runsApi'
import { Button, Space, Divider, Modal, Typography } from 'antd'
import { Pause, Square, Play, Hand, Undo2} from 'lucide-react'

const actionLabels = { pause: '暂停', resume: '恢复', stop: '停止', takeover: '接管', release: '归还控制权', approve: '批准', reject: '拒绝' }
export default function RunDetailPage() {
  const { runId } = useParams()

  // 只读缓存来决定轮询间隔，这个 Hook 本身不会发请求。
  const { currentData, error: queryError } = runsApi.endpoints.getRun.useQueryState(runId)
  const shouldPoll = POLLING_STATUSES.includes(currentData?.status) && !isTerminalRun(currentData)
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
  // 当前详情接口缺少创建参数，按编号复用任务列表缓存。
  const { item } = useGetRunsQuery(undefined, {
    skip: isMockRun || !run || Boolean(run.goal && run.startUrl && run.createdAt),
    selectFromResult: ({ data }) => ({ item: data?.items.find(row => row.runId === runId) }),
  })
  const realControl = !isMockRun && previewExample === 'current'
  const takeover = useTakeover({runId, run, refetch, enabled: realControl, stale: Boolean(error)})
  const [isControlling, setIsControlling] = useState(false)
  const [stopTarget, setStopTarget] = useState(null)
  const informationRef = useRef(null)
  const followingSteps = useRef(true)
  const previousSteps = useRef({ runId, count: 0, waitReason: undefined })
  const [unseenSteps, setUnseenSteps] = useState(0)
  const stepCount = run?.steps?.length ?? 0

  // 仅当用户在底部时跟随新步骤，查看历史时保留滚动位置。
  useLayoutEffect(() => {
    const panel = informationRef.current
    if (!panel) return
    const previous = previousSteps.current
    previousSteps.current = { runId, count: stepCount, waitReason: run?.waitReason }
    // 审批请求必须可见，不跟随步骤而把审批按钮卷出视野。
    if (run?.waitReason === 'approval' && previous.waitReason !== 'approval') {
      panel.scrollTop = 0
      followingSteps.current = false
    }
    if (previous.runId !== runId || stepCount < previous.count) {
      panel.scrollTop = 0
      followingSteps.current = panel.scrollHeight - panel.clientHeight <= 32
      setUnseenSteps(0)
      return
    }
    const added = stepCount - previous.count
    if (!added) return
    if (followingSteps.current && run?.waitReason !== 'approval') {
      panel.scrollTop = panel.scrollHeight
      setUnseenSteps(0)
    } else {
      setUnseenSteps(count => count + added)
    }
  }, [runId, stepCount, run?.waitReason])

  function handleInformationScroll(event) {
    const panel = event.currentTarget
    followingSteps.current = panel.scrollHeight - panel.clientHeight - panel.scrollTop <= 32
    if (followingSteps.current) setUnseenSteps(0)
  }

  function jumpToLatestStep() {
    const panel = informationRef.current
    if (!panel) return
    followingSteps.current = true
    panel.scrollTop = panel.scrollHeight
    setUnseenSteps(0)
  }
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
  const goal = run.goal || item?.goal || run.result?.goal || '浏览器任务'
  const startUrl = run.startUrl || item?.startUrl || run.result?.start_url
  let previewSession = run.session
  // Agent 受阻不代表浏览器启动失败。
  const blocked = run.status === 'blocked'
  const reason = run.error?.message || (typeof run.error === 'string' && run.error)
  const waitingHuman = blocked && run.waitReason === 'human'
  const waitingApproval = blocked && run.waitReason === 'approval'
  const terminal = isTerminalRun(run)
  const blockedReason = waitingHuman ? 'Agent 正在等待人工协助，请接管浏览器后再继续。'
    : waitingApproval ? run.approval?.description || 'Agent 正在等待审批。'
    : reason && reason !== 'blocked'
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
      <Modal open={stopTarget === runId} title="停止任务" okText="停止" cancelText="取消"
        okButtonProps={{ danger: true, disabled: !takeover.canStop }}
        onCancel={() => setStopTarget(null)} onOk={() => {
          if (!takeover.canStop) return
          setStopTarget(null)
          takeover.ordinary('stop')
        }}>
        <p>停止执行后任务和历史步骤仍保留，无法继续当前任务。确定停止？</p>
      </Modal>
      <Link className="breadcrumb" to="/runs">← 任务 / 任务详情</Link>
      <header className="run-heading">

        {/* 左侧：任务标题、状态、运行时间 */}
        <div className="run-heading-info">

          <h1 title={goal}>{goal}</h1>

          <RunStatusBadge status={run.status} waitReason={run.waitReason} />

          {/* 垂直分割线 */}
          <Divider orientation="vertical" />

          <RunDuration key={runId} runId={runId} createdAt={run.createdAt || item?.createdAt} terminal={terminal} mock={isMockRun} />

        </div>

        {/* 右侧：任务操作按钮 */}
        <Space size={16}>

          <Button shape="round"
            disabled={run.status === 'paused' ? !takeover.canResumeOrdinary : !takeover.canPause}
            loading={['pausing', 'resuming'].includes(takeover.phase) ||
              ['pause', 'resume'].includes(run.pendingAction)}
            icon={run.status === 'paused' ? <Play size={16} fill="currentColor" /> : <Pause size={16} fill="currentColor" />}
            onClick={() => takeover.ordinary(run.status === 'paused' ? 'resume' : 'pause')}>
            {run.status === 'paused' ? '恢复' : '暂停'}
          </Button>
          <Button shape="round" disabled={!takeover.canStop}
            loading={takeover.phase === 'stopping' || run.pendingAction === 'stop'}
            icon={<Square size={14} fill="currentColor" />}
            onClick={() => setStopTarget(runId)}>
            停止
          </Button>
        </Space>

</header>
      {run.pendingAction && <p role="status">已受理{actionLabels[run.pendingAction] || run.pendingAction}请求，等待 Agent 确认…</p>}
      {!terminal && takeover.controlError && <p role="alert" className="inline-error">{takeover.controlError}</p>}

      {/* 产品方案：浏览器为左侧主工作区，右侧展示任务和进度。 */}
      <div className="run-workspace">
        <BrowserPreview
          //传递人工接管状态
          isControlling={realControl ? takeover.controlling : import.meta.env.DEV && isControlling && !takeover.busy && (previewExample !== 'current' || !terminal)}
          simulateControl={!realControl && import.meta.env.DEV}
          onControlChannel={realControl ? takeover.setChannel : undefined}
          onControlError={realControl ? takeover.setControlError : undefined}
          releaseOnClose={realControl}
          key={JSON.stringify([runId, previewExample])}
          session={previewSession}
          error={previewError}
          blockedReason={blocked && previewExample === 'current' ? blockedReason : undefined}
          runStatus={previewExample === 'current' ? run.status : undefined}
          waitReason={previewExample === 'current' ? run.waitReason : undefined}
          onDisconnect={previewExample === 'current' && !isMockRun ? refetch : undefined}
          address={previewExample === 'current' ? startUrl : undefined} />
        <aside className="run-information" aria-label="任务信息" ref={informationRef}
          onScroll={handleInformationScroll} tabIndex={0}>
          <div className="run-information-controls">
          {realControl && waitingApproval && (
            <RunApproval key={JSON.stringify([runId, run.approval?.approvalId])}
              run={run} disabled={Boolean(error) || takeover.busy} />
          )}
          {realControl && !waitingApproval && (
            <section aria-label="人工接管">
              <Button type={takeover.controlling ? 'default' : 'primary'}
                size="large" block loading={['taking', 'releasing'].includes(takeover.phase) || ['takeover', 'release'].includes(run.pendingAction)}
                disabled={!takeover.canTake && !takeover.canRelease}
                icon={takeover.controlling ? <Undo2 /> : <Hand />}
                onClick={takeover.canRelease ? takeover.release : takeover.take}>
                {takeover.phase === 'taking' ? '正在接管…' : takeover.phase === 'releasing' ? '正在归还…' : takeover.canRelease ? '归还控制权' : '人工接管'}
              </Button>
              {takeover.controlling && <p role="status">你已接管浏览器，点击左侧实时画面后操作键鼠。</p>}
              {takeover.canResume && <Button block onClick={takeover.resume}>继续执行（不接管）</Button>}
            </section>
          )}
          {/*开发阶段模拟人工接管 */}
          {!realControl && import.meta.env.DEV && (
            <Button
              type={isControlling ? 'default' : 'primary'}
              icon={isControlling ? <Undo2 /> : <Hand />}
              disabled={takeover.busy || (previewExample === 'current' && terminal)}
              onClick={handleToggleControl}
              size="large"
              block
            >
              {isControlling ? '归还控制权（模拟）':'人工接管（模拟）'}
            </Button>
          )}
          {stepCount > 0 && <Button className="latest-step-button" type="link" block onClick={jumpToLatestStep}>
            {unseenSteps > 0 ? '有 ' + unseenSteps + ' 个新步骤 · 查看最新' : '定位最新步骤'}
          </Button>}
          </div>
          {import.meta.env.DEV && !realControl && (
            <details className="run-information-section approval-demo">
              <summary>审批样例（仅预览）</summary>
              <ApprovalPanel messages={approvalMessages} fields={approvalFields} />
            </details>
          )}
          <section className="run-information-section">
            <p className="section-eyebrow">任务</p>
            <Typography.Title level={2} ellipsis={{ rows: 2, expandable: 'collapsible', symbol: expanded => expanded ? '收起' : '展开' }}>{goal}</Typography.Title>
            <dl className="run-metadata">
              <dt>运行编号</dt><dd>{run.runId}</dd>
              {!isMockRun && 
                <>
                  <dt>测评</dt>
                  <dd><Link to={`/evaluation?runId=${encodeURIComponent(runId)}`}>查看本次测评</Link></dd>
                </>
              }
              <dt>起始地址</dt><dd><Typography.Text copyable={Boolean(startUrl)} ellipsis={{ tooltip: startUrl || '未记录' }}>{startUrl || '未记录'}</Typography.Text></dd>
            </dl>
          </section>
          <section className="run-information-section">
            <h3>执行进度</h3>
            {/* 暂无总步数时不伪造百分比。 */}
            {stepCount === 0 ? <div className="steps-empty"><span className="waiting-dot" /><p>暂无执行步骤</p></div> : (
              <ol className="step-list">{run.steps.map((step, index) => (
                <li key={step.step} className={index === stepCount - 1 ? 'step-latest' : undefined}>
                  <Typography.Paragraph ellipsis={{ rows: 2, expandable: 'collapsible', symbol: expanded => expanded ? '收起' : '展开' }}>
                    {step.summary || step.action}
                  </Typography.Paragraph>
                  <small>步骤 {step.step} · {step.status}{index === stepCount - 1 ? ' · 最新' : ''}</small>
                </li>
              ))}</ol>
            )}
          </section>
          {isMockRun && import.meta.env.DEV && <section className="run-information-section preview-samples">
        <label htmlFor="preview-example">联调样例 · 预览状态</label>
        <select
          id="preview-example"
          disabled={takeover.busy || takeover.controlling || takeover.canRelease}
          value={previewExample}
          onChange={(event) => setPreviewExample(event.target.value)}
        >
          <option value="current">当前任务</option>
          <option value="starting">启动中</option>
          <option value="ready">会话就绪</option>
          <option value="failed">启动失败</option>
        </select>
          </section>}
        </aside>
      </div>
    </main>
  )
}
