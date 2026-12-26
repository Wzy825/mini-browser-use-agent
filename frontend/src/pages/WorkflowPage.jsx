import { useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { Alert, Button, Card, Col, Drawer, Empty, Input, Row, Select, Space, Table, Tag, Tooltip } from 'antd'
import { ArrowRight, Clock3, Download, FileText, Layers, ListChecks, Monitor, Pencil, Play, Plus, RefreshCw, Search, ShoppingCart, SlidersHorizontal, UserRound } from 'lucide-react'
import RunStatusBadge from '../components/RunStatusBadge'
import { useListWorkflowsQuery, useGetWorkflowQuery, useWorkflowHistoryQuery, useRunWorkflowMutation } from '../api/workflows'
import './WorkflowPage.css'

const useMock = import.meta.env.VITE_USE_MOCK === 'true'
const fieldLabels = {
  startUrl: { label: '起始网页地址', placeholder: 'https://example.com', hint: '请输入需要读取标题的网页网址。' },
  expectedTitle: { label: '预期页面标题', placeholder: '例如：Example Domain', hint: '选填，用于描述预期结果。' },
}

// 其他卡片仅展示规划中的模板类型，不代表后端已实现。
const templates = [
  { workflowId: 'page-title', icon: FileText, description: '访问指定网页，读取实际页面标题并返回结果。', scene: '网页检查', required: '起始网页地址', profile: '无需 Profile', profileType: 'none', output: '文本' },
  { workflowId: 'planned-compare', name: '多网站商品比价', icon: ShoppingCart, description: '在多个电商网站搜索同一商品，比较价格并输出汇总结果。', scene: '数据收集', required: '商品名称、对比网站', profile: '可选电商平台 Profile', profileType: 'optional', output: 'Excel' },
  { workflowId: 'planned-download', name: '登录后下载报表', icon: Download, description: '登录指定网站，按条件生成并下载报表文件。', scene: '办公自动化', required: '目标网站、报表类型、时间范围', profile: '需要目标网站 Profile', profileType: 'required', output: '文件' },
  { workflowId: 'planned-regression', name: '网站回归测试', icon: Monitor, description: '按照预设用例自动访问网站并完成回归测试。', scene: '网页检查', required: '目标网站、测试用例', profile: '可选登录 Profile', profileType: 'optional', output: 'Markdown' },
  { workflowId: 'planned-form', name: '表单填写与审批', icon: ListChecks, description: '打开业务系统，按规则填写表单并跟进审批结果。', scene: '办公自动化', required: '目标系统、表单模板、数据', profile: '需要业务系统 Profile', profileType: 'required', output: 'JSON' },
  { workflowId: 'planned-research', name: '行业信息收集', icon: Layers, description: '从指定信息来源收集最新内容，整理成结构化报告。', scene: '数据收集', required: '行业关键词、信息来源、时间范围', profile: '可选登录 Profile', profileType: 'optional', output: 'Markdown' },
]
const supported = templates[0]
const defaultFilters = { search: '', scene: 'all', output: 'all', profile: 'all', sort: 'default' }
const initialValues = template => Object.fromEntries(template.parameters.map(parameter => [parameter.name, parameter.default]))
const formatTime = value => {
  const time = new Date(value)
  return value && !Number.isNaN(time.getTime()) ? time.toLocaleString('zh-CN', { hour12: false }) : '—'
}

function TemplateCard({ template, onRun }) {
  const Icon = template.icon
  const available = template.workflowId === supported.workflowId
  return (
    <Card size="small" className="workflow-template-card">
      <div className="workflow-card-heading">
        <span className="workflow-template-icon"><Icon size={24} aria-hidden="true" /></span>
        <div className="workflow-card-intro">
          <h3>{template.name} <Tag color={available ? 'orange' : 'default'}>{available ? '内置' : '规划中'}</Tag></h3>
          <p>{template.description}</p>
        </div>
      </div>
      <div className="workflow-card-details">
        <div><SlidersHorizontal size={14}/><span>必填参数</span><strong>{template.required}</strong></div>
        <div><UserRound size={14}/><span>Profile 要求</span><strong>{template.profile}</strong></div>
        <div><FileText size={14}/><span>输出格式</span><strong>{template.output}</strong></div>
      </div>
      <div className="workflow-card-footer">
        <div className="workflow-card-metrics"><div><small>成功率</small><strong>—</strong></div><div><small>平均耗时</small><strong>—</strong></div></div>
        <Space size={6}>
          <Button size="small" type={available ? 'primary' : 'default'} ghost={available} disabled={!available}
            icon={<Play size={13}/>} onClick={onRun}>运行</Button>
          <Tooltip title="自定义工作流暂未支持"><span><Button size="small" disabled icon={<Pencil size={13}/>}>编辑</Button></span></Tooltip>
        </Space>
      </div>
    </Card>
  )
}

function WorkflowFilters({ filters, onChange, onReset }) {
  const options = (label, values) => [{ value: 'all', label }, ...values.map(value => ({ value, label: value }))]
  return (
    <div className="workflow-filters">
      <Input allowClear prefix={<Search size={16}/>} placeholder="搜索工作流名称、描述或参数" aria-label="搜索工作流"
        value={filters.search} onChange={event => onChange('search', event.target.value)} />
      <Select aria-label="筛选场景" value={filters.scene} onChange={value => onChange('scene', value)}
        options={options('全部场景', ['网页检查', '数据收集', '办公自动化'])} />
      <Select aria-label="筛选输出格式" value={filters.output} onChange={value => onChange('output', value)}
        options={options('全部输出格式', ['文本', 'Excel', '文件', 'Markdown', 'JSON'])} />
      <Select aria-label="筛选 Profile" value={filters.profile} onChange={value => onChange('profile', value)}
        options={[{ value: 'all', label: '全部 Profile' }, { value: 'none', label: '无需 Profile' },
          { value: 'optional', label: '可选 Profile' }, { value: 'required', label: '需要 Profile' }]} />
      <Tooltip title="暂无可用成功率数据"><Select aria-label="成功率排序（暂无数据）" disabled value={filters.sort}
        options={[{ value: 'default', label: '成功率' }]} /></Tooltip>
      <Button type="text" onClick={onReset}>重置</Button>
    </div>
  )
}

function RunDrawer({ onClose, preset }) {
  const { data, error, refetch } = useGetWorkflowQuery(supported.workflowId)
  if (!data) return (
    <Drawer open onClose={onClose} title="运行工作流" loading={!error}>
      {error && <Alert type="error" title={error.message} action={<Button onClick={refetch}>重试</Button>} />}
    </Drawer>
  )
  return <RunForm template={data} preset={preset} onClose={onClose} />
}

function RunForm({ template, preset, onClose }) {
  const navigate = useNavigate()
  const [runWorkflow] = useRunWorkflowMutation()
  const [values, setValues] = useState(() => ({ ...initialValues(template), ...preset }))
  const [submitting, setSubmitting] = useState(false)
  const submittingRef = useRef(false)
  const [error, setError] = useState('')
  const [createdId, setCreatedId] = useState('')
  function reset() { setValues(initialValues(template)); setError(''); setCreatedId('') }
  async function handleRun(event) {
    event.preventDefault()
    if (submittingRef.current) return
    submittingRef.current = true
    setSubmitting(true); setError(''); setCreatedId('')
    try {
      const { runId } = await runWorkflow({ id: template.workflowId, values }).unwrap()
      if (!runId) throw new Error('创建响应缺少任务编号')
      if (useMock) setCreatedId(runId)
      else navigate('/runs/' + encodeURIComponent(runId))
    } catch (runError) {
      setError(runError.message || '创建任务失败，请重试')
    } finally {
      submittingRef.current = false
      setSubmitting(false)
    }
  }
  return (
    <Drawer title={template.name} open onClose={() => { if (!submitting) onClose() }}
      closable={!submitting} maskClosable={!submitting} width={480}>
      <p className="muted">{supported.description}</p>
      <div className="workflow-steps" aria-label="工作流步骤示意">
        <span>打开网页</span><ArrowRight size={15}/><span>读取标题</span><ArrowRight size={15}/><span>返回结果</span>
      </div>
      <form className="workflow-form" onSubmit={handleRun} aria-busy={submitting}>
        {template.parameters.map(parameter => {
          const field = fieldLabels[parameter.name] ?? { label: parameter.name }
          const id = 'workflow-field-' + parameter.name
          return <div className="workflow-field" key={parameter.name}>
            <label htmlFor={id}>{field.label}{parameter.required ? <span className="workflow-required"> *</span> : '（选填）'}</label>
            <Input id={id} type={parameter.name === 'startUrl' ? 'url' : 'text'} required={parameter.required}
              disabled={submitting} aria-describedby={id + '-hint'} placeholder={field.placeholder}
              value={values[parameter.name] ?? ''} onChange={event => setValues(previous => ({ ...previous, [parameter.name]: event.target.value }))} />
            <small id={id + '-hint'} className="muted">{field.hint}</small>
          </div>
        })}
        {error && <Alert showIcon type="error" title={error} />}
        {createdId && <Alert showIcon type="success" title="模拟任务已创建"
          description={<Link to={'/runs/' + encodeURIComponent(createdId)}>查看任务详情 →</Link>} />}
        <div className="workflow-form-actions">
          <Button disabled={submitting} onClick={reset}>重置参数</Button>
          <Button type="primary" htmlType="submit" disabled={submitting} loading={submitting} icon={<Play size={15}/>}>
            {useMock ? '创建模拟任务' : '运行工作流'}
          </Button>
        </div>
      </form>
    </Drawer>
  )
}

function RunHistory({ template, onReuse }) {
  const { data, isFetching, error, refetch } = useWorkflowHistoryQuery(template.workflowId, {
    refetchOnMountOrArgChange: true,
  })
  const history = data?.items ?? []
  const columns = [
    { title: '运行时间', dataIndex: 'createdAt', width: 166, render: formatTime },
    { title: '工作流', width: 126, render: () => template.name },
    { title: '输入摘要', width: 210, ellipsis: true, render: (_, row) => row.parameters.startUrl + (row.parameters.expectedTitle ? ' · ' + row.parameters.expectedTitle : '') },
    { title: 'Profile', width: 88, render: () => '无' },
    { title: '输出格式', width: 88, render: () => supported.output },
    { title: '状态', dataIndex: 'status', width: 112, render: status => <RunStatusBadge status={status}/> },
    { title: '耗时', width: 70, render: () => '—' },
    { title: '成功率', width: 75, render: () => '—' },
    { title: '操作', width: 132, render: (_, row) => <Space size={8}><Link to={'/runs/' + encodeURIComponent(row.runId)}>查看</Link><Button size="small" type="link" onClick={() => onReuse(row)}>复用</Button></Space> },
  ]
  return (
    <Card className="workflow-history" size="small">
      <header className="workflow-section-header">
        <h2><Clock3 size={18}/> 最近运行 <small className="muted">（{history.length}）</small></h2>
        <Button size="small" loading={isFetching} icon={<RefreshCw size={14}/>} onClick={refetch}>刷新记录</Button>
      </header>
      {error && <Alert type="error" showIcon title={error.message} />}
      <Table loading={isFetching} columns={columns} dataSource={history} rowKey="runId" size="small" scroll={{ x: 1027 }}
        pagination={history.length > 5 ? { pageSize: 5, hideOnSinglePage: true, showSizeChanger: false } : false}
        locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={useMock ? '暂无模拟运行记录，运行内置模板后可在此查看。' : '暂无运行记录'} /> }} />
    </Card>
  )
}

