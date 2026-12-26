import http from './http'
import { runsApi } from './runsApi'
import { browserCreateBody, browserStopResult } from './browserSessionRequests'

// Axios 已设置 /api 前缀。浏览器模块保留完整的 /api/v1/sessions 路径。
const path = '/v1/sessions'
const sessionPath = id => path + '/' + encodeURIComponent(id)

function failure(error) {
  const body = error.response?.data
  return {
    status: error.response?.status,
    code: body?.error?.code ?? body?.code,
    message: body?.error?.message || body?.message || error.message || '会话请求失败',
  }
}

// 复用现有 RTK Query 缓存和中间件，无需再注册一套 Store。
const sessions = runsApi.injectEndpoints({
  endpoints: builder => ({
    createBrowser: builder.mutation({
      async queryFn(request) {
        try {
          const { data } = await http.post(path, browserCreateBody(request), { timeout: 45000 })
          if (!data?.session_id) throw new Error('创建响应缺少会话编号')
          return { data: data.session_id }
        } catch (error) {
          return { error: failure(error) }
        }
      },
    }),

    // 后端只支持单条查询。单个会话失效时，其余会话仍能正常显示。
    getBrowsers: builder.query({
      async queryFn(ids, { signal }) {
        const results = await Promise.all(ids.map(async sessionId => {
          try {
            const { data } = await http.get(sessionPath(sessionId), { signal })
            if (data?.session_id !== sessionId) throw new Error('会话编号不匹配')
            return {
              sessionId,
              status: data.status,
              previewUrl: data.preview_url,
              currentUrl: data.page?.url,
              readyAt: data.ready_at,
              reason: data.status_reason?.message,
            }
          } catch (error) {
            const { message } = failure(error)
            const body = error.response?.data
            const expired = (body?.error?.code ?? body?.code) === 'session_not_found'
            return { sessionId, status: expired ? 'expired' : 'unavailable', reason: message }
          }
        }))
        return { data: results }
      },
    }),

    stopBrowser: builder.mutation({
      async queryFn(id) {
        try {
          const { data } = await http.patch(sessionPath(id), { action: 'stop' }, { timeout: 45000 })
          return { data: browserStopResult(id, data) }
        } catch (error) {
          if (['ECONNABORTED', 'ETIMEDOUT'].includes(error.code)) {
            return { error: { message: '停止请求超时，未收到保存回执。请刷新会话并检查 Profile 数据。' } }
          }
          return { error: failure(error) }
        }
      },
    }),
  }),
})

export const { useCreateBrowserMutation, useGetBrowsersQuery, useStopBrowserMutation } = sessions
