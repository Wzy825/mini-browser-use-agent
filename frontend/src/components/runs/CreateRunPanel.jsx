import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  ChevronDown, X, Play, UserRound, Table2, FileText, Braces, Clock3, SquarePlay, ShieldCheck,
} from 'lucide-react'
import { useCreateRunMutation } from '../../api/runsApi'
import './CreateRunPanel.css'

// 下拉选项仅用于本地样例，真实配置以后端接口为准。
const formatIcons = {
  '结构化表格（Markdown）': Table2,
  '纯文本': FileText,
  JSON: Braces,
}

const fields = [
  { name: 'profile', label: 'Profile', icon: UserRound, options: ['通用助手（默认）', '调研助手'] },
  { name: 'format', label: '输出格式', options: Object.keys(formatIcons) },
  { name: 'timeLimit', label: '运行时限', icon: Clock3, options: ['30 分钟', '15 分钟', '60 分钟'] },
]

function TaskSelect({ name, label, icon, options }) {
  const [value, setValue] = useState(options[0])
  // 输出格式按选中值切换图标，其余下拉框沿用固定图标。
  const Icon = name === 'format' ? formatIcons[value] : icon

  return (
    <div className="form-field">
      <label htmlFor={name}>{label} <span>*</span></label>
      <div className="task-select">
        <Icon size={18} aria-hidden="true" />
        <select id={name} name={name} required value={value} onChange={event => setValue(event.target.value)}>
          {options.map(option => <option key={option}>{option}</option>)}
        </select>
        <ChevronDown size={17} aria-hidden="true" />
      </div>
    </div>
  )
}

function TaskSwitch({ name, icon: Icon, label, description }) {
  return (
    <label className="task-switch">
      <Icon size={20} aria-hidden="true" />
      <span>
        <strong>{label}</strong>
        <small>{description}</small>
      </span>
      <input type="checkbox" role="switch" name={name} defaultChecked />
    </label>
  )
}

function TaskGoal({ initialGoal }) {
  const [goal, setGoal] = useState(initialGoal)

  return (
    <div className="form-field">
      <label htmlFor="goal">任务目标 <span>*</span></label>
      <div className="goal-input">
        <textarea
          id="goal" name="goal" required maxLength={1000}
          placeholder="请输入任务目标"
          value={goal}
          onChange={event => setGoal(event.target.value)}
        />
        <span>{goal.length} / 1000</span>
      </div>
    </div>
  )
}

export default function CreateRunPanel({ initialGoal, onClose }) {
  const navigate = useNavigate()
  // 请求状态交给 RTK Query，表单校验提示由页面管理。
  const [createRun, { isLoading: submitting, error: createError }] = useCreateRunMutation()
  const [validationError, setValidationError] = useState('')
  const error = validationError || (createError && (createError.message || '创建失败，请稍后重试'))

  async function handleSubmit(event) {
    event.preventDefault()
    if (submitting) return
    const formData = new FormData(event.currentTarget)
    const goal = formData.get('goal').trim()
    const startUrl = formData.get('startUrl').trim()
    const expectedTitle = formData.get('expectedTitle').trim()
    if (!goal || !startUrl) {
      setValidationError('请填写任务目标和测试页地址')
      return
    }
    setValidationError('')
    const { data: created } = await createRun({
      goal,
      startUrl,
      expectedTitle: expectedTitle || undefined,
      mockSettings: {
        profile: formData.get('profile'),
        format: formData.get('format'),
        timeLimit: formData.get('timeLimit'),
        record: formData.has('record'),
        confirmSensitive: formData.has('confirmSensitive'),
      },
    })

    // 请求失败时留在表单，错误信息由 Hook 提供。
    if (created?.runId) {
      navigate(`/runs/${encodeURIComponent(created.runId)}`)
    }
  }

  return (
    <aside className="create-panel" aria-labelledby="create-heading">
      <div className="panel-heading">
        <h2 id="create-heading">新建任务</h2>
        <button className="close-button" aria-label="关闭新建任务" disabled={submitting} onClick={onClose}>
          <X size={20} />
        </button>
      </div>
      <form className="create-form" onSubmit={handleSubmit} aria-busy={submitting}>
        <TaskGoal initialGoal={initialGoal} />
        <div className="form-field">
          <label htmlFor="startUrl">测试页地址 <span>*</span></label>
          <input id="startUrl" name="startUrl" type="url" required placeholder="https://example.test/demo" />
          <label htmlFor="expectedTitle">预期页面标题（可选）</label>
          <input id="expectedTitle" name="expectedTitle" type="text" placeholder="例如：Example Domain" />
        </div>
        {fields.map(field => (
          <TaskSelect key={field.name} {...field} />
        ))}
        <div>
          <TaskSwitch name="record" icon={SquarePlay} label="保存录像"
            description="记录任务执行过程，便于回放与复盘" />
          <TaskSwitch name="confirmSensitive" icon={ShieldCheck} label="敏感操作前确认"
            description="涉及登录、支付、下单等敏感操作时暂停并确认" />
        </div>
        {error && <p className="inline-error" role="alert">{error}</p>}
        <div className="form-submit">
          <button className="primary-button" type="submit" disabled={submitting}>
            <Play size={21} aria-hidden="true" />
            {submitting ? '正在创建…' : '运行任务'}
          </button>
        </div>
      </form>
    </aside>
  )
}
