import http from './http'
import { runsApi } from './runsApi'

// 用运行编号、查询类型和步号区分缓存，避免切换任务后显示上次结果。
const evaluationApi = runsApi.injectEndpoints({
  endpoints: builder => ({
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
          return { data }
        } catch (error) {
          const body = error.response?.data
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

export const { useGetRunReportQuery } = evaluationApi