export default function WorkflowPage() {
  const [filters, setFilters] = useState(defaultFilters)
  const [preset, setPreset] = useState(null)
  const { data, error, isLoading, refetch } = useListWorkflowsQuery()
  // 只开放服务端已提供、且前端支持的模板。
  const titleTemplate = data?.items?.find(item => item.workflowId === supported.workflowId)
  const cards = titleTemplate ? [{ ...supported, ...titleTemplate }, ...templates.slice(1)] : templates.slice(1)
  const visibleTemplates = cards.filter(template => {
    const matchesSearch = [template.name, template.description, template.required].some(value => value.toLowerCase().includes(filters.search.trim().toLowerCase()))
    return matchesSearch && (filters.scene === 'all' || template.scene === filters.scene)
      && (filters.output === 'all' || template.output === filters.output)
      && (filters.profile === 'all' || template.profileType === filters.profile)
  })
  return (
    <main className="workflow-page" aria-labelledby="workflow-title">
      <header className="workflow-page-header">
        <div>
          <h1 id="workflow-title">工作流</h1>
          <p>预置可复用的自动化工作流模板，开箱即用；更多模板与自定义功能正在规划中。</p>
        </div>
        <Space wrap>
          <Tag color={useMock ? 'orange' : 'default'}>{useMock ? '模拟演示' : '真实模式'}</Tag>
          <Tooltip title="新建自定义工作流暂未支持"><span><Button type="primary" disabled icon={<Plus size={16}/>}>新建工作流</Button></span></Tooltip>
        </Space>
      </header>
      <WorkflowFilters filters={filters} onChange={(key, value) => setFilters(previous => ({ ...previous, [key]: value }))} onReset={() => setFilters(defaultFilters)}/>
      <section aria-label="工作流模板" aria-busy={isLoading}>
        {isLoading && <p>正在加载工作流…</p>}
        {error && <Alert showIcon type="error" title={error.message} action={<Button onClick={refetch}>重试</Button>} />}
        <Row gutter={[12, 12]}>
          {visibleTemplates.map(template => <Col key={template.workflowId} xs={24} md={12} xl={8} className="workflow-card-column">
            <TemplateCard template={template} onRun={() => setPreset({})}/>
          </Col>)}
        </Row>
        {!visibleTemplates.length && <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有匹配的工作流模板" />}
      </section>
      {titleTemplate && <RunHistory template={titleTemplate} onReuse={row => setPreset(row.parameters)} />}
      {preset && <RunDrawer preset={preset} onClose={() => setPreset(null)} />}
    </main>
  )
}
