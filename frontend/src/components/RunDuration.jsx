import { useEffect, useState } from 'react'
import { useGetEvaluationOverviewQuery } from '../api/evaluation'

function formatDuration(ms) {
  if (!Number.isFinite(ms) || ms < 0) return '—'
  const seconds = Math.floor(ms / 1000)
  return [Math.floor(seconds / 60), seconds % 60].map(n => String(n).padStart(2, '0')).join(':')
}

export default function RunDuration({ runId, createdAt, terminal, mock }) {
  // 仅终态查询测评耗时，不在任务轮询时重复请求概览。
  const { data } = useGetEvaluationOverviewQuery(undefined, {
    skip: mock || !terminal,
    refetchOnMountOrArgChange: true,
  })
  const start = Date.parse(createdAt)
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    if (terminal || !Number.isFinite(start)) return
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [terminal, start])

  const duration = terminal
    ? data?.items.find(item => item.run_id === runId)?.duration_ms
    : now - start
  return <span className="run-duration">{terminal ? '执行耗时' : '创建至今'} {formatDuration(duration)}</span>
}
