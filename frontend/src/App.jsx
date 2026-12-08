import { useEffect, useState } from 'react'
import axios from 'axios'
import CreateRunPage from './pages/CreateRunPage'
import RunDetailPage from './pages/RunDetailPage'
import BrowserPreview from './pages/BrowserPreview'

export default function App() {
  const [message, setMessage] = useState('正在连接后端…')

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
    <>
      {/* <h1>{message}</h1> */}
      <CreateRunPage />
      {/* <RunDetailPage />
      <BrowserPreview /> */}
    </>
  )
}
