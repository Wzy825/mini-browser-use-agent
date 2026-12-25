import { test } from 'node:test'
import assert from 'node:assert/strict'
import { allowsRunAction, isActionConfirmed, isTakeoverConfirmed, isTerminalRun, waitForRunControl } from '../src/constants/runControl.js'
import { takeControl } from '../src/api/controlChannel.js'
import { submitRunAction, getRun, listRuns } from '../src/mocks/runs.js'

const run = (status, waitReason = null, extra = {}) => ({
  runId: 'r1', status, waitReason, pendingAction: null, session: { sessionId: 's1', status: 'ready' },
  controlOwner: 'none', canControl: false, ...extra,
})

test('普通暂停、人工协助、审批等待和终态允许的操作与后端一致', () => {
  assert.equal(allowsRunAction(run('running'), 'pause'), true)
  assert.equal(allowsRunAction(run('paused'), 'resume'), true)
  assert.equal(allowsRunAction(run('paused', 'takeover'), 'resume'), false)
  assert.equal(allowsRunAction(run('paused', 'takeover'), 'release'), true)
  assert.equal(allowsRunAction(run('blocked', 'human'), 'takeover'), true)
  assert.equal(allowsRunAction(run('blocked', 'approval'), 'takeover'), false)
  assert.equal(allowsRunAction(run('blocked'), 'takeover'), false)
  assert.equal(isTerminalRun(run('blocked')), true)
  assert.equal(isTerminalRun(run('blocked', 'human')), false)
  assert.equal(isTerminalRun(run('blocked', 'approval')), false)
  assert.equal(allowsRunAction(run('pending'), 'stop'), true)
  assert.equal(allowsRunAction(run('blocked', 'approval'), 'stop'), true)
  assert.equal(allowsRunAction(run('blocked'), 'stop'), false)
  assert.equal(allowsRunAction(run('canceled'), 'stop'), false)
  assert.equal(allowsRunAction(run('running', null, { pendingAction: 'takeover' }), 'stop'), false)
  assert.equal(isActionConfirmed(run('running', null, { pendingAction: 'resume' }), 'resume'), false)
})

test('普通暂停时等待真正确认接管，202 或未清除的 pendingAction 都不能提前申请 WS', async () => {
  const steps = [
    run('paused'),
    run('paused', 'takeover', { controlOwner: 'human', canControl: true, pendingAction: 'takeover' }),
    run('paused', 'takeover', { controlOwner: 'human', canControl: false }),
    run('paused', 'takeover', { controlOwner: 'human', canControl: true }),
  ]
  const events = []
  await takeControl({
    pause: async () => events.push('HTTP 202'),
    confirmPaused: () => waitForRunControl({
      read: async () => {
        events.push('detail')
        return steps.shift()
      },
      runId: 'r1', requestId: 'req1', accepts: next => isTakeoverConfirmed(next, 's1'),
      check() {}, timeoutMessage: 'timeout', sleep: async () => {},
    }),
    channel: { held: true, takeover: async () => events.push('WS takeover') },
    userId: 'u1', check() {},
  })
  assert.deepEqual(events, ['HTTP 202', 'detail', 'detail', 'detail', 'detail', 'WS takeover'])
  assert.equal(isTakeoverConfirmed(run('paused', 'takeover', { controlOwner: 'human', canControl: true }), 's2'), false)
  assert.equal(isTakeoverConfirmed(run('blocked', 'human'), 's1'), false)
})

test('只处理当前 requestId 的控制错误，确认失败或终态不继续申请租约', async () => {
  let sequence = [
    run('paused', null, { controlError: { requestId: 'old', reason: 'old error' } }),
    run('paused', null, { controlError: { requestId: 'req1', reason: 'worker rejected' } }),
  ]
  let reads = 0
  await assert.rejects(waitForRunControl({
    read: async () => { reads++; return sequence.shift() },
    runId: 'r1', requestId: 'req1', accepts: value => isTakeoverConfirmed(value, 's1'),
    check() {}, timeoutMessage: 'timeout', sleep: async () => {},
  }), /worker rejected/)
  assert.equal(reads, 2)
  await assert.rejects(waitForRunControl({
    read: async () => run('failed'), runId: 'r1', requestId: 'req1',
    accepts: () => false, check() {}, timeoutMessage: 'timeout', sleep: async () => {},
  }), /任务已结束/)
  await assert.rejects(waitForRunControl({
    read: async () => run('paused'), runId: 'r1', requestId: 'req1',
    accepts: () => false, check() {}, timeoutMessage: 'timeout', attempts: 2, sleep: async () => {},
  }), /timeout/)
})

test('停止受理后不是立即成为 canceled；mock stop 保留任务历史', async () => {
  assert.equal(isActionConfirmed(run('running', null, { pendingAction: 'stop' }), 'stop'), false)
  assert.equal(isActionConfirmed(run('canceled'), 'stop'), true)
  const values = new Map()
  const before = globalThis.localStorage
  globalThis.localStorage = {
    getItem: key => values.get(key) ?? null,
    setItem: (key, value) => values.set(key, value),
  }
  try {
    const old = await getRun('demo_price')
    const reply = await submitRunAction('demo_price', 'stop')
    assert.equal(reply.accepted, true)
    assert.equal(reply.action, 'stop')
    assert.ok(reply.requestId)
    const stopped = await getRun('demo_price')
    assert.equal(stopped.status, 'canceled')
    assert.deepEqual(stopped.steps, old.steps)
    assert.equal(stopped.goal, old.goal)
    assert.equal(listRuns().some(item => item.runId === stopped.runId), true)
    await assert.rejects(submitRunAction('demo_price', 'resume'), /不允许/)
  } finally {
    if (before === undefined) delete globalThis.localStorage
    else globalThis.localStorage = before
  }
})
