import {useEffect, useState} from 'react'
import BrowserPreview from '../components/BrowserPreview'
import {useParams} from 'react-router-dom'
//当前查询的时浏览器本地保存的mock任务
import { getRun } from '../mocks/runs'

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
    return <p>正在加载任务。。。</p>
  }
  if(error) {
    return <p role = "alert">{error}</p>
  }

  // 默认展示任务查询结果；切换样例时只替换传给预览组件的数据。
  let previewSession = run.session
  let previewError = run.error

  if (previewExample === 'starting') {
    previewSession = null
    previewError = null
  } else if (previewExample === 'ready') {
    previewSession = {
      sessionId: 'session_mock_001',
      status: 'ready',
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
    <main>
      <h1>任务详情</h1>
      <p>任务编号： {run.runId}</p>
      <p>任务状态： {run.status}</p>

      <div>
        <label htmlFor="preview-example">预览样例：</label>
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
        <p>样例切换仅影响预览展示，不改变任务状态。</p>
      </div>

      <BrowserPreview session={previewSession} error={previewError} />
    </main>
  )
}
