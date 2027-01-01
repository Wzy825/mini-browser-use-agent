import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Plus, RefreshCw, ChevronLeft, ChevronRight, Trash2 } from 'lucide-react'
import { Modal, message } from 'antd'
import { runsApi, useGetRunsQuery, useDeleteRunMutation } from '../../api/runsApi'
import { POLLING_STATUSES, RUN_STATUS_LABELS } from '../../constants/runStatus'
import RunStatusBadge from '../RunStatusBadge'
import './RunList.css'

export default function RunList({ onCreate }) {
  const [filter, setFilter] = useState('all')
  const [requestedPage, setCurrentPage] = useState(1)
  const [deleteTarget, setDeleteTarget] = useState(null)
  const [deleteError, setDeleteError] = useState('')
  const [deleteRun, { isLoading: isDeleting }] = useDeleteRunMutation()
  const [notice, noticeHolder] = message.useMessage()
  const pageSize = 10
  // 从完整列表判断是否刷新，切换筛选或页码不会漏掉进行中的任务。
  const { shouldPoll } = runsApi.endpoints.getRuns.useQueryState(undefined, {
    selectFromResult: ({ data }) => ({
      shouldPoll: data?.items?.some(run => POLLING_STATUSES.includes(run.status)),
    }),
  })
  // 获取任务列表，由 RTK Query 管理请求状态和缓存
  const {
    data,
    isLoading,
    isFetching,
    error: listError,
    refetch
  } = useGetRunsQuery(undefined, {
    pollingInterval: shouldPoll ? 5000 : 0,
    skipPollingIfUnfocused: true,
    refetchOnFocus: true,
    refetchOnMountOrArgChange: true,
  })
  // 数据还没有返回时，使用空数组
  const runs = data?.items ?? []
  const visibleRuns = runs.filter(run => filter === 'all' || run.status === filter)

  const totalPages = Math.ceil(visibleRuns.length / pageSize)
  // 轮询后筛选结果变少时，回到最后一个有效页。
  const currentPage = Math.min(requestedPage, Math.max(1, totalPages))
  const pageNumbers = Array.from(
    {length: totalPages},
    (_, index) => index + 1
  )

  const startIndex = (currentPage - 1) * pageSize
  const paginatedRuns = visibleRuns.slice(
    startIndex,
    startIndex + pageSize
  )

  async function handleDelete() {
    if (!deleteTarget || isDeleting) return
    setDeleteError('')
    try {
      await deleteRun(deleteTarget.runId).unwrap()
      setDeleteTarget(null)
      notice.success('任务已删除')
    } catch (error) {
      if (error.status === 404) {
        setDeleteTarget(null)
        notice.warning('任务不存在，请确认列表中的最新状态')
      } else {
        setDeleteError(error.message || '删除失败，请稍后重试')
      }
    }
  }

  return (
    <section className="task-list-section" aria-labelledby="tasks-heading">
      {noticeHolder}
      <Modal
        title="删除任务"
        open={Boolean(deleteTarget)}
        okText="删除"
        cancelText="取消"
        okButtonProps={{ danger: true }}
        cancelButtonProps={{ disabled: isDeleting }}
        confirmLoading={isDeleting}
        closable={!isDeleting}
        maskClosable={false}
        keyboard={!isDeleting}
        onOk={handleDelete}
        onCancel={() => {
          if (!isDeleting) setDeleteTarget(null)
        }}
      >
        <p>确定删除「{deleteTarget?.title || deleteTarget?.goal || deleteTarget?.runId}」？删除后将无法查看该任务记录。</p>
        {deleteTarget && POLLING_STATUSES.includes((runs.find(run => run.runId === deleteTarget.runId) ?? deleteTarget).status) && (
          <p>任务尚未结束，删除将同时请求取消执行。</p>
        )}
        {deleteError && <p className="task-delete-error" role="alert">{deleteError}</p>}
      </Modal>
      <div className="page-heading">
        <h1 id="tasks-heading">任务</h1>
        <div className="heading-actions">
          <button
            className="secondary-button"
            aria-label="刷新任务列表"
            onClick={() => refetch()}
            disabled={isFetching}
          >
            <RefreshCw size={18} strokeWidth={1.8} aria-hidden="true" />
          </button>
          <button className="primary-button" onClick={onCreate}>
            <Plus size={18} strokeWidth={1.8} aria-hidden="true" />
            新建任务
          </button>
        </div>
      </div>
      <div className="task-filters" aria-label="按任务状态筛选">
        {[
          ['all', '全部'],
          ...Object.entries(RUN_STATUS_LABELS),
        ].map(([value, label]) => (
          <button
            key={value}
            className={filter === value ? 'filter-active' : ''}
            aria-pressed={filter === value}
            onClick={() => {
              setFilter(value)
              setCurrentPage(1)
            }}
          >
            {/* 除了全部，其他状态都显示圆点 */}
            {value !== 'all' && (
              <span className={`status-dot status-dot--${value}`} />
            )}
            {label}
            <span>
              {value === 'all'
                ? runs.length
                : runs.filter(run => run.status === value).length}
            </span>
          </button>
        ))}
      </div>
      <div className="task-table-scroll">
        <table className="task-table">
          <thead>
            <tr>
              <th>任务名称</th>
              <th>状态</th>
              <th>工作流</th>
              <th>发起人</th>
              <th>运行时长</th>
              <th>结果</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {paginatedRuns.map(run => (
              <tr key={run.runId}>
                <td>
                  <strong title={run.title || run.goal || '浏览器任务'}>{run.title || run.goal || '浏览器任务'}</strong>
                  <small title={run.title ? run.goal : run.startUrl || run.runId}>{run.title ? run.goal : run.startUrl || run.runId}</small>
                </td>
                <td>
                  <RunStatusBadge status={run.status} />
                </td>
                {/* 列表接口尚未约定这三个展示字段，缺失时显示占位符 */}
                <td>{run.workflowName || '—'}</td>
                <td>{run.creatorName ? `${run.creatorName}（示例）` : '—'}</td>
                <td>{run.durationText || '—'}</td>
                <td className="muted">{{ succeeded: '成功', failed: '执行异常', canceled: '已停止' }[run.status] || '—'}</td>
                <td>
                  <div className="task-row-actions">
                    <Link className="table-link" to={`/runs/${encodeURIComponent(run.runId)}`}>查看</Link>
                    <button
                      type="button"
                      title="删除任务"
                      aria-label={`删除任务 ${run.title || run.goal || run.runId}`}
                      disabled={isDeleting}
                      onClick={() => {
                        setDeleteError('')
                        setDeleteTarget(run)
                      }}
                    >
                      <Trash2 size={16} aria-hidden="true" />
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {/* 首次加载任务列表 */}
        {isLoading && (
          <div className="task-empty">
            <h2>正在加载任务...</h2>
          </div>
        )}

        {/* 请求失败 */}
        {listError && (
          <div className="task-empty" role="alert">
            <h2>任务列表加载失败</h2>
            <p>{listError.message}</p>
          </div>
        )}

        {/* 请求成功，但没有符合条件的任务 */}
        {!isLoading && !listError && visibleRuns.length === 0 && (
          <div className="task-empty">
            <h2>暂无{filter === 'all' ? '' : '此状态的'}任务</h2>
          </div>
        )}
      </div>

      {/*底部总结栏以及页码 */}
      <footer className='task-list-footer'>
        <span>共{visibleRuns.length}条记录</span>

        <div className="pagination">
            <button
              type="button"
              aria-label="上一项"
              disabled = {currentPage === 1}
              onClick={() => setCurrentPage(currentPage - 1)}
            >
                <ChevronLeft size={16}/>
            </button>

            {/*动态生成页码按钮 */}
            {pageNumbers.map(page => (
              <button
                key={page}
                type="button"
                className={currentPage === page ? 'page-active' : ''}
                onClick={()=> setCurrentPage(page)}
              >
                {page}
              </button>
            ))}
            <button
              type="button"
              aria-label="下一项"
              disabled = {currentPage >= totalPages}
              onClick={() => setCurrentPage(currentPage + 1)}
            >
              <ChevronRight size={16}/>
            </button>

            <span className="page-size">{pageSize} 条/页</span>
        </div>
      </footer>
    </section>
  )
}
