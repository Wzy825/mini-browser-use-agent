import { Alert, Button, Empty, Pagination, Skeleton } from 'antd'
import { ChevronRight, RefreshCw } from 'lucide-react'
import { Link, useSearchParams } from 'react-router-dom'
import { useGetEvaluationOverviewQuery } from '../api/evaluation'
import { isWaitingRun } from '../constants/runControl'

const statuses = {
  pending: '启动中', running: '运行中', paused: '已暂停', human: '等待人工协助', approval: '等待审批',
  blocked: '执行受阻', succeeded: '执行成功', failed: '执行失败', canceled: '已停止',
}
const results = { true: '通过', false: '未通过', null: '未评测' }
const pageSize = 10
const date = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false,
})

function statusKey({ status, wait_reason: waitReason }) {
  return isWaitingRun({ status, waitReason }) ? waitReason : status
}

export function ExecutionStatus({ run }) {
  return <span className={`status-badge status-badge--${run.status}`}>{statuses[statusKey(run)] || run.status}</span>
}

function rate(count, total) {
  return total ? `${Number((100 * count / total).toFixed(1))}%` : '—'
}

function duration(ms) {
  if (!Number.isFinite(ms)) return '—'
  if (ms < 1000) return `${Number(ms.toFixed(1))} ms`
  return `${Number((ms / 1000).toFixed(2))} 秒`
}

function Metrics({ data }) {
  const { items, finished, succeeded, evaluated, passed, timed, average_ms } = data
  return (
    <dl className="eval-metrics" aria-label="全部任务统计">
      <div><dt>任务总数</dt><dd>{items.length}</dd><dd>已结束 {finished} 项</dd></div>
      <div><dt>执行成功率</dt><dd>{rate(succeeded, finished)}</dd><dd>{succeeded} 成功 / {finished} 已结束</dd></div>
      <div><dt>测评通过率</dt><dd>{rate(passed, evaluated)}</dd><dd>{passed} 通过 / {evaluated} 已评测</dd></div>
      <div><dt>平均执行耗时</dt><dd>{duration(average_ms)}</dd><dd>{timed} 项有记录，不含排队</dd></div>
    </dl>
  )
}

function Filter({ label, value, options, onChange }) {
  return (
    <select aria-label={label} value={value} onChange={event => onChange(event.target.value)}>
      <option value="">全部{label}</option>
      {Object.entries(options).map(([key, text]) => <option key={key} value={key}>{text}</option>)}
    </select>
  )
}

function History({ data }) {
  const [params, setParams] = useSearchParams()
  const status = params.get('status') || ''
  const verdict = params.get('verdict') || ''
  const category = params.get('category') || ''
  const filtered = data.items.filter(row => (!status || statusKey(row) === status) &&
    (!verdict || String(row.passed) === verdict) && (!category || row.category === category))
  const lastPage = Math.max(1, Math.ceil(filtered.length / pageSize))
  const page = Math.min(lastPage, Math.max(1, parseInt(params.get('page'), 10) || 1))
  const groups = Object.entries(data.categories).sort((a, b) => b[1] - a[1])
  const failures = groups.reduce((sum, [, count]) => sum + count, 0)

  function change(key, value) {
    const next = new URLSearchParams(params)
    next.delete('page')
    if (value) next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: true })
  }

  return (
    <>
      <section className="eval-causes">
        <div className="eval-heading">
          <h2>失败原因 <small>{failures} 项</small></h2>
          {failures > 0 && <span>含执行失败、受阻和标题不符，点击分类筛选</span>}
        </div>
        {failures === 0 ? <p>暂无失败记录</p> : (
          <div className="eval-bars">
            {groups.map(([name, count]) => (
              <button key={name} type="button" aria-pressed={category === name}
                onClick={() => change('category', category === name ? '' : name)}>
                {name}
                <span aria-hidden="true"><i style={{ width: rate(count, failures) }} /></span>
                <b>{count} 项</b>
                <small>{rate(count, failures)}</small>
              </button>
            ))}
          </div>
        )}
      </section>
      <section className="eval-history">
        <div className="eval-heading">
          <h2>测评历史 <small aria-live="polite">{filtered.length} 项</small></h2>
          <div className="eval-filters">
            {category && <Button onClick={() => change('category', '')} aria-label="清除原因筛选">{category} ×</Button>}
            <Filter label="执行状态" options={statuses} value={status} onChange={value => change('status', value)} />
            <Filter label="测评结果" options={results} value={verdict} onChange={value => change('verdict', value)} />
            {(status || verdict || category) && <Button type="link" onClick={() => setParams({}, { replace: true })}>重置</Button>}
          </div>
        </div>
        {filtered.length === 0 ? <Empty description="没有符合筛选条件的任务" /> : (
          <table>
            <thead><tr><th>任务 / 运行编号</th><th>创建时间</th><th>执行状态</th><th>测评结果</th><th>耗时</th><th>失败原因</th><th>操作</th></tr></thead>
            <tbody>
              {filtered.slice((page - 1) * pageSize, page * pageSize).map(row => {
                const next = new URLSearchParams(params)
                next.set('runId', row.run_id)
                return (
                  <tr key={row.run_id}>
                    <td>{row.goal || row.run_id}{row.goal && <small>{row.run_id}</small>}</td>
                    <td>{row.created_at ? date.format(new Date(row.created_at)) : '—'}</td>
                    <td><ExecutionStatus run={row} /></td>
                    <td data-result={String(row.passed)}>{results[row.passed]}</td>
                    <td data-label="耗时">{duration(row.duration_ms)}</td>
                    <td data-label="原因">{row.category || '—'}</td>
                    <td><Link to={{ search: next.toString() }} aria-label={`查看 ${row.run_id} 详情`}
                      onClick={() => window.scrollTo(0, 0)}>
                      {row.category ? '失败详情' : '查看详情'}<ChevronRight size={15} />
                    </Link></td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        )}
        <Pagination hideOnSinglePage showSizeChanger={false} current={page} pageSize={pageSize}
          total={filtered.length} onChange={n => change('page', n)} />
      </section>
    </>
  )
}

export default function EvaluationOverview() {
  const { data, error, isFetching, refetch } = useGetEvaluationOverviewQuery(undefined, { refetchOnMountOrArgChange: true })
  return (
    <div aria-busy={isFetching}>
      <div className="eval-heading eval-summary">
        <h2>全部任务</h2>
        <Button loading={isFetching} icon={<RefreshCw size={15} />} onClick={refetch}>刷新</Button>
      </div>
      {error ? <Alert type="error" title="测评数据加载失败" description={error.message} /> :
        !data ? <Skeleton active /> : (
          <>
            <Metrics data={data} />
            {data.items.length ? <History data={data} /> :
              <Empty description="暂无任务记录"><Link to="/runs">前往任务页创建任务</Link></Empty>}
          </>
        )}
    </div>
  )
}
