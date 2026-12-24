import { test } from 'node:test'
import assert from 'node:assert/strict'
import http from '../src/api/http.js'
import { listProfiles, createProfile, getProfile, renameProfile, deleteProfile } from '../src/api/profiles.js'

function mockAdapter(t, respond, status = 200) {
  const original = http.defaults.adapter
  http.defaults.adapter = async config => ({
    config, status, statusText: 'OK', headers: {},
    data: respond(config),
  })
  t.after(() => { http.defaults.adapter = original })
}

test('Profile 改名使用后端 ID、PATCH 和约定请求响应', async t => {
  const data = { profile_id: 'profile 1', name: '测试号', updated_at: '2026-12-24T08:00:00Z', renamed: true }
  mockAdapter(t, config => {
    assert.equal(config.baseURL, '/api')
    assert.equal(config.url, '/v1/profiles/profile%201')
    assert.equal(config.method, 'patch')
    assert.deepEqual(JSON.parse(config.data), { name: '测试号' })
    return data
  })
  assert.deepEqual(await renameProfile(data.profile_id, data.name), data)
})

test('Profile 删除返回软删时间与可恢复期限', async t => {
  const data = { profile_id: 'p1', deleted: true, deleted_at: '2026-12-24T08:00:00Z', restorable_until: '2026-12-31T08:00:00Z' }
  mockAdapter(t, config => {
    assert.equal(config.url, '/v1/profiles/p1')
    assert.equal(config.method, 'delete')
    return data
  })
  assert.deepEqual(await deleteProfile(data.profile_id), data)
})

test('Profile 修改只有收到匹配的成功回执才视为成功', async t => {
  mockAdapter(t, () => ({ profile_id: 'other', renamed: true, deleted: true }))
  await assert.rejects(renameProfile('p1', '测试号'), /未获确认/)
  await assert.rejects(deleteProfile('p1'), /未获确认/)
  await assert.rejects(deleteProfile(''), /缺少真实 Profile 编号/)
})

test('Profile 接口未实现或使用冲突时保留后端错误，不模拟成功', async t => {
  const error = Object.assign(new Error('NOT_IMPLEMENTED'), {
    response: { status: 501, data: { error: { code: 'NOT_IMPLEMENTED' } } },
  })
  mockAdapter(t, () => { throw error })
  await assert.rejects(renameProfile('p1', '测试号'), err => err.response.status === 501)
  error.response = { status: 409, data: { error: { code: 'profile_in_use' } } }
  await assert.rejects(deleteProfile('p1'), err => err.response.data.error.code === 'profile_in_use')
})

const serverProfile = {
  profile_id: 'prof_1', name: '测试登录态', project_id: '',
  status: 'unknown', created_at: '2026-12-24T08:00:00Z', updated_at: '2026-12-24T08:00:00Z',
}
const viewProfile = {
  id: 'prof_1', name: '测试登录态', scope: '', site: '',
  status: 'unknown', createdAt: serverProfile.created_at, updatedAt: serverProfile.updated_at, lastUsed: '',
}

test('Profile 列表转换后端字段，空列表保持为空，缺失账号不生成虚假信息', async t => {
  let response = { profiles: [serverProfile] }
  mockAdapter(t, config => {
    assert.equal(config.method, 'get')
    assert.equal(config.url, '/v1/profiles')
    return response
  })
  assert.deepEqual(await listProfiles(), [viewProfile])
  response = { profiles: [] }
  assert.deepEqual(await listProfiles(), [])
  response = {}
  await assert.rejects(listProfiles(), /响应格式不正确/)
})

test('Profile 创建只提交 name，接受 201 并映射真实编号', async t => {
  mockAdapter(t, config => {
    assert.equal(config.method, 'post')
    assert.equal(config.url, '/v1/profiles')
    assert.deepEqual(JSON.parse(config.data), { name: serverProfile.name })
    return serverProfile
  }, 201)
  assert.deepEqual(await createProfile(serverProfile.name), viewProfile)
})

test('Profile 详情匹配编号，映射多个站点和最近使用时间', async t => {
  const used = '2026-12-25T08:00:00Z'
  mockAdapter(t, config => {
    assert.equal(config.method, 'get')
    assert.equal(config.url, '/v1/profiles/prof_1')
    return { ...serverProfile, sites: ['a.test', 'b.test'], last_used_at: used }
  })
  assert.deepEqual(await getProfile('prof_1'), { ...viewProfile, site: 'a.test、b.test', lastUsed: used })
})
