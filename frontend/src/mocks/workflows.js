import { createRun, listRuns } from './runs.js'

// 仅以当前后端的内置模板契约作为页面预览数据，不代表已接入真实接口。
export const workflowTemplates = [{
  workflowId: 'page-title',
  name: '读取网页标题',
  parameters: [
    { name: 'startUrl', type: 'string', default: '', required: true },
    { name: 'expectedTitle', type: 'string', default: '', required: false },
  ],
}]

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

export async function createMockWorkflowRun(workflowId, values) {
  if (workflowId !== 'page-title') throw new Error('工作流不存在')
  const parameters = validateWorkflowParameters(values)
  // 使用已有的模拟任务数据源，详情、任务列表与工作流历史可查询同一个 runId。
  return createRun({
    goal: '读取指定网页的标题并报告实际标题',
    ...parameters,
  }, { workflowId, parameters })
}

export function getMockWorkflowHistory(workflowId) {
  return listRuns()
    .filter(run => run.mockSettings?.workflowId === workflowId)
    .map(run => ({
      runId: run.runId,
      status: run.status,
      createdAt: run.createdAt,
      parameters: run.mockSettings.parameters,
    }))
}
