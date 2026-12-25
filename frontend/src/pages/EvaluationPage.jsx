import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Alert, Button, Descriptions, Empty, Input, InputNumber, Table, Tabs, Tag } from 'antd'
import { ArrowLeft } from 'lucide-react'
import EvaluationOverview, { ExecutionStatus } from './EvaluationOverview'
import { useGetRunReportQuery } from '../api/evaluation'
import './EvaluationPage.css'

const sections = [
  { key: 'evaluation', label: '测评结果' },
  { key: 'timeline', label: '执行时间线' },
  { key: 'artifacts', label: '执行产物' },
  { key: 'replay', label: '回放定位' },
]

function screenshotUrl(runId, step, ref) {
  if (!Number.isInteger(step) || step < 1) return null
  const path = `/api/runs/${encodeURIComponent(runId)}/artifacts/screenshots/${step}`
  return ref === path ? path : null
}

function ScreenshotLink({ href, step }) {
  return (
    <Button className="screenshot-link" type="link" href={href} target="_blank" rel="noopener noreferrer"
      aria-label={`查看第 ${step} 步截图（新窗口）`}>查看截图</Button>
  )
}

function Verdict({ report, onLocate }) {
  const screenshot = screenshotUrl(report.run_id, report.failed_step, report.evidence?.screenshot)
  return (
    <Descriptions bordered column={1} size="small">
      <Descriptions.Item label="执行状态">
        <ExecutionStatus status={report.status} />
      </Descriptions.Item>
      <Descriptions.Item label="测评结论">
        {report.passed === null ? <><Tag>未评测</Tag>{report.unavailable}</> :
          <Tag color={report.passed ? 'green' : 'red'}>{report.passed ? '通过' : '未通过'}</Tag>}
      </Descriptions.Item>
      {report.passed !== null && <Descriptions.Item label="预期标题">{report.expected || '—'}</Descriptions.Item>}
      {report.passed !== null && <Descriptions.Item label="实际标题">{report.actual || '—'}</Descriptions.Item>}
      {report.reason && <Descriptions.Item label="原因">{report.reason}</Descriptions.Item>}
      {report.failed_step && <Descriptions.Item label="失败步骤">
        第 {report.failed_step} 步　{report.evidence?.action}
        <Button type="link" onClick={() => onLocate(report.failed_step)}>定位到时间线</Button>
      </Descriptions.Item>}
      {report.failed_step && (
        <Descriptions.Item label="失败现场">
          {screenshot ? <ScreenshotLink href={screenshot} step={report.failed_step} /> : '暂无可查看的截图'}
        </Descriptions.Item>
      )}
    </Descriptions>
  )
}

