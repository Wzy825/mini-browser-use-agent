import { runsApi } from './runsApi'
import { listWorkflows, getWorkflow, getWorkflowHistory, runWorkflow } from './workflowRequests.js'
import { workflowTemplates, createMockWorkflowRun, getMockWorkflowHistory } from '../mocks/workflows.js'

const useMock = import.meta.env.VITE_USE_MOCK === 'true'

function query(real, mock) {
  return async arg => {
    try {
      const data = useMock ? await mock(arg) : (await real(arg)).data
      return { data }
    } catch (error) {
      return { error: { message: error.response?.data?.error || error.message } }
    }
  }
}

const workflows = runsApi.enhanceEndpoints({ addTagTypes: ['WorkflowHistory'] }).injectEndpoints({
  endpoints: builder => ({
    listWorkflows: builder.query({
      queryFn: query(listWorkflows, () => ({ items: workflowTemplates })),
    }),
    getWorkflow: builder.query({
      queryFn: query(getWorkflow, id => workflowTemplates.find(item => item.workflowId === id)),
    }),
    workflowHistory: builder.query({
      queryFn: query(getWorkflowHistory, id => ({ items: getMockWorkflowHistory(id) })),
      providesTags: (_, __, id) => [{ type: 'WorkflowHistory', id }],
    }),
    runWorkflow: builder.mutation({
      queryFn: query(
        ({ id, values }) => runWorkflow(id, values),
        ({ id, values }) => createMockWorkflowRun(id, values),
      ),
      invalidatesTags: (result, error, { id }) =>
        result?.runId ? ['RunList', { type: 'WorkflowHistory', id }] : [],
    }),
  }),
})

export const {
  useListWorkflowsQuery, useGetWorkflowQuery, useWorkflowHistoryQuery, useRunWorkflowMutation,
} = workflows
