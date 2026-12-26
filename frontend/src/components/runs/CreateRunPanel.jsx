import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  ChevronDown, X, Play, UserRound, Table2, FileText, Braces, Clock3, SquarePlay, ShieldCheck,
} from 'lucide-react'
import { useCreateRunMutation } from '../../api/runsApi'
import { buildCreateRunRequest } from '../../api/createRunRequest'
import { listProfiles } from '../../api/profiles'
import './CreateRunPanel.css'

const useMock = import.meta.env.VITE_USE_MOCK === 'true'

// 尚无真实接口支持的下拉选项只供演示模式使用。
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

function TaskSelect({ name, label, icon, options, disabled = false }) {
  const [value, setValue] = useState(options[0])
  // 输出格式按选中值切换图标，其余下拉框沿用固定图标。
  const Icon = name === 'format' ? formatIcons[value] : icon

  return (
    <div className="form-field">
      <label htmlFor={name}>{label}{disabled ? '（暂未接入）' : '（模拟）'}</label>
      <div className="task-select">
        <Icon size={18} aria-hidden="true" />
        <select id={name} name={name} disabled={disabled} value={value} onChange={event => setValue(event.target.value)}>
          {options.map(option => <option key={option}>{option}</option>)}
        </select>
        <ChevronDown size={17} aria-hidden="true" />
      </div>
    </div>
  )
}

function TaskSwitch({ name, icon: Icon, label, description, disabled = false, defaultChecked = true }) {
  return (
    <label className="task-switch">
      <Icon size={20} aria-hidden="true" />
      <span>
        <strong>{label}</strong>
        <small>{description}</small>
      </span>
      <input type="checkbox" role="switch" name={name} defaultChecked={defaultChecked} disabled={disabled} />
    </label>
  )
}

function RealProfileSelect({ selected, setSelected, state, refresh }) {
  const { options, status, error } = state
  const unavailable = status !== 'ready' || !options.length
  return (
    <div className="form-field">
      <label htmlFor="profileId">Profile（可选）</label>
      <div className="task-select">
        <UserRound size={18} aria-hidden="true" />
        <select id="profileId" name="profileId" disabled={unavailable} value={selected}
          onChange={event => setSelected(event.target.value)}>
          <option value="">{status === 'loading' ? '正在加载 Profile…' : '不选择（临时浏览器）'}</option>
          {options.map(profile => <option key={profile.id} value={profile.id}>{profile.name}</option>)}
        </select>
        <ChevronDown size={17} aria-hidden="true" />
      </div>
      <small>使用已有浏览器数据；网站登录状态需在网页内确认。</small>
      {status === 'ready' && !options.length && <small>暂无可选择的 Profile。</small>}
      {status === 'error' && <div role="status" className="profile-load-error">
        <small>Profile 加载失败：{error}。仍可创建临时任务。</small>
        <button type="button" className="secondary-button" onClick={refresh}>重试</button>
      </div>}
    </div>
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
  const [selectedProfile, setSelectedProfile] = useState('')
  const [profileState, setProfileState] = useState({ options: [], status: 'loading', error: '' })
  const [profileRefresh, setProfileRefresh] = useState(0)

  useEffect(() => {
    if (useMock) return undefined
    const controller = new AbortController()
    listProfiles(controller.signal).then(options => {
      if (!controller.signal.aborted) setProfileState({ options, status: 'ready', error: '' })
    }).catch(error => {
      if (!controller.signal.aborted) setProfileState({
        options: [], status: 'error', error: error.response?.data?.error?.message || error.message,
      })
    })
    return () => controller.abort()
  }, [profileRefresh])

  function refreshProfiles() {
    setSelectedProfile('')
    setProfileState({ options: [], status: 'loading', error: '' })
    setProfileRefresh(value => value + 1)
  }
  const error = validationError || (createError && (createError.message || '创建失败，请稍后重试'))

  async function handleSubmit(event) {
    event.preventDefault()
    if (submitting) return
    const formData = new FormData(event.currentTarget)
    let params
    try {
      const profileId = useMock ? '' : selectedProfile
      if (profileId && (profileState.status !== 'ready' || !profileState.options.some(item => item.id === profileId))) {
        throw new Error('所选 Profile 已不可用，请重新选择')
      }
      params = buildCreateRunRequest({
        goal: formData.get('goal'),
        startUrl: formData.get('startUrl'),
        expectedTitle: formData.get('expectedTitle'),
        profileId,
        confirmSensitive: formData.has('confirmSensitive'),
      })
    } catch (error) {
      setValidationError(error.message)
      return
    }
    setValidationError('')
    const { data: created } = await createRun({
      ...params,
      ...(useMock ? { mockSettings: {
        profile: formData.get('profile'),
        format: formData.get('format'),
        timeLimit: formData.get('timeLimit'),
        record: formData.has('record'),
        confirmSensitive: formData.has('confirmSensitive'),
      } } : {}),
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
          <label htmlFor="startUrl">起始网址（可选）</label>
          <input id="startUrl" name="startUrl" type="url" placeholder="https://example.test/demo" />
          <small>不填写时由 Agent 按任务目标选择起始网站。</small>
          <label htmlFor="expectedTitle">预期页面标题（可选）</label>
          <input id="expectedTitle" name="expectedTitle" type="text" placeholder="例如：Example Domain" />
        </div>
        {!useMock && <RealProfileSelect selected={selectedProfile} setSelected={setSelectedProfile}
          state={profileState} refresh={refreshProfiles} />}
        {fields.filter(field => useMock || field.name !== 'profile').map(field => (
          <TaskSelect key={field.name} {...field} disabled={!useMock} />
        ))}
        <div>
          <TaskSwitch name="record" icon={SquarePlay} label={useMock ? '保存录像（模拟）' : '保存录像（暂未接入）'}
            description={useMock ? '记录任务执行过程，便于回放与复盘' : '录像设置暂不随任务提交'} disabled={!useMock} defaultChecked={useMock} />
          <TaskSwitch name="confirmSensitive" icon={ShieldCheck} label="所有点击前都需确认"
            description={useMock ? '仅模拟此设置，不触发真实审批。' : '关闭后，Agent 点击「提交」「删除」「支付」等指定按钮时仍需确认。'}
            defaultChecked={useMock} />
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
