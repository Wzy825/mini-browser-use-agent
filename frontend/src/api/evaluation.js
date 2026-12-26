import http from './http'
import { runsApi } from './runsApi'

function validHistoryItem(item) {
  return typeof item?.run_id === 'string' && item.run_id.length > 0 &&
    typeof item.status === 'string' && (item.passed === null || typeof item.passed === 'boolean') &&
    (item.created_at === undefined || Number.isFinite(Date.parse(item.created_at))) &&
    (item.duration_ms === null || Number.isFinite(item.duration_ms))
}

// 用运行编号、查询类型和步号区分缓存，避免切换任务后显示上次结果。
const evaluationApi = runsApi.injectEndpoints({
  endpoints: builder => ({
    getEvaluationOverview: builder.query({
      providesTags: ['RunList'],
      async queryFn(_, { signal }) {
        try {
          const { data } = await http.get('/evaluations', { signal })
          if (!Array.isArray(data?.items) || !data.categories || !data.items.every(validHistoryItem) ||
            !['finished', 'succeeded', 'evaluated', 'passed', 'timed'].every(key => Number.isInteger(data[key])) ||
            (data.timed === 0 ? data.average_ms !== null : !Number.isFinite(data.average_ms))) {
            return { error: { message: '测评概览数据不完整' } }
          }
          return { data }
        } catch (error) {
          return { error: { message: error.response?.data?.message || error.message } }
        }
      },
    }),
    getRunReport: builder.query({
      async queryFn({ runId, section, step }, { signal }) {
        try {
          const { data } = await http.get(
            `/runs/${encodeURIComponent(runId)}/${section}`,
            { signal, params: section === 'replay' ? { step_no: step } : undefined },
          )
          if (data?.run_id !== runId || (section === 'replay' && data.step_no !== step)) {
            return { error: { message: '返回的记录与所选任务或步骤不匹配' } }
          }
          if ((section === 'evaluation' && typeof data.passed !== 'boolean') ||
            (section === 'timeline' && !Array.isArray(data.steps))) {
            return { error: { message: '测评记录不完整' } }
          }
          return { data }
        } catch (error) {
          const body = error.response?.data
          // 未评测的任务仍可检查执行错误，保留 409 的原因和运行编号校验。
          if (section === 'evaluation' && error.response?.status === 409 &&
            body?.code === 'EVALUATION_UNAVAILABLE' && body.run_id === runId) {
            return { data: {
              run_id: runId, status: body.status, wait_reason: body.wait_reason, passed: null, unavailable: body.message,
              reason: body.failure?.reason, failed_step: body.failure?.failed_step, evidence: body.failure?.evidence,
            } }
          }
          return { error: {
            status: error.response?.status,
            code: body?.code ?? body?.error?.code,
            message: body?.message || body?.error?.message || error.message,
          } }
        }
      },
    }),
  }),
})

export const { useGetRunReportQuery, useGetEvaluationOverviewQuery } = evaluationApi
