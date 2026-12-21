import { useState } from 'react'
import {
  Plus, RefreshCw, ChevronLeft, ChevronRight, ChevronDown, X, Play, Trash2,
  UserRound, Table2, FileText, Braces, Clock3, SquarePlay, ShieldCheck,
} from 'lucide-react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { cases } from '../mocks/cases'
import {
  runsApi,
  useCreateRunMutation,
  useGetRunsQuery
} from '../api/runsApi'
import './CreateRunPage.css'

const statusLabels = { pending: '启动中', running: '运行中', paused: '已暂停', blocked: '执行受阻', succeeded: '已完成', failed: '失败' }

// 下拉选项仅用于本地样例，真实配置以后端接口为准。
const formatIcons = {
  '结构化表格（Markdown）': Table2,
  '纯文本': FileText,
  JSON: Braces,
}

const fields = [
  { name: 'profile', label: 'Profile', icon: UserRound, options: ['通用助手（默认）', '调研助手'] },
  { name: 'format', label: '输出格式', options: Object.keys(formatIcons) },
  { name: 'timeLimit', label: '运行时限', icon: Clock3, options: ['30 分钟', '15 分钟', '60 分钟'] },
]

function TaskSelect({ name, label, icon, options }) {
  const [value, setValue] = useState(options[0])
  // 输出格式按选中值切换图标，其余下拉框沿用固定图标。
  const Icon = name === 'format' ? formatIcons[value] : icon

  return (
    <div className="form-field">
      <label htmlFor={name}>{label} <span>*</span></label>
      <div className="task-select">
        <Icon size={18} aria-hidden="true" />
        <select id={name} name={name} required value={value} onChange={event => setValue(event.target.value)}>
          {options.map(option => <option key={option}>{option}</option>)}
        </select>
        <ChevronDown size={17} aria-hidden="true" />
      </div>
    </div>
  )
}

function TaskSwitch({ name, icon: Icon, label, description }) {
  return (
    <label className="task-switch">
      <Icon size={20} aria-hidden="true" />
      <span>
        <strong>{label}</strong>
        <small>{description}</small>
      </span>
      <input type="checkbox" role="switch" name={name} defaultChecked />
    </label>
  )
}

function TaskGoal({ initialGoal }) {
  const [goal, setGoal] = useState(initialGoal)

  return (
    <div className="form-field">
      <label htmlFor="goal">任务目标 <span>*</span></label>
      <div className="goal-input">
        <textarea
          id="goal" name="goal" required maxLength={1000}
          placeholder="请输入任务目标"
          value={goal}
          onChange={event => setGoal(event.target.value)}
        />
        <span>{goal.length} / 1000</span>
      </div>
    </div>
  )
}

