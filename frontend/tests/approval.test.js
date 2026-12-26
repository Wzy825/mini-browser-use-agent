import { test } from 'node:test'
import assert from 'node:assert/strict'
import http from '../src/api/http.js'
import { decideApproval } from '../src/api/runs.js'

test('审批绑定任务和审批编号，仅驳回时附上非空原因', async t => {
  const original = http.defaults.adapter
  t.after(() => { http.defaults.adapter = original })
  const ids = { runId: 'run/1', approvalId: 'approval/2' }
  for (const decision of ['approve', 'reject']) {
    http.defaults.adapter = async config => {
      assert.equal(config.method, 'post')
      assert.equal(config.url, '/runs/run%2F1/approvals/approval%2F2')
      assert.deepEqual(JSON.parse(config.data), decision === 'approve'
        ? { decision } : { decision, reason: '换个操作' })
      return { status: 202, data: { runId: ids.runId, action: decision,
        requestId: 'msg1', accepted: true, status: 'accepted' } }
    }
    await decideApproval({ ...ids, decision, reason: ' 换个操作 ' })
  }
  http.defaults.adapter = async () => ({ status: 202, data: { accepted: true } })
  await assert.rejects(decideApproval({ ...ids, decision: 'approve' }), /回执异常/)
  http.defaults.adapter = async () => { throw Object.assign(new Error(), { response: { status: 409 } }) }
  await assert.rejects(decideApproval({ ...ids, decision: 'reject' }), e => e.response.status === 409)
})
