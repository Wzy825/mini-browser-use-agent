import { useState } from 'react'
import { Plus, RefreshCw, ChevronLeft, ChevronRight } from 'lucide-react'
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
  const [currentPage, setCurrentPage] = useState(1)
  const pageSize = 10
  // 列表包含演示样例和自己创建的本地任务。
  const [runs, setRuns] = useState(() => listRuns())
  const visibleRuns = runs.filter(run => filter === 'all' || run.status === filter)
  
  const totalPages = Math.ceil(visibleRuns.length / pageSize)
  const pageNumbers = Array.from(
    {length: totalPages},
    (_, index) => index + 1
  )

  const startIndex = (currentPage - 1) * pageSize
  const paginatedRuns = visibleRuns.slice(
    startIndex,
    startIndex + pageSize
  )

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
            <button
              className="secondary-button"
              aria-label="刷新本地任务"
              onClick={() => setRuns(listRuns())}
            >
              <RefreshCw size={18} strokeWidth={1.8} aria-hidden="true" />
            </button>
            <button className="primary-button" onClick={() => setPanelOpen(true)}>
              <Plus size={18} strokeWidth={1.8} aria-hidden="true" />
              新建任务
            </button>
          </div>
        </div>
        <div className="task-filters" aria-label="按任务状态筛选">
          {[
            ['all', '全部'],
            ['pending', '启动中'],
            ['running', '运行中'],
            ['paused', '已暂停'],
            ['succeeded', '已完成'],
            ['failed', '失败'],
          ].map(([value, label]) => (
            <button 
              key={value} 
              className={filter === value ? 'filter-active' : ''} 
              aria-pressed={filter === value} 
              onClick={() => {
                setFilter(value)
                setCurrentPage(1)
              }}
            >
              {/* 除了全部，其他状态都显示圆点 */}
              {value !== 'all' && (
                <span className={`status-dot status-dot--${value}`} />
              )}
              {label} 
              <span>
                {value === 'all' 
                  ? runs.length
                  : runs.filter(run => run.status === value).length}
              </span>
            </button>
          ))}
        </div>
        <div className="task-table-scroll">
          <table className="task-table">
            <thead>
              <tr>
                <th>任务名称</th>
                <th>状态</th>
                <th>工作流</th>
                <th>发起人</th>
                <th>运行时长</th>
                <th>结果</th>
                <th aria-label="操作"></th>
              </tr>
            </thead>
            <tbody>
              {paginatedRuns.map(run => (
                <tr key={run.runId}>
                  <td>
                    <strong>{run.title || run.goal || '浏览器任务'}</strong>
                    <small>{run.title ? run.goal : run.startUrl || run.runId}</small>
                  </td>
                  <td>
                    <span className={`status-badge status-badge--${run.status}`}>
                      {statusLabels[run.status] || run.status}
                    </span>
                  </td>
                  {/* 列表接口尚未约定这三个展示字段，缺失时显示占位符 */}
                  <td>{run.workflowName || '—'}</td>
                  <td>{run.creatorName ? `${run.creatorName}（示例）` : '—'}</td>
                  <td>{run.durationText || '—'}</td>
                  <td className="muted">{{ succeeded: '成功', failed: '执行异常' }[run.status] || '—'}</td>
                  <td>
                    <Link className="table-link" to={`/runs/${encodeURIComponent(run.runId)}`}>查看</Link>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {visibleRuns.length === 0 && <div className="task-empty"><h2>暂无{filter === 'all' ? '' : '此状态的'}任务</h2></div>}
        </div>

        {/*底部总结栏以及页码 */}
        <footer className='task-list-footer'>
          <span>共{visibleRuns.length}条记录</span>

          <div className="pagination">
              <button 
                type="button" 
                aria-label="上一项"
                disabled = {currentPage === 1}
                onClick={() => setCurrentPage(currentPage - 1)}
              >
                  <ChevronLeft size={16}/>
              </button>

              {/*动态生成页码按钮 */}
              {pageNumbers.map(page => (
                <button
                  key={page}
                  type="button"
                  className={currentPage === page ? 'page-active' : ''}
                  onClick={()=> setCurrentPage(page)}
                >
                  {page}
                </button>
              ))}
              <button 
                type="button" 
                aria-label="下一项"
                disabled = {currentPage >= totalPages}
                onClick={() => setCurrentPage(currentPage + 1)}
              >
                <ChevronRight size={16}/>
              </button>

              <span className="page-size">10 条/页</span>
          </div>
        </footer>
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
