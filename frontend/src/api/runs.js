import http from './http.js'
import { buildCreateRunRequest } from './createRunRequest.js'

//创建、详情、任务操作

//创建任务，返回 {runId, status}
export async function createRun(params) {
    const response = await http.post('/runs', buildCreateRunRequest(params))
    return response.data
}

//查询任务详情
export async function getRun(runId) {
    const response = await http.get(
        //把ID编码为安全的URL路径片段
        `/runs/${encodeURIComponent(runId)}`,
    )

    return response.data
}
// 删除任务，后端成功返回 204，无响应体。
export async function deleteRun(runId) {
    await http.delete(`/runs/${encodeURIComponent(runId)}`)
}

//获取全部任务列表
export async function listRuns() {
    const response = await http.get('/runs')
    return response.data
}

//提交任务操作，返回 {runId, action, accepted}
export async function submitRunAction(runId, action) {
    const response = await http.post(
        `/runs/${encodeURIComponent(runId)}/actions`,
        {action},
    )

    return response.data
}
export async function decideApproval({ runId, approvalId, decision, reason }) {
    const body = { decision }
    if (decision === 'reject' && reason?.trim()) body.reason = reason.trim()
    const { data, status } = await http.post(
        `/runs/${encodeURIComponent(runId)}/approvals/${encodeURIComponent(approvalId)}`,
        body,
    )
    if (status !== 202 || data?.accepted !== true || data.status !== 'accepted' ||
        data.runId !== runId || data.action !== decision || !data.requestId) {
        throw new Error('审批回执异常，请核对最新任务状态。')
    }
    return data
}
