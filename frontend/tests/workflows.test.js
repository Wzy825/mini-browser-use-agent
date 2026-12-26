import { validateWorkflowParameters, runWorkflow, listWorkflows, getWorkflow, getWorkflowHistory } from '../src/api/workflowRequests.js'
import http from '../src/api/http.js'
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { workflowTemplates, createMockWorkflowRun, getMockWorkflowHistory } from '../src/mocks/workflows.js'
import { getRun, deleteRun } from '../src/mocks/runs.js'

test('工作流页面布局的数据只包含当前 page-title 内置模板', () => {
  assert.equal(workflowTemplates.length, 1)
  assert.equal(workflowTemplates[0].workflowId, 'page-title')
  assert.deepEqual(workflowTemplates[0].parameters.map(p => [p.name, p.required]), [['startUrl', true], ['expectedTitle', false]])
})

test('工作流参数地址必填，预期标题可选，拒绝非 HTTP 地址', () => {
  assert.deepEqual(validateWorkflowParameters({ startUrl: ' https://example.com ', expectedTitle: ' Example ' }),
    { startUrl: 'https://example.com', expectedTitle: 'Example' })
  assert.deepEqual(validateWorkflowParameters({ startUrl: 'https://example.com', expectedTitle: '  ' }), { startUrl: 'https://example.com' })
  assert.throws(() => validateWorkflowParameters({}), /起始网页地址/)
  for (const startUrl of ['example.com', 'ftp://example.com', 'https:/example.com', 'https://exa mple.com']) {
    assert.throws(() => validateWorkflowParameters({ startUrl }), /有效/)
  }
})

test('模拟工作流每次创建新任务，同本地任务数据源共享记录，并排除删除任务', async t => {
  const original = globalThis.localStorage
  const storage = new Map()
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: {
    getItem: key => storage.get(key) ?? null,
    setItem: (key, value) => storage.set(key, String(value)),
  } })
  t.after(() => {
    if (original === undefined) delete globalThis.localStorage
    else Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: original })
  })
  const values = { startUrl: 'https://example.com', expectedTitle: 'Example Domain' }
  assert.deepEqual(getMockWorkflowHistory('page-title'), [])
  await assert.rejects(createMockWorkflowRun('unknown', values), /不存在/)
  const first = await createMockWorkflowRun('page-title', values)
  const second = await createMockWorkflowRun('page-title', values)
  assert.notEqual(first.runId, second.runId)
  const run = await getRun(first.runId)
  assert.equal(run.startUrl, values.startUrl)
  assert.equal(run.status, 'pending')
  assert.equal(getMockWorkflowHistory('page-title').length, 2)
  assert.deepEqual(getMockWorkflowHistory('unknown'), [])
  assert.deepEqual(getMockWorkflowHistory('page-title')[0].parameters, values)
  await deleteRun(first.runId)
  assert.deepEqual(getMockWorkflowHistory('page-title').map(row => row.runId), [second.runId])
})

test('工作流请求使用模板路径，参数嵌套并省略空标题', async () => {
  const original = http.defaults.adapter
  const requests = []
  http.defaults.adapter = async config => {
    requests.push([config.method, config.url, config.data && JSON.parse(config.data)])
    return { status: 200, data: {}, config }
  }
  try {
    await listWorkflows()
    await getWorkflow('page-title')
    await getWorkflowHistory('page-title')
    const startUrl = 'https://example.com'
    await runWorkflow('page-title', { startUrl, expectedTitle: ' ', goal: '忽略' })
    await runWorkflow('page-title', { startUrl, expectedTitle: ' Example Domain ' })
    assert.deepEqual(requests, [
      ['get', '/workflows', undefined],
      ['get', '/workflows/page-title', undefined],
      ['get', '/workflows/page-title/runs', undefined],
      ['post', '/workflows/page-title/runs', { parameters: { startUrl } }],
      ['post', '/workflows/page-title/runs', { parameters: { startUrl, expectedTitle: 'Example Domain' } }],
    ])
  } finally {
    http.defaults.adapter = original
  }
})
