import { createApi, fakeBaseQuery } from '@reduxjs/toolkit/query/react'
import { createRun, getRun, submitRunAction, fetchRuns, deleteRun, decideApproval } from '../services/runs'

// 兼容后端返回的错误字符串和 Mock 返回的错误对象。
function requestError(error) {
    const detail = error.response?.data?.error
    return {
        status: error.response?.status ?? 'FETCH_ERROR',
        code: typeof detail === 'object' ? detail?.code : undefined,
        message: (typeof detail === 'string' ? detail : detail?.message) || error.message
    }
}

export const runsApi = createApi({
    reducerPath: 'runsApi',
    tagTypes:['RunList', 'Run'],

    // 继续使用已有的 Axios 和 services
    baseQuery: fakeBaseQuery(),

    // 定义具体接口
    endpoints: (builder) => ({

        // 提交已实现的配置；演示字段只交给 Mock 保存。
        createRun: builder.mutation({
            async queryFn({ goal, startUrl, expectedTitle, profileId, confirmSensitive, mockSettings }) {
                try {
                    const data = await createRun({ goal, startUrl, expectedTitle, profileId, confirmSensitive }, mockSettings)
                    if (!data?.runId) {
                        return { error: { status: 'INVALID_RESPONSE', message: '创建响应缺少任务编号' } }
                    }
                    return { data }
                } catch (error) {
                    return { error: requestError(error) }
                }
            },

            // 创建成功后，让任务列表缓存失效
            invalidatesTags: (result, error) =>
                error ? [] : ['RunList'],
        }),

        // 操作受理后仍以详情接口返回的任务状态为准。
        submitRunAction: builder.mutation({
            async queryFn({ runId, action }) {
                try {
                    const data = await submitRunAction(runId, action)
                    if (data?.accepted !== true || data?.status !== 'accepted' || data.runId !== runId ||
                        data.action !== action || typeof data.requestId !== 'string' || !data.requestId) {
                        return { error: { status: 'NOT_ACCEPTED', message: '任务操作未获确认，请查看最新状态。' } }
                    }
                    return { data }
                } catch (error) {
                    return { error: requestError(error) }
                }
            }
        }),

        decideApproval: builder.mutation({
            async queryFn(params) {
                try {
                    return { data: await decideApproval(params) }
                } catch (error) {
                    return { error: requestError(error) }
                }
            },
            // 冲突或响应丢失时也要重新查询，避免继续用旧审批单。
            invalidatesTags: (_, __, { runId }) => [{ type: 'Run', id: runId }, 'RunList'],
        }),

        // 删除成功时响应为空，使用 null 表示 mutation 正常完成。
        deleteRun: builder.mutation({
            async queryFn(runId) {
                try {
                    await deleteRun(runId)
                    return { data: null }
                } catch (error) {
                    return { error: requestError(error) }
                }
            },
            async onQueryStarted(runId, { dispatch, queryFulfilled }) {
                try {
                    await queryFulfilled
                    // 确认删除成功后立即移除缓存里的记录，不必等下一次轮询。
                    dispatch(runsApi.util.updateQueryData('getRuns', undefined, draft => {
                        const index = draft.items.findIndex(run => run.runId === runId)
                        if (index !== -1) {
                            draft.items.splice(index, 1)
                            draft.total = draft.items.length
                        }
                    }))
                } catch {
                    // 删除失败保留原列表，错误交由页面处理。
                }
            },
            invalidatesTags: (result, error, runId) =>
                error && error.status !== 404 ? [] : ['RunList', { type: 'Run', id: runId }],
        }),

        // 查询任务详情
        getRun: builder.query({

            // 接收任务编号
            async queryFn(runId) {
                try {
                    // 调用之前封装好的查询函数
                    const data = await getRun(runId)

                    // 将查询结果交给 RTK Query 管理
                    return { data }
                } catch (error) {
                    return { error: requestError(error) }
                }
            },
            providesTags: (result, error, runId) => [{ type: 'Run', id: runId }],
        }),

        // 查询全部任务
        getRuns: builder.query({
            async queryFn() {
                try {
                    const data = await fetchRuns()
                    return { data }
                } catch (error) {
                    return { error: requestError(error) }
                }
            },
            providesTags: ['RunList'],
        }),
    }),
})

// 导出自动生成的 Hook
export const {
    useGetRunQuery,
    useGetRunsQuery,
    useCreateRunMutation,
    useSubmitRunActionMutation,
    useDecideApprovalMutation,
    useDeleteRunMutation
} = runsApi
