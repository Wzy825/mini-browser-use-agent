import {useEffect, useState} from 'react'
import BrowserPreview from '../components/BrowserPreview'
import {Link, useParams} from 'react-router-dom'
import './RunDetailPage.css'
//当前查询的时浏览器本地保存的mock任务
import { getRun } from '../services/runs'

export default function RunDetailPage() {

  const {runId} = useParams()
  const [run, setRun] = useState(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  // 样例仅影响预览显示，不修改保存的任务。
  const [previewExample, setPreviewExample] = useState('current')

  useEffect(() => {
    //标记是否还允许更新页面
    let active = true
    //Effect本身不能写为异步函数，所以在它内部定义一个异步函数
    async function loadRun() {
      setLoading(true)
      setError('')
      setRun(null)

      try {
        //等待mock返回这个编号对应的任务
        const data = await getRun(runId)
        if(active) {
          setRun(data)
        }
      } catch(error) {
          if(active) {
            setError(
              //优先使用接口返回的错误提示
              error.response?.data?.error?.message ?? error.message,
            )
          }
        } finally {
          if(active) {
            setLoading(false)
          }
        }
    }

    loadRun()

    return () => {
      //让旧查询的结果失效，避免它回来之后覆盖新任务的数据
      active = false
    }
  }, [runId])

  if(loading) {
    return <div className="page-message" role="status">正在加载任务…</div>
  }
  if(error) {
    return <div className="page-message"><h1>无法加载任务</h1><p role="alert" className="inline-error">{error}</p><Link to="/runs">← 返回任务列表</Link></div>
  }

  // 默认展示任务查询结果；切换样例时只替换传给预览组件的数据。
  let previewSession = run.session
  let previewError = run.error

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
      <Link className="breadcrumb" to="/runs">← 任务 / 任务详情</Link>
      <header className="run-heading">
        <h1>{run.goal || '浏览器任务'}</h1>
        <span className={`status-badge status-badge--${run.status}`}>
          {({ pending: '启动中', running: '运行中', paused: '已暂停', succeeded: '已完成', failed: '失败' })[run.status] || run.status}
        </span>
      </header>

      {/* 产品方案：浏览器为左侧主工作区，右侧展示任务和进度。 */}
      <div className="run-workspace">
        <BrowserPreview session={previewSession} error={previewError} />
        <aside className="run-information" aria-label="任务信息">
          <section className="run-information-section">
            <p className="section-eyebrow">任务</p>
            <h2>{run.goal || '浏览器任务'}</h2>
            <dl className="run-metadata">
              <dt>运行编号</dt><dd>{run.runId}</dd>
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
