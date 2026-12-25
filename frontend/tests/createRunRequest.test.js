import { test } from 'node:test'
import assert from 'node:assert/strict'
import http from '../src/api/http.js'
import { createRun } from '../src/api/runs.js'
import { buildCreateRunRequest } from '../src/api/createRunRequest.js'
import * as mock from '../src/mocks/runs.js'

test('起始网址可选，默认不开启点击审批；不发送未支持的配置', () => {
  assert.deepEqual(buildCreateRunRequest({
    goal: ' test ', startUrl: ' ', expectedTitle: ' ',
    outputFormat: 'JSON', timeoutSeconds: 1800, saveRecording: true,
  }), { goal: 'test', confirmSensitive: false })
})

test('起始网址、真实 Profile ID、审批开关和预期标题按契约提交', async () => {
  const original = http.defaults.adapter
  try {
    http.defaults.adapter = async config => {
      assert.equal(config.method, 'post')
      assert.equal(config.url, '/runs')
      assert.deepEqual(JSON.parse(config.data), {
        goal: 'read title', startUrl: 'https://example.test/demo',
        expectedTitle: 'Example', profileId: 'real_profile_1', confirmSensitive: true,
      })
      return { status: 202, statusText: 'Accepted', data: { runId: 'run_1', status: 'pending' }, headers: {}, config }
    }
    assert.deepEqual(await createRun({
      goal: ' read title ', startUrl: ' https://example.test/demo ',
      expectedTitle: ' Example ', profileId: 'real_profile_1', confirmSensitive: true,
    }), { runId: 'run_1', status: 'pending' })
  } finally {
    http.defaults.adapter = original
  }
})

test('真实任务不填写起始网址或 Profile 时省略字段，关闭审批明确传 false', async () => {
  const original = http.defaults.adapter
  try {
    http.defaults.adapter = async config => {
      assert.deepEqual(JSON.parse(config.data), { goal: 'find info', confirmSensitive: false })
      return { status: 202, statusText: 'Accepted', data: { runId: 'run_2', status: 'pending' }, headers: {}, config }
    }
    await createRun({ goal: 'find info', startUrl: '', profileId: '', confirmSensitive: false })
  } finally {
    http.defaults.adapter = original
  }
})

test('目标不可空；非空网址仅允许完整 HTTP(S)', () => {
  assert.throws(() => buildCreateRunRequest({ goal: '  ' }), /任务目标/)
  for (const startUrl of ['ftp://example.com', 'javascript:void(0)', 'example.com', 'https://', 'https:example.com', 'https://example.com/a b']) {
    assert.throws(() => buildCreateRunRequest({ goal: 'test', startUrl }), /HTTP/)
  }
})

test('模拟模式允许缺省网址，演示配置和审批开关仍被保留', async () => {
  const originalStorage = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  const data = new Map()
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: { getItem: key => data.get(key) ?? null, setItem: (key, value) => data.set(key, value) },
  })
  try {
    const { runId } = await mock.createRun({ goal: 'test', confirmSensitive: true }, { format: 'JSON' })
    const run = await mock.getRun(runId)
    assert.equal(run.startUrl, '')
    assert.equal(run.confirmSensitive, true)
    assert.equal(run.mockSettings.format, 'JSON')
  } finally {
    if (originalStorage) Object.defineProperty(globalThis, 'localStorage', originalStorage)
    else delete globalThis.localStorage
  }
})
