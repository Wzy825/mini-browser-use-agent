import { useState } from 'react'
import { Alert, Button, Input, Modal, Steps, Tabs, Timeline } from 'antd'
import { Bot, Check, CircleAlert, Hand, X } from 'lucide-react'
import { approvalSteps } from '../mocks/approvals'
import './ApprovalPanel.css'

function AgentMessages({ messages }) {
  return (
    <ol className="approval-messages" aria-label="Agent 消息">
      {messages.map(message => (
        <li key={message.id}>
          <span className="approval-avatar" aria-hidden="true">
            <Bot size={18} />
          </span>
          <div>
            <strong>Agent</strong>
            <time dateTime={message.time}>{message.time}</time>
            <p>{message.text}</p>
          </div>
        </li>
      ))}
    </ol>
  )
}

export default function ApprovalPanel({ messages = [], fields }) {
  // 仅切换样例视图，不提交审批，也不改变真实任务的控制权。
  const [preview, setPreview] = useState(null)
  // 审批状态独立于弹窗，打开或取消弹窗时仍为待确认。
  const [approvalStatus, setApprovalStatus] = useState('pending')
  const closePreview = () => setPreview(null)
  const approved = approvalStatus === 'approved'
  const currentStep = approved ? 3 : 2

  //用户批准之后执行
  function handleApprove() {
    setApprovalStatus('approved')
    closePreview()
  }

  return (
    <div className="approval-panel">
      <Tabs items={[
        {
          key: 'review',
          label: '协作与确认',
          children: (
            <>
              <AgentMessages messages={messages} />
              {approved && (
                <Alert className="approval-outcome" type="success" showIcon
                  title="已批准（模拟）" description="下一步：提交供应商申请并获取结果。" />
              )}
              {!approved && (preview === 'takeover'
                ? <TakeoverSample onClose={closePreview} />
                : <ApprovalCard fields={fields} onPreview={setPreview} />)}
            </>
          ),
        },
        {
          key: 'log',
          label: '运行日志',
          children: (
            <Timeline items={approvalSteps.filter(step => step.time).map(step => ({
              title: step.time,
              content: step.detail,
            }))} />
          ),
        },
      ]} />

      <section className="approval-progress">
        <header><h3>任务进度</h3><span>{currentStep} / {approvalSteps.length}</span></header>
        <Steps orientation="vertical" size="small" current={currentStep}
          items={approvalSteps.map((step, index) => ({
            title: <span className="approval-step">
              {approved && index === 2 ? '人工确认通过' : step.title}
              {step.time && !(approved && index === 2) && <time>{step.time}</time>}
            </span>,
          }))}
        />
      </section>

      <Modal className="approval-dialog" centered width={440}
        title="驳回修改 · 样例" open={preview === 'reject'} onCancel={closePreview}
        destroyOnHidden okText="确认驳回" cancelText="取消" okButtonProps={{ disabled: true }}>
        <label htmlFor="approval-reason">修改意见</label>
        <Input.TextArea id="approval-reason" rows={4} placeholder="请指出需要修改的字段及原因" />
      </Modal>
      <Modal
        className="approval-dialog"
        centered
        width={440}
        title="确认提交 · 样例"
        open={preview === 'approve'}
        onCancel={closePreview}
        onOk={handleApprove}
        okText="提交申请"
        cancelText="取消"
      >
        <p>批准后，Agent 将提交供应商申请并获取审核结果。</p>
      </Modal>
    </div>
  )
}

function TakeoverSample({ onClose }) {
  return (
    <section className="approval-card approval-takeover">
      <h3><Hand size={18} />人工接管中 · 样例</h3>
      <p>仅预览接管界面，键盘和鼠标未连接。</p>
      <Button block type="primary" disabled>归还控制权并恢复 Agent</Button>
      <Button block type="link" onClick={onClose}>返回审批样例</Button>
    </section>
  )
}

function ApprovalCard({ fields, onPreview }) {
  return (
    <section className="approval-card" aria-label="需要人工确认">
      <h3><CircleAlert size={18} />需要人工确认</h3>
      <p>确认后将提交供应商申请。</p>
      <dl>
        {fields.map(({ label, value }) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      <div className="approval-actions">
        <Button type="primary" icon={<Check size={15} />} onClick={() => onPreview('approve')}>确认提交</Button>
        <Button icon={<X size={15} />} onClick={() => onPreview('reject')}>驳回修改</Button>
      </div>
      <Button block type="text" icon={<Hand size={15} />} onClick={() => onPreview('takeover')}>人工接管</Button>
    </section>
  )
}
