import { RUN_STATUS_LABELS } from '../constants/runStatus'

export default function RunStatusBadge({ status, waitReason }) {
  // 后端增加新状态时，保留原始状态值，方便联调。
  return (
    <span className={`status-badge status-badge--${status}`}>
      {status === 'blocked' && waitReason === 'human' ? '等待人工协助' :
        status === 'blocked' && waitReason === 'approval' ? '等待审批' :
        status === 'paused' && waitReason === 'takeover' ? '接管暂停' :
        RUN_STATUS_LABELS[status] ?? status}
    </span>
  )
}
