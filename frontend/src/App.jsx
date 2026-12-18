import { Link, NavLink, Routes, Route } from 'react-router-dom'
import HomePage from './pages/HomePage'
import CreateRunPage from './pages/CreateRunPage'
import RunDetailPage from './pages/RunDetailPage'
import { lazy, Suspense } from 'react'
const BrowserPage = lazy(() => import('./pages/BrowserPage'))
const EvaluationPage = lazy(() => import('./pages/EvaluationPage'))
import {List, House, PanelTop, Workflow, UserRound, ChartColumn, CircleUserRound, ChevronDown} from 'lucide-react'

export default function App() {
  //使用本地日期，分别取出年，月，日
  const today = new Date()
  const currentDate = [
    today.getFullYear(),
    //月份从0开始计数，所以需要加1
    String(today.getMonth() + 1).padStart(2, '0'),
    String(today.getDate()).padStart(2, '0')
  ].join('-')

  return (
    <div className="app-shell">
      <header className="app-header">
        <Link className="brand" to="/"><span className="brand-mark">M</span> Mini Browser Use Agent</Link>
        <div className="header-actions">
          <time dateTime={currentDate}>{currentDate}</time>
          <span className="header-divider" aria-hidden="true"/>
          <span className="header-profile">
            <CircleUserRound size={20} strokeWidth={1.8}/>
            <span>Profile</span>
            <ChevronDown size={20} strokeWidth={1.8}/>
          </span>
        </div>
      </header>
      <div className="app-body">
        <nav className="sidebar" aria-label="主导航">
          {/* 未实现页面只展示规划入口，不提供无效链接。 */}
          <NavLink className="nav-item" to="/" end>
            <House size={20} strokeWidth={1.8}/>
            <span>首页</span>
          </NavLink>
          <NavLink className="nav-item" to="/runs">
            <List size={20} strokeWidth={1.8}/>
            <span>任务</span>
          </NavLink>
          <NavLink className="nav-item" to="/browsers">
            <PanelTop size={20} strokeWidth={1.8}/>
            <span>浏览器</span>
          </NavLink>
          <span className="nav-item unavailable">
            <Workflow size={20} strokeWidth={1.8}/>
            <span>工作流</span>
            <small>待开发</small>
          </span>
          <span className="nav-item unavailable">
            <UserRound size={20} strokeWidth={1.8}/>
            <span>Profile</span>
            <small>待开发</small>
          </span>
          <NavLink className="nav-item" to="/evaluation">
            <ChartColumn size={20} strokeWidth={1.8}/>
            <span>测评中心</span>
          </NavLink>
        </nav>
        <div className="app-content">
          <Routes>
            <Route path="/evaluation" element={
              <Suspense fallback={<div role="status">正在加载测评中心…</div>}>
                <EvaluationPage />
              </Suspense>
            } />
            <Route path="/browsers" element={
              <Suspense fallback={<div role="status">正在加载浏览器…</div>}>
                <BrowserPage />
              </Suspense>
            } />
            <Route path="/" element={<HomePage />} />
            <Route path="/runs" element={<CreateRunPage />} />
            <Route path="/runs/:runId" element={<RunDetailPage />} />
            <Route path="*" element={<div className="page-message"><h1>页面不存在</h1><Link to="/runs">返回任务</Link></div>} />
          </Routes>
        </div>
      </div>
    </div>
  )
}
