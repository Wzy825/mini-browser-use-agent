import { Link, NavLink, Routes, Route } from 'react-router-dom'
import HomePage from './pages/HomePage'
import RunsPage from './pages/RunsPage'
import RunDetailPage from './pages/RunDetailPage'
import { lazy, Suspense, useState } from 'react'
const BrowserPage = lazy(() => import('./pages/BrowserPage'))
const ProfilePage = lazy(() => import('./pages/ProfilePage'))
const EvaluationPage = lazy(() => import('./pages/EvaluationPage'))
const WorkflowPage = lazy(() => import('./pages/WorkflowPage'))
import {List, House, PanelTop, Workflow, UserRound, ChartColumn, CircleUserRound, ChevronDown} from 'lucide-react'

export default function App() {
  // 初始化时读取本地日期，后续渲染复用同一个值。
  const [today] = useState(() => new Date())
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
          <NavLink className="nav-item" to="/workflows">
            <Workflow size={20} strokeWidth={1.8}/>
            <span>工作流</span>
          </NavLink>
          <NavLink className="nav-item" to="/profiles">
            <UserRound size={20} strokeWidth={1.8}/>
            <span>Profile</span>
          </NavLink>
          <NavLink className="nav-item" to="/evaluation">
            <ChartColumn size={20} strokeWidth={1.8}/>
            <span>测评中心</span>
          </NavLink>
        </nav>
        <div className="app-content">
          <Routes>
            <Route path="/profiles" element={
              <Suspense fallback={<div role="status">正在加载 Profile…</div>}>
                <ProfilePage />
              </Suspense>
            } />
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
            <Route path="/workflows" element={
              <Suspense fallback={<div role="status">正在加载工作流…</div>}>
                <WorkflowPage />
              </Suspense>
            } />
            <Route path="/" element={<HomePage />} />
            <Route path="/runs" element={<RunsPage />} />
            <Route path="/runs/:runId" element={<RunDetailPage />} />
            <Route path="*" element={<div className="page-message"><h1>页面不存在</h1><Link to="/runs">返回任务</Link></div>} />
          </Routes>
        </div>
      </div>
    </div>
  )
}
