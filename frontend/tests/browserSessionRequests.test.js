import { test } from 'node:test'
import assert from 'node:assert/strict'
import { getBrowserRequest, browserCreateBody, browserStopResult } from '../src/api/browserSessionRequests.js'

test('同地址同 Profile 重试复用幂等键，切换 Profile 或地址重新生成', () => {
  let i = 0
  const id = () => String(++i)
  const first = getBrowserRequest(null, 'https://example.test', '', id)
  assert.equal(getBrowserRequest(first, first.url, undefined, id), first)
  const withProfile = getBrowserRequest(first, first.url, 'prof_1', id)
  assert.notEqual(withProfile.requestId, first.requestId)
  assert.equal(getBrowserRequest(withProfile, first.url, 'prof_1', id), withProfile)
  assert.notEqual(getBrowserRequest(withProfile, first.url, 'prof_2', id).requestId, withProfile.requestId)
  assert.notEqual(getBrowserRequest(withProfile, 'https://other.test', 'prof_1', id).requestId, withProfile.requestId)
})

test('Profile 可选，只在选择真实 ID 后加入会话创建请求', () => {
  const request = { url: 'https://example.test', requestId: 'r1' }
  const plain = browserCreateBody(request)
  assert.deepEqual(plain, {
    client_request_id: 'r1', project_id: 'local', start_url: request.url, timeout_minutes: 10,
  })
  assert.deepEqual(browserCreateBody({ ...request, profileId: 'prof_1' }), { ...plain, profile_id: 'prof_1' })
})

test('停止必须匹配会话，区分数据保存成功、失败与缺失回执', () => {
  const result = { session_id: 's1', status: 'stopped', closed_at: '2026-12-24T08:00:00Z' }
  assert.deepEqual(browserStopResult('s1', { ...result, profile_saved: true }),
    { sessionId: 's1', profileSaved: true, closedAt: result.closed_at })
  assert.equal(browserStopResult('s1', { ...result, profile_saved: false }).profileSaved, false)
  assert.equal(browserStopResult('s1', result).profileSaved, undefined)
  assert.throws(() => browserStopResult('s2', result), /未确认/)
  assert.throws(() => browserStopResult('s1', { ...result, status: 'running' }), /未确认/)
})
