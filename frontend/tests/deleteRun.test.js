import { test } from 'node:test'
import assert from 'node:assert/strict'
import http from '../src/api/http.js'
import { deleteRun } from '../src/api/runs.js'
import * as mock from '../src/mocks/runs.js'

test('真实删除请求使用 DELETE 和编码的任务 ID，接受 204 空响应', async () => {
  const originalAdapter = http.defaults.adapter
  try {
    http.defaults.adapter = async config => {
      assert.equal(config.method, 'delete')
      assert.equal(config.url, '/runs/test%2F123')
      assert.equal(config.data, undefined)
      return { status: 204, statusText: 'No Content', data: '', headers: {}, config }
    }
    assert.equal(await deleteRun('test/123'), undefined)
  } finally {
    http.defaults.adapter = originalAdapter
  }
})

test('删除失败不会被 HTTP 封装吞掉', async () => {
  const originalAdapter = http.defaults.adapter
  try {
    const error = new Error('internal server error')
    error.response = { status: 500 }
    http.defaults.adapter = async () => { throw error }
    await assert.rejects(deleteRun('test123'), err => err.response.status === 500)
  } finally {
    http.defaults.adapter = originalAdapter
  }
})

test('Mock 删除新建和预置任务，持久化删除且详情返回 404', async () => {
  const originalStorage = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  const data = new Map()
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: key => data.get(key) ?? null,
      setItem: (key, value) => data.set(key, value),
    },
  })
  try {
    const { runId } = await mock.createRun({ goal: 'test only', startUrl: 'https://example.com' })
    const sample = mock.listRuns().find(run => run.status === 'running')
    assert.ok(mock.listRuns().some(run => run.runId === runId))
    for (const id of [sample.runId, runId]) {
      await mock.deleteRun(id)
      assert.ok(!mock.listRuns().some(run => run.runId === id))
      await assert.rejects(mock.getRun(id), err => err.response.status === 404)
      await assert.rejects(mock.deleteRun(id), err => err.response.status === 404)
      await assert.rejects(mock.submitRunAction(id, 'pause'), err => err.response.status === 404)
    }
  } finally {
    if (originalStorage) Object.defineProperty(globalThis, 'localStorage', originalStorage)
    else delete globalThis.localStorage
  }
})
