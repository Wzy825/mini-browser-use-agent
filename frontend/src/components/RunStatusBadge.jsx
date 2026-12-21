import { RUN_STATUS_LABELS } from '../constants/runStatus'

export default function RunStatusBadge({ status }) {
  // 后端增加新状态时，保留原始状态值，方便联调。
  return (
    <span className={`status-badge status-badge--${status}`}>
      {RUN_STATUS_LABELS[status] ?? status}
    </span>
  )
}
