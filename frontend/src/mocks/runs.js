import { sampleRuns } from './sampleRuns.js'

const STORAGE_KEY = 'mini-browser-use-agent:mock-runs'

//调用方式与真实请求一致，即使这里没有网络请求
export async function createRun({ goal, startUrl }, mockSettings) {
  const runs = JSON.parse(
    //首次没有存储内容时，使用空对象
    localStorage.getItem(STORAGE_KEY) ?? '{}',
  )

  const runId = `mock_${crypto.randomUUID()}`

  runs[runId] = {
    runId,
    // 本地展示元数据，不代表真实接口增加了这些响应字段。
    goal,
    startUrl,
    mockSettings,
    createdAt: new Date().toISOString(),
    status: 'pending',
    session: null,
    steps: [],
  }

  localStorage.setItem(STORAGE_KEY, JSON.stringify(runs))

  return {
    runId,
    status: 'pending',
  }
}

// 本地列表辅助函数，尚未调用后端任务列表接口。
export function listRuns() {
  try {
    const runs = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}')
    // 样例只在读取时合并，不写入用户的本地任务。
    return [...sampleRuns, ...Object.values(runs).reverse()]
  } catch {
    return [...sampleRuns]
  }
}

// 每次从浏览器存储读取，刷新页面后仍能查询同一个任务。
export async function getRun(runId) {
  const sample = sampleRuns.find(run => run.runId === runId)
  if (sample) return sample

  const runs = JSON.parse(
    localStorage.getItem(STORAGE_KEY) ?? '{}',
  )

  if (!Object.hasOwn(runs, runId)) {
    const error = new Error('任务不存在')

    // 模拟 Axios 的 HTTP 错误结构，页面可使用同样的错误处理。
    error.response = {
      status: 404,
      data: {
        error: {
          code: 'RUN_NOT_FOUND',
          message: '任务不存在',
        },
      },
    }

    throw error
  }

  return runs[runId]
}
