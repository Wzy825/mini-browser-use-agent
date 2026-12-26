//导入真实接口模块
import * as runsApi from '../api/runs'

//导入模拟接口模块
import * as runsMock from '../mocks/runs'

//读取环境变量，判断是否使用模拟数据
const useMock = import.meta.env.VITE_USE_MOCK === 'true'

export function decideApproval(params) {
    if (useMock || /^(mock|demo)_/.test(params.runId)) {
        throw new Error('模拟任务不能提交真实审批。')
    }
    return runsApi.decideApproval(params)
}

//创建任务
export function createRun(params, mockSettings) {
    if(useMock) {
        return runsMock.createRun(params, mockSettings)
    }

    return runsApi.createRun(params)
}

//查询任务详情
export function getRun(runId) {
    if(useMock) {
        return runsMock.getRun(runId)
    }

    return runsApi.getRun(runId)
}

// 暂停和恢复与详情查询使用同一数据源，确保轮询能读到操作后的状态。
export function submitRunAction(runId, action) {
    if (useMock) {
        return runsMock.submitRunAction(runId, action)
    }

    return runsApi.submitRunAction(runId, action)
}

// 删除任务时沿用当前数据源，不混用真实和模拟任务。
export function deleteRun(runId) {
    if (useMock) {
        return runsMock.deleteRun(runId)
    }
    return runsApi.deleteRun(runId)
}

//获取任务列表，根据环境变量选择数据来源
export async function fetchRuns() {
    if (useMock) {
        const items = runsMock.listRuns()
        return {
            total: items.length,
            items,
        }
    }

    return runsApi.listRuns()
}
