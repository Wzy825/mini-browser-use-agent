import { sampleRuns } from './sampleRuns.js'
import { allowsRunAction } from '../constants/runControl.js'

const STORAGE_KEY = 'mini-browser-use-agent:mock-runs'

// 首次使用时还没有本地任务，返回空对象。
function readRuns() {
  return JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}')
}

// localStorage 只保存字符串，写入前将任务对象转为 JSON。
function saveRuns(runs) {
  localStorage.setItem(STORAGE_KEY, JSON.stringify(runs))
}

//调用方式与真实请求一致，即使这里没有网络请求
export async function createRun({ goal, startUrl = '', expectedTitle, confirmSensitive = false }, mockSettings) {
  const runs = readRuns()

  const runId = `mock_${crypto.randomUUID()}`

  runs[runId] = {
    runId,
    // 本地展示元数据，不代表真实接口增加了这些响应字段。
    goal,
    startUrl,
    expectedTitle,
    confirmSensitive,
    mockSettings,
    createdAt: new Date().toISOString(),
    status: 'pending',
    session: null,
    steps: [],
  }

  saveRuns(runs)

  return {
    runId,
    status: 'pending',
  }
}

// 本地列表辅助函数，尚未调用后端任务列表接口。
export function listRuns() {
  try {
    const runs = readRuns()
    // 本地修改过的样例仍显示在原来的位置。
    // null 表示已经删除的预置样例，避免刷新后重新出现。
    const samples = sampleRuns
      .map(run => Object.hasOwn(runs, run.runId) ? runs[run.runId] : run)
      .filter(Boolean)

    // 排除已经展示过的样例，避免同一任务出现两次。
    const sampleIds = new Set(sampleRuns.map(run => run.runId))
    const createdRuns = Object.values(runs).filter(run => run && !sampleIds.has(run.runId))

    return [...samples, ...createdRuns.reverse()]
  } catch {
    return [...sampleRuns]
  }
}

// 每次从浏览器存储读取，刷新页面后仍能查询同一个任务。
export async function getRun(runId) {
  const runs = readRuns()

  // 先读取本地修改，未修改过的样例才使用初始状态。
  if (Object.hasOwn(runs, runId)) {
    if (runs[runId]) return runs[runId]
  } else {
    const sample = sampleRuns.find(run => run.runId === runId)
    if (sample) return sample
  }

  // 模拟 Axios 的 HTTP 错误结构，页面可使用同样的错误处理。
  const error = new Error('任务不存在')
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

// 模拟删除：真实任务和演示任务均从当前 mock 列表移除。
export async function deleteRun(runId) {
  await getRun(runId)
  const runs = readRuns()
  if (sampleRuns.some(run => run.runId === runId)) {
    runs[runId] = null
  } else {
    delete runs[runId]
  }
  saveRuns(runs)
}

// 模拟任务控制；保持历史步骤，仅更新任务状态。真实人工接管仍须经独立租约。
export async function submitRunAction(runId, action) {
  const run = await getRun(runId)
  if (!['pause', 'resume', 'stop'].includes(action) || !allowsRunAction(run, action)) {
    const error = new Error('当前任务状态不允许此操作')
    error.response = {
      status: 409,
      data: {
        error: { code: 'INVALID_RUN_STATE', message: error.message },
      },
    }
    throw error
  }
  const status = { pause: 'paused', resume: 'running', stop: 'canceled' }[action]
  const runs = readRuns()
  runs[runId] = { ...run, status, waitReason: null, pendingAction: null,
    controlOwner: status === 'running' ? 'agent' : 'none', canControl: false }
  saveRuns(runs)

  return { runId, action, requestId: crypto.randomUUID(), accepted: true, status: 'accepted' }
}
