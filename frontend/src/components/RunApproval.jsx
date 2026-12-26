import { useState } from 'react'
import { Button, Input, Space } from 'antd'
import { useDecideApprovalMutation } from '../api/runsApi'

export default function RunApproval({ run, disabled }) {
  const [reason, setReason] = useState('')
  const [submit, { data, error, isLoading }] = useDecideApprovalMutation()
  const approval = run.approval
  const pending = approval?.approvalId && approval.status === 'pending'
  const locked = disabled || !pending || isLoading || Boolean(data || run.pendingAction)

  function decide(decision) {
    if (locked) return
    submit({ runId: run.runId, approvalId: approval.approvalId, decision, reason })
  }

  return (
    <section className="run-information-section" aria-label="人工审批">
      <h3>人工审批</h3>
      <p>{approval?.description || approval?.action || '正在获取审批内容…'}</p>
      {!pending && <p role="status">正在同步审批状态…</p>}
      {pending && !data && !run.pendingAction && (
        <Space direction="vertical" style={{ width: '100%' }}>
          <Input.TextArea aria-label="驳回原因" placeholder="驳回原因（可选）"
            value={reason} onChange={event => setReason(event.target.value)} disabled={locked} />
          <Space>
            <Button type="primary" disabled={locked} onClick={() => decide('approve')}>批准</Button>
            <Button danger disabled={locked} onClick={() => decide('reject')}>驳回</Button>
          </Space>
        </Space>
      )}
      {isLoading && <p role="status">正在提交…</p>}
      {data && !run.pendingAction && run.controlError?.requestId !== data.requestId && (
        <p role="status">已提交{data.action === 'approve' ? '批准' : '驳回'}，等待 Agent 确认…</p>
      )}
      {error && <p role="alert" className="inline-error">
        {error.status === 409 ? '审批状态已变化，请核对最新任务状态。' : error.message}
      </p>}
    </section>
  )
}
