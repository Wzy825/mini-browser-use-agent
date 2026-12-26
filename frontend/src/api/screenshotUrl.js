// 只允许当前任务的站内截图，兼容按步号和按文件访问。
export function screenshotUrl(runId, step, ref, sessionId) {
  if (!Number.isInteger(step) || step < 1 || typeof ref !== 'string') return null
  const root = '/api/runs/' + encodeURIComponent(runId) + '/artifacts/'
  if (ref === root + 'screenshots/' + step) return ref
  if (!ref.startsWith(root + 'files/')) return null
  const [sid, file, ...extra] = ref.slice((root + 'files/').length).split('/')
  if (extra.length || !/^[\w-]+$/.test(sid) || (sessionId && sid !== sessionId)) return null
  return /^[\w.-]+\.(jpg|jpeg|png|webp)$/i.test(file || '') ? ref : null
}