function Report({ runId }) {
  const [section, setSection] = useState('evaluation')
  const [step, setStep] = useState(null)
  const [target, setTarget] = useState(null)
  // 回放接口必须传真实步号，避免默认假设每个任务都有第 1 步。
  const { currentData: report, error, isFetching, refetch } = useGetRunReportQuery({
    runId, section, step: section === 'replay' ? step : undefined,
  }, {
    skip: section === 'replay' && !step,
    refetchOnMountOrArgChange: true,
  })

  const targetIndex = report?.steps?.findIndex(row => row.step_no === target) ?? -1
  const columns = [
    { title: '步骤', dataIndex: 'step_no', width: 72 },
    { title: '时间', dataIndex: 'occurred_at', render: value => new Date(value).toLocaleString() },
    { title: '动作', dataIndex: 'action' },
    { title: '状态', dataIndex: 'status' },
    { title: '目标与观察', render: (_, row) => [row.target, row.observation].filter(Boolean).join(' · ') || '—' },
    { title: '错误', render: (_, row) => row.error ? `${row.error.code} · ${row.error.message}` : '—' },
    { title: '操作', render: (_, row) => (
      <Button type="link" onClick={() => { setStep(row.step_no); setSection('replay') }}>定位回放</Button>
    ) },
  ]

  return (
    <section aria-busy={isFetching}>
      <p>运行编号　{runId}　<Link to={`/runs/${encodeURIComponent(runId)}`}>查看任务详情</Link></p>
      <Tabs items={sections} activeKey={section} onChange={setSection}
        tabBarExtraContent={<Button disabled={section === 'replay' && !step}
          loading={isFetching} onClick={() => refetch()}>刷新</Button>} />
      {section === 'replay' && (
        <div className="report-step">
          <label htmlFor="replay-step">步号</label>
          <InputNumber id="replay-step" min={1} max={2147483647} precision={0}
            value={step} onChange={setStep} placeholder="输入步号" />
        </div>
      )}
      {isFetching && !report && <p role="status">正在查询…</p>}
      {error && <Alert type={error.status === 409 ? 'info' : 'error'}
        title={[error.status, error.code, error.message].filter(Boolean).join(' · ')} />}
      {report && !error && section === 'evaluation' && <Verdict report={report}
        onLocate={n => { setTarget(n); setSection('timeline') }} />}
      {report && !error && section === 'timeline' && (
        <Table key={targetIndex} rowKey="step_no" dataSource={report.steps} columns={columns} scroll={{ x: 850 }}
          pagination={{ defaultCurrent: targetIndex < 0 ? 1 : Math.floor(targetIndex / 10) + 1, pageSize: 10, showSizeChanger: false }}
          rowClassName={row => row.step_no === target ? 'eval-failed-step' : ''}
          locale={{ emptyText: '暂无执行步骤' }} size="small" />
      )}
      {report && !error && section === 'artifacts' && (
        <Table rowKey="artifact_id" dataSource={report.artifacts} size="small" scroll={{ x: 680 }}
          locale={{ emptyText: '暂无执行产物' }} columns={[
            { title: '产物编号', dataIndex: 'artifact_id' },
            { title: '类型', dataIndex: 'kind', render: kind => ({ screenshot: '截图', download: '下载文件' })[kind] || kind },
            { title: '步骤', render: (_, row) => row.step_no ?? '—' },
            { title: '截图', render: (_, row) => {
              const href = row.kind === 'screenshot' && row.run_id === runId &&
                screenshotUrl(runId, row.step_no, row.source_ref)
              return href ? <ScreenshotLink href={href} step={row.step_no} /> : '—'
            } },
            { title: '会话编号', dataIndex: 'session_id' },
          ]} />
      )}
      {section === 'replay' && !step && <Empty description="输入步号或从执行时间线选择步骤" />}
      {report && !error && section === 'replay' && step && (
        <Descriptions column={1} bordered size="small">
          <Descriptions.Item label="步骤">{report.step_no}</Descriptions.Item>
          <Descriptions.Item label="录像引用">{report.recording_ref}</Descriptions.Item>
          <Descriptions.Item label="录像偏移">{report.offset_ms} 毫秒</Descriptions.Item>
        </Descriptions>
      )}
    </section>
  )
}

export default function EvaluationPage() {
  const [params, setParams] = useSearchParams()
  const runId = params.get('runId')?.trim() || ''
  function openRun(value) {
    const next = new URLSearchParams(params)
    if (value.trim()) next.set('runId', value.trim())
    else next.delete('runId')
    setParams(next)
    window.scrollTo(0, 0)
  }
  return (
    <main className="evaluation-page">
      <div className="eval-heading">
        <h1>测评中心</h1>
        <Input.Search key={`search-${runId}`} defaultValue={runId} allowClear enterButton="查询"
          aria-label="运行编号" placeholder="输入运行编号查看详情" onSearch={openRun} />
      </div>
      {runId ? <>
        <Button className="eval-back" icon={<ArrowLeft size={16} />} onClick={() => openRun('')}>返回测评历史</Button>
        <Report key={runId} runId={runId} />
      </> : <EvaluationOverview />}
    </main>
  )
}
