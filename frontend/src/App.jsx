import { Link, Routes, Route } from 'react-router-dom'
import CreateRunPage from './pages/CreateRunPage'
import RunDetailPage from './pages/RunDetailPage'

export default function App() {
  return (
    <div className="app-shell">
      <header className="app-header">
        <Link className="brand" to="/"><span className="brand-mark">M</span> Mini Browser Use Agent</Link>
        <span className="muted">Mock</span>
      </header>
      <div className="app-body">
        <nav className="sidebar" aria-label="主导航">
          {/* 未实现页面只展示规划入口，不提供无效链接。 */}
          <span className="nav-item unavailable">⌂ 首页 <small>待开发</small></span>
          <Link className="nav-item selected" to="/">☷ 任务</Link>
          <span className="nav-item unavailable">▣ 浏览器 <small>待开发</small></span>
          <span className="nav-item unavailable">◇ 工作流 <small>待开发</small></span>
          <span className="nav-item unavailable">◎ Profile <small>待开发</small></span>
          <span className="nav-item unavailable">▥ 评测中心 <small>待开发</small></span>
        </nav>
        <div className="app-content">
          <Routes>
            <Route path="/" element={<CreateRunPage />} />
            <Route path="/runs/:runId" element={<RunDetailPage />} />
            <Route path="*" element={<div className="page-message"><h1>页面不存在</h1><Link to="/">返回任务</Link></div>} />
          </Routes>
        </div>
      </div>
    </div>
  )
}
