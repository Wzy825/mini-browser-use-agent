import { useSearchParams } from 'react-router-dom'
import { cases } from '../mocks/cases'
import RunList from '../components/runs/RunList'
import CreateRunPanel from '../components/runs/CreateRunPanel'
import './RunsPage.css'

export default function RunsPage() {
  // 通过 URL 控制侧栏，保留首页案例入口和刷新后的预填内容。
  const [params, setParams] = useSearchParams()
  const selectedCase = cases.find(item => item.id === params.get('case'))
  const panelOpen = Boolean(selectedCase) || params.has('new')

  return (
    <main className={`tasks-page ${panelOpen ? 'tasks-page--with-panel' : ''}`}>
      <RunList onCreate={() => setParams({ new: '1' })} />
      {panelOpen && (
        <CreateRunPanel
          key={selectedCase?.id ?? 'new'}
          initialGoal={selectedCase?.goal ?? ''}
          onClose={() => setParams({}, { replace: true })}
        />
      )}
    </main>
  )
}
