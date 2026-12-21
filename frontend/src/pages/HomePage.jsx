import { useState } from 'react'
import { Link } from 'react-router-dom'
import { ArrowRight, Plus } from 'lucide-react'
import { cases } from '../mocks/cases'
import { useGetRunsQuery } from '../api/runsApi'
import CasePreview from '../components/CasePreview'
import './HomePage.css'

const categories = ['全部', ...new Set(cases.map(item => item.category))]
const labels = { pending: '启动中', running: '运行中', paused: '已暂停', succeeded: '运行完成', failed: '失败', blocked: '执行受阻' }

function RecentRun() {
  // 与任务列表共享缓存，回到首页时重新确认任务状态。
  const { data, isLoading, isFetching, error, refetch } = useGetRunsQuery(undefined, {
    refetchOnMountOrArgChange: true,
  })
  const runs = data?.items ?? []
  // 后端按创建时间倒序返回。Mock 样例排在前面，优先找有创建时间的任务。
  const run = runs.find(item => item.createdAt) ?? runs.find(item => item.status === 'succeeded') ?? runs[0]

  return (
    <section className="recent-run">
      <div className="home-row">
        <h2>最近运行</h2>
        <Link to="/runs">查看全部 <ArrowRight size={16} /></Link>
      </div>
      {isLoading && <p role="status">正在加载最近运行记录…</p>}
      {error && (
        <p role="alert">
          {run ? '更新失败，当前显示上次的记录。' : '最近运行记录加载失败。'}
          <button className="table-link" onClick={() => refetch()} disabled={isFetching}>重试</button>
        </p>
      )}
      {run && (
        <div className="recent-entry">
          <span className={`status-badge status-badge--${run.status}`}>{labels[run.status] || run.status}</span>
          <strong>{run.title || run.goal}</strong>
          <span>{run.createdAt ? new Date(run.createdAt).toLocaleString('zh-CN') : '示例任务'}</span>
          <span>时长 {run.durationText || '—'}</span>
          <Link className="table-link" to={`/runs/${encodeURIComponent(run.runId)}`}>
            {run.status === 'succeeded' ? '查看结果' : '查看详情'}
          </Link>
        </div>
      )}
      {!isLoading && !error && !run && <p>暂无运行记录</p>}
    </section>
  )
}

export default function HomePage() {
  const [category, setCategory] = useState('全部')
  const visibleCases = cases.filter(item => category === '全部' || item.category === category)

  return (
    <main className="case-home">
      <header className="home-row">
        <div>
          <h1>从案例开始</h1>
          <p>选择一个案例，修改参数后运行</p>
        </div>
        <Link className="primary-button" to="/runs?new=1"><Plus size={21} />新建任务</Link>
      </header>

      <div className="case-filters" role="group" aria-label="案例分类">
        {categories.map(name => (
          <button key={name} aria-pressed={category === name} onClick={() => setCategory(name)}>
            {name}
          </button>
        ))}
      </div>

      <section className="case-grid" aria-label="任务案例">
        {visibleCases.map(item => (
          <article key={item.id} className="case-card">
            <CasePreview id={item.id} />
            <h2>{item.title}</h2>
            <div className="home-row">
              <p>{item.description}</p>
              <Link to={`/runs?case=${item.id}`} aria-label={`使用此案例：${item.title}`}>使用此案例</Link>
            </div>
          </article>
        ))}
      </section>
      <RecentRun />
    </main>
  )
}
