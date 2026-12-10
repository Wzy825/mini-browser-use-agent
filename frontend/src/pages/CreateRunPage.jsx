import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { createRun, listRuns } from '../mocks/runs'
import './CreateRunPage.css'

const statusLabels = { pending: '启动中', running: '运行中', paused: '已暂停', succeeded: '已完成', failed: '失败' }

export default function CreateRunPage() {
  const navigate = useNavigate()
  const [panelOpen, setPanelOpen] = useState(true)
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')
  const [filter, setFilter] = useState('all')
  // 只展示本地已有任务，不伪造其他用户或执行结果。
  const [runs, setRuns] = useState(() => listRuns())
  const visibleRuns = runs.filter(run => filter === 'all' || run.status === filter)

  async function handleSubmit(event) {
    event.preventDefault()
    if (submitting) return
    const formData = new FormData(event.currentTarget)
    const goal = formData.get('goal').trim()
    const startUrl = formData.get('startUrl').trim()
    if (!goal || !startUrl) {
      setError('请填写任务目标和测试页地址')
      return
    }
    setSubmitting(true)
    setError('')
    try {
      const created = await createRun({ goal, startUrl })
      navigate(`/runs/${encodeURIComponent(created.runId)}`)
    } catch (error) {
      setError(error.message || '创建失败，请稍后重试')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <main className={`tasks-page ${panelOpen ? 'tasks-page--with-panel' : ''}`}>
      <section className="task-list-section" aria-labelledby="tasks-heading">
        <div className="page-heading">
          <h1 id="tasks-heading">任务</h1>
          <div className="heading-actions">
            <button className="secondary-button" aria-label="刷新本地任务" onClick={() => setRuns(listRuns())}>↻</button>
            <button className="primary-button" onClick={() => setPanelOpen(true)}>＋ 新建任务</button>
          </div>
        </div>
        <div className="task-filters" aria-label="按任务状态筛选">
          {[['all', '全部'], ['pending', '启动中'], ['running', '运行中'], ['succeeded', '已完成'], ['failed', '失败']].map(([value, label]) => (
            <button key={value} className={filter === value ? 'filter-active' : ''} aria-pressed={filter === value} onClick={() => setFilter(value)}>{label} <span>{value === 'all' ? runs.length : runs.filter(run => run.status === value).length}</span></button>
          ))}
        </div>
        <div className="task-table-scroll">
          <table className="task-table">
            <thead><tr><th>任务名称</th><th>状态</th><th>创建时间</th><th>结果</th><th>操作</th></tr></thead>
            <tbody>{visibleRuns.map(run => <tr key={run.runId}>
              <td><strong>{run.goal || '浏览器任务'}</strong><small>{run.startUrl || run.runId}</small></td>
              <td><span className={`status-badge status-badge--${run.status}`}>{statusLabels[run.status] || run.status}</span></td>
              <td className="table-date">{run.createdAt ? new Date(run.createdAt).toLocaleString('zh-CN') : '—'}</td>
              <td className="muted">{run.status === 'succeeded' ? '已完成' : '—'}</td>
              <td><Link className="table-link" to={`/runs/${encodeURIComponent(run.runId)}`}>查看</Link></td>
            </tr>)}</tbody>
          </table>
          {visibleRuns.length === 0 && <div className="task-empty"><h2>暂无{filter === 'all' ? '' : '此状态的'}任务</h2></div>}
        </div>
        <footer className="task-list-footer">共 {visibleRuns.length} 条记录</footer>
      </section>
      {panelOpen && <aside className="create-panel" aria-labelledby="create-heading">
        <div className="panel-heading"><h2 id="create-heading">新建任务</h2><button className="close-button" aria-label="关闭新建任务" onClick={() => setPanelOpen(false)}>×</button></div>
        <form className="create-form" onSubmit={handleSubmit} aria-busy={submitting}>
          <div className="form-field"><label htmlFor="goal">任务目标 <span>*</span></label><textarea name="goal" id="goal" required rows={6} /></div>
          <div className="form-field"><label htmlFor="startUrl">测试页地址 <span>*</span></label><input id="startUrl" name="startUrl" type="url" required placeholder="https://example.test/demo" /></div>
          {error && <p className="inline-error" role="alert">{error}</p>}
          <div className="form-submit"><button className="primary-button" type="submit" disabled={submitting}>{submitting ? '正在创建…' : '▷ 运行任务'}</button></div>
        </form>
      </aside>}
    </main>
  )
}
