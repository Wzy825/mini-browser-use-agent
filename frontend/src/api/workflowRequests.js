import http from './http.js'

export function validateWorkflowParameters(values) {
  const startUrl = String(values.startUrl ?? '').trim()
  const expectedTitle = String(values.expectedTitle ?? '').trim()
  if (!startUrl) throw new Error('请输入起始网页地址')
  try {
    const url = new URL(startUrl)
    if (!/^https?:\/\//i.test(startUrl) || !url.hostname || /\s/.test(startUrl)) throw new Error()
  } catch {
    throw new Error('请输入有效的 http 或 https 网页地址')
  }
  return { startUrl, ...(expectedTitle ? { expectedTitle } : {}) }
}

const path = id => '/workflows/' + encodeURIComponent(id)

export const listWorkflows = () => http.get('/workflows')
export const getWorkflow = id => http.get(path(id))
export const getWorkflowHistory = id => http.get(path(id) + '/runs')

// 工作流只传模板参数，任务目标由 Go 根据模板生成。
export function runWorkflow(id, values) {
  return http.post(path(id) + '/runs', { parameters: validateWorkflowParameters(values) })
}
