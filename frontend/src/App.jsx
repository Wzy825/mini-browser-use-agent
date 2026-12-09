import { Routes, Route } from 'react-router-dom'
import CreateRunPage from './pages/CreateRunPage'
import RunDetailPage from './pages/RunDetailPage'
// import BrowserPreview from './pages/BrowserPreview'

export default function App() {
  // const [message, setMessage] = useState('正在连接后端…')

  // useEffect(() => {
  //   const controller = new AbortController()

  //   axios.get('/health', { signal: controller.signal })
  //     .then(({ data }) => setMessage(`后端状态：${data.status}`))
  //     .catch(() => {
  //       if (!controller.signal.aborted) {
  //         setMessage('请求失败，请检查 Go 服务和 Vite 代理')
  //       }
  //     })

  //   return () => controller.abort()
  // }, [])

  return (
    <Routes>
      {/*显示创建页*/ }
      <Route path='/' element={<CreateRunPage />} />
      {/*显示任务详情页*/}
      <Route path='/runs/:runId' element = {<RunDetailPage />}></Route>
    </Routes>
  )
}