export default function CreateRunPage() {
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const selectedCase = cases.find(item => item.id === params.get('case'))
  const panelOpen = Boolean(selectedCase) || params.has('new')
  // 请求状态交给 RTK Query，表单校验提示由页面管理。
  const [createRun, { isLoading: submitting, error: createError, reset }] = useCreateRunMutation()
  const [validationError, setValidationError] = useState('')
  const error = validationError || (createError && (createError.message || '创建失败，请稍后重试'))
  const [filter, setFilter] = useState('all')
  const [requestedPage, setCurrentPage] = useState(1)
  const pageSize = 10
  // 从完整列表判断是否刷新，切换筛选或页码不会漏掉进行中的任务。
  const { shouldPoll } = runsApi.endpoints.getRuns.useQueryState(undefined, {
    selectFromResult: ({ data }) => ({
      shouldPoll: data?.items?.some(run => ['pending', 'running', 'paused'].includes(run.status)),
    }),
  })
  // 获取任务列表，由 RTK Query 管理请求状态和缓存
  const {
    data,
    isLoading,
    isFetching,
    error: listError,
    refetch
  } = useGetRunsQuery(undefined, {
    pollingInterval: shouldPoll ? 5000 : 0,
    skipPollingIfUnfocused: true,
    refetchOnFocus: true,
    refetchOnMountOrArgChange: true,
  })
  // 数据还没有返回时，使用空数组
  const runs = data?.items ?? []
  const visibleRuns = runs.filter(run => filter === 'all' || run.status === filter)
  
  const totalPages = Math.ceil(visibleRuns.length / pageSize)
  // 轮询后筛选结果变少时，回到最后一个有效页。
  const currentPage = Math.min(requestedPage, Math.max(1, totalPages))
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
    const expectedTitle = formData.get('expectedTitle').trim()
    if (!goal || !startUrl) {
      setValidationError('请填写任务目标和测试页地址')
      return
    }
    setValidationError('')
    const { data: created } = await createRun({
      goal,
      startUrl,
      expectedTitle: expectedTitle || undefined,
      mockSettings: {
        profile: formData.get('profile'),
        format: formData.get('format'),
        timeLimit: formData.get('timeLimit'),
        record: formData.has('record'),
        confirmSensitive: formData.has('confirmSensitive'),
      },
    })

    // 请求失败时留在表单，错误信息由 Hook 提供。
    if (created?.runId) {
      navigate(`/runs/${encodeURIComponent(created.runId)}`)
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
              aria-label="刷新任务列表"
              onClick={() => refetch()}
              disabled={isFetching}
            >
              <RefreshCw size={18} strokeWidth={1.8} aria-hidden="true" />
            </button>
            <button className="primary-button" onClick={() => setParams({ new: '1' })}>
              <Plus size={18} strokeWidth={1.8} aria-hidden="true" />
              新建任务
            </button>
          </div>
        </div>
        <div className="task-filters" aria-label="按任务状态筛选">
          {[
            ['all', '全部'],
            ...Object.entries(statusLabels),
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
                <th>操作</th>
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
                    <div className="task-row-actions">
                      <Link className="table-link" to={`/runs/${encodeURIComponent(run.runId)}`}>查看</Link>
                      <span title="删除功能暂未开放">
                        <button type="button" disabled aria-label="删除任务（暂未开放）">
                          <Trash2 size={16} aria-hidden="true" />
                        </button>
                      </span>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {/* 首次加载任务列表 */}
          {isLoading && (
            <div className="task-empty">
              <h2>正在加载任务...</h2>
            </div>
          )}

          {/* 请求失败 */}
          {listError && (
            <div className="task-empty" role="alert">
              <h2>任务列表加载失败</h2>
              <p>{listError.message}</p>
            </div>
          )}

          {/* 请求成功，但没有符合条件的任务 */}
          {!isLoading && !listError && visibleRuns.length === 0 && (
            <div className="task-empty">
              <h2>暂无{filter === 'all' ? '' : '此状态的'}任务</h2>
            </div>
          )}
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
        <div className="panel-heading">
          <h2 id="create-heading">新建任务</h2>
          <button className="close-button" aria-label="关闭新建任务" disabled={submitting} onClick={() => {
            reset()
            setValidationError('')
            setParams({}, { replace: true })
          }}>
            <X size={20} />
          </button>
        </div>
        <form key={selectedCase?.id ?? 'new'} className="create-form" onSubmit={handleSubmit} aria-busy={submitting}>
          <TaskGoal initialGoal={selectedCase?.goal ?? ''} />
          <div className="form-field">
            <label htmlFor="startUrl">测试页地址 <span>*</span></label>
            <input id="startUrl" name="startUrl" type="url" required placeholder="https://example.test/demo" />
            <label htmlFor="expectedTitle">预期页面标题（可选）</label>
            <input id="expectedTitle" name="expectedTitle" type="text" placeholder="例如：Example Domain" />
          </div>
          {fields.map(field => (
            <TaskSelect key={field.name} {...field} />
          ))}
          <div>
            <TaskSwitch name="record" icon={SquarePlay} label="保存录像"
              description="记录任务执行过程，便于回放与复盘" />
            <TaskSwitch name="confirmSensitive" icon={ShieldCheck} label="敏感操作前确认"
              description="涉及登录、支付、下单等敏感操作时暂停并确认" />
          </div>
          {error && <p className="inline-error" role="alert">{error}</p>}
          <div className="form-submit">
            <button className="primary-button" type="submit" disabled={submitting}>
              <Play size={21} aria-hidden="true" />
              {submitting ? '正在创建…' : '运行任务'}
            </button>
          </div>
        </form>
      </aside>}
    </main>
  )
}
