//导入真实接口模块
import * as runsApi from '../api/runs'

//导入模拟接口模块
import * as runsMock from '../mocks/runs'

//读取环境变量，判断是否使用模拟数据
const useMock = import.meta.env.VITE_USE_MOCK === 'true'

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

//查询任务列表
export function listRuns() {
    return runsMock.listRuns()
}