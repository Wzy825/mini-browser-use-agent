import { useEffect, useState } from 'react'
import { Alert, Button, Form, Input, Modal, Popconfirm, Select, Table, message } from 'antd'
import { Globe, Plus, RefreshCw, Search } from 'lucide-react'
import StandaloneBrowserPreview from '../components/StandaloneBrowserPreview'
import { listProfiles } from '../api/profiles'
import { getBrowserRequest } from '../api/browserSessionRequests'
import {
  useCreateBrowserMutation, useGetBrowsersQuery, useStopBrowserMutation,
} from '../api/browserSessions'
import './BrowserPage.css'

const useMock = import.meta.env.VITE_USE_MOCK === 'true'
const storageKey = 'mini-browser-use-agent:browser-sessions'
const labels = {
  starting: '启动中', running: '运行中', stopped: '已停止',
  expired: '已失效', failed: '异常', unavailable: '查询失败',
}

function readRecords() {
  try {
    const saved = JSON.parse(sessionStorage.getItem(storageKey) || '[]')
    return Array.isArray(saved) ? saved.filter(item => typeof item?.sessionId === 'string') : []
  } catch {
    return []
  }
}

function Status({ status }) {
  const color = {
    running: 'running', starting: 'pending', stopped: 'succeeded', expired: 'succeeded',
  }[status] || 'failed'
  return <span className={'status-badge status-badge--' + color}>{labels[status] || status}</span>
}

function duration(start, end) {
  if (!start) return '—'
  const seconds = Math.max(0, Math.floor(((end || Date.now()) - Date.parse(start)) / 1000))
  if (!Number.isFinite(seconds)) return '—'
  return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map(n => String(n).padStart(2, '0')).join(':')
}

export default function BrowserPage() {
  const [records, setRecords] = useState(readRecords)
  const [selected, setSelected] = useState(records[0]?.sessionId)
  const [filter, setFilter] = useState('all')
  const [search, setSearch] = useState('')
  const [creating, setCreating] = useState(false)
  const [previewId, setPreviewId] = useState(null)
  const [form] = Form.useForm()
  const [create, creation] = useCreateBrowserMutation()
  const [stop, stopping] = useStopBrowserMutation()
  const [notice, noticeHolder] = message.useMessage()
  const [profileOptions, setProfileOptions] = useState([])
  const [profilesLoading, setProfilesLoading] = useState(false)
  const [profilesError, setProfilesError] = useState('')
  const [profileRefresh, setProfileRefresh] = useState(0)

  // 每次打开弹窗读取真实 Profile，失败也可继续创建不带 Profile 的浏览器。
  useEffect(() => {
    if (useMock || !creating) return
    const controller = new AbortController()
    listProfiles(controller.signal).then(items => {
      if (!controller.signal.aborted) setProfileOptions(items)
    }).catch(error => {
      if (!controller.signal.aborted) setProfilesError(error.response?.data?.error?.message || error.message)
    }).finally(() => {
      if (!controller.signal.aborted) setProfilesLoading(false)
    })
    return () => controller.abort()
  }, [creating, profileRefresh])

  function refreshProfiles() {
    if (useMock) return
    setProfileOptions([])
    setProfilesError('')
    setProfilesLoading(true)
    setProfileRefresh(value => value + 1)
  }

  // 标签页只保存本次创建的会话记录，不保存临时 WebSocket 地址。
  useEffect(() => {
    sessionStorage.setItem(storageKey, JSON.stringify(records))
  }, [records])

  const ids = records.filter(item => !item.closedAt && !item.expired).map(item => item.sessionId)
  const { data = [], refetch, isFetching } = useGetBrowsersQuery(ids, {
    skip: !ids.length,
    pollingInterval: 5000,
    refetchOnMountOrArgChange: true,
  })
  // 只有后端明确告知会话不存在才停止查询，网络中断后仍可自动恢复。
  const expired = data.filter(row => row.status === 'expired' && ids.includes(row.sessionId))
    .map(row => row.sessionId)
  if (expired.length) {
    setRecords(records.map(item => expired.includes(item.sessionId)
      ? { ...item, expired: true } : item))
  }

  const rows = records.map(record => {
    if (record.closedAt) return { ...record, status: 'stopped' }
    if (record.expired) return { ...record, status: 'expired', reason: '该会话已被回收，请重新创建。' }
    const live = data.find(item => item.sessionId === record.sessionId)
    return { status: 'starting', ...record, ...live }
  })
  const matches = rows.filter(row =>
    [row.name, row.currentUrl, row.url, row.sessionId].join(' ').toLowerCase()
      .includes(search.trim().toLowerCase())
  )
  const visible = matches.filter(row => filter === 'all' || row.status === filter)
  const active = visible.find(row => row.sessionId === selected) || visible[0]
  const preview = rows.find(row => row.sessionId === previewId)

  // 网址与 Profile 都相同才复用幂等键，避免请求超时后重复创建 Chrome。
  const [request, setRequest] = useState(null)
  async function handleCreate(values) {
    if (creation.isLoading) return
    const url = values.url.trim()
    const profileId = useMock ? '' : values.profileId || ''
    const selectedProfile = profileOptions.find(item => item.id === profileId)
    if (profileId && !selectedProfile) {
      notice.error('所选 Profile 已不可用，请刷新列表')
      return
    }
    const nextRequest = getBrowserRequest(request, url, profileId)
    setRequest(nextRequest)
    const { data: sessionId } = await create(nextRequest)
    if (!sessionId) return
    const name = values.name?.trim() || new URL(url).hostname
    setRecords(previous => [
      { sessionId, name, url, profileId, profileName: selectedProfile?.name }, ...previous.filter(item => item.sessionId !== sessionId),
    ])
    setSelected(sessionId)
    setSearch('')
    setFilter('all')
    setCreating(false)
    setPreviewId(sessionId)
  }

  async function handleStop(row) {
    const { data: result } = await stop(row.sessionId)
    if (!result) return
    setRecords(previous => previous.map(item => item.sessionId === result.sessionId
      ? { ...item, readyAt: row.readyAt, closedAt: Date.parse(result.closedAt) || Date.now(), profileSaved: result.profileSaved } : item))
    if (previewId === row.sessionId) setPreviewId(null)
    if (row.profileId) {
      if (result.profileSaved === true) notice.success('浏览器已停止，Profile 数据已保存')
      else if (result.profileSaved === false) notice.warning('浏览器已停止，但 Profile 数据未保存')
      else notice.warning('浏览器已停止，但未确认 Profile 数据是否保存')
      // Profile 页面进入时也会重新查询元数据。
      if (creating) refreshProfiles()
    }
  }

  const columns = [
    {
      title: '会话信息', width: 210,
      render: (_, row) => (
        <div className="session-name">
          <Globe size={21} />
          <div><strong title={row.name}>{row.name}</strong><small title={row.sessionId}>{row.sessionId}</small></div>
        </div>
      ),
    },
    { title: '状态', width: 105, render: (_, row) => <Status status={row.status} /> },
    { title: '页面地址', ellipsis: true, render: (_, row) => row.currentUrl || row.url },
    { title: '运行时长', width: 108, render: (_, row) => duration(row.readyAt, row.closedAt) },
    {
      title: '操作', width: 198,
      render: (_, row) => (
        <div className="session-actions">
          <Button size="small" onClick={() => setSelected(row.sessionId)}>查看</Button>
          <Button size="small" type="primary" disabled={row.status !== 'running' || !row.previewUrl}
            onClick={() => { setSelected(row.sessionId); setPreviewId(row.sessionId) }}>
            连接
          </Button>
          <Popconfirm title="停止浏览器？" description="当前页面及未保存的内容将关闭。"
            okText="停止" cancelText="取消" onConfirm={() => handleStop(row)}>
            <Button size="small" disabled={stopping.isLoading || !['running', 'starting'].includes(row.status)}>
              停止
            </Button>
          </Popconfirm>
        </div>
      ),
    },
  ]

  return (
    <main className="browser-manager">
      {noticeHolder}
      <section className="session-list">
        <header>
          <h1>浏览器</h1>
          <Button aria-label="刷新会话" icon={<RefreshCw size={16} />} loading={isFetching}
            disabled={!ids.length} onClick={() => refetch()} />
          <Button type="primary" icon={<Plus size={18} />} onClick={() => {
            creation.reset()
            setRequest(null)
            form.resetFields()
            refreshProfiles()
            setCreating(true)
          }}>创建浏览器</Button>
        </header>
        <div className="session-tools">
          <div className="session-filters">
            {Object.entries({ all: '全部', ...labels }).map(([key, label]) => {
              const count = key === 'all' ? matches.length : matches.filter(row => row.status === key).length
              if (!count && ['expired', 'unavailable'].includes(key) && key !== filter) return null
              return (
                <button key={key} aria-pressed={filter === key} onClick={() => setFilter(key)}>
                  {key !== 'all' && <Status status={key} />}
                  {key === 'all' && label} {count}
                </button>
              )
            })}
          </div>
          <Input allowClear prefix={<Search size={16} />} placeholder="搜索会话名称、ID 或 URL"
            value={search} onChange={event => setSearch(event.target.value)} />
        </div>
        {stopping.error && <Alert type="error" title={stopping.error.message} />}
        <Table rowKey="sessionId" size="small" columns={columns} dataSource={visible}
          pagination={{ pageSize: 10, hideOnSinglePage: true, showSizeChanger: false }}
          scroll={{ x: 760 }} locale={{ emptyText: records.length ? '没有匹配的会话' : '当前标签页尚未创建浏览器' }}
          rowClassName={row => row === active ? 'session-selected' : ''}
          onRow={row => ({ onClick: () => setSelected(row.sessionId) })} />
      </section>

      <aside className="session-details">
        <h2>浏览器会话详情</h2>
        {active && <>
          <h3 title={active.name}>{active.name}</h3>
          <dl>
            <dt>运行状态</dt><dd><Status status={active.status} /></dd>
            <dt>会话 ID</dt><dd>{active.sessionId}</dd>
            {active.profileId && <><dt>Profile</dt><dd>{active.profileName || active.profileId}</dd></>}
            <dt>运行时长</dt><dd>{duration(active.readyAt, active.closedAt)}</dd>
          </dl>
          <h4>{active.currentUrl ? '当前 URL' : '起始 URL'}</h4>
          <p>{active.currentUrl || active.url}</p>
          {active.profileId && active.closedAt && <Alert showIcon
            type={active.profileSaved === true ? 'success' : 'warning'}
            title={active.profileSaved === true ? 'Profile 数据已保存' : active.profileSaved === false ? 'Profile 数据未保存' : '未确认 Profile 数据是否保存'} />}
          {active.reason && <p role="alert">{active.reason}</p>}
          {active.status === 'running' && !active.previewUrl && <p>等待预览地址</p>}
        </>}
      </aside>

      <Modal title="创建浏览器" open={creating} okText="创建并预览" cancelText="取消"
        confirmLoading={creation.isLoading} onOk={() => form.submit()}
        onCancel={() => { if (!creation.isLoading) setCreating(false) }}>
        <Form form={form} layout="vertical" onFinish={handleCreate} disabled={creation.isLoading}>
          <Form.Item name="name" label="会话名称">
            <Input maxLength={60} placeholder="默认使用网站域名" />
          </Form.Item>
          <Form.Item name="url" label="起始网址" rules={[
            { required: true, message: '请输入起始网址' },
            { type: 'url', pattern: /^https?:\/\//i, message: '请输入完整的 HTTP 或 HTTPS 地址' },
          ]}>
            <Input placeholder="https://example.com" />
          </Form.Item>
          {!useMock && <Form.Item name="profileId" label="Profile（可选）"
            extra="使用已有浏览器数据；网站登录是否仍有效，需要进入网页确认。">
            <Select allowClear showSearch optionFilterProp="label"
              loading={profilesLoading} disabled={profilesLoading || Boolean(profilesError)}
              placeholder="不选择则使用临时浏览器"
              notFoundContent={profilesLoading ? '加载中' : '暂无 Profile'}
              options={profileOptions.map(profile => ({ value: profile.id, label: profile.name }))} />
          </Form.Item>}
          {profilesError && <Alert showIcon type="warning" title={profilesError}
            action={<Button size="small" onClick={() => { form.setFieldValue('profileId', undefined); refreshProfiles() }}>重试</Button>} />}
        </Form>
        {creation.error && <Alert type="error" title={creation.error.message} />}
      </Modal>

      <Modal open={Boolean(preview)} title={preview?.name} width="min(1100px, 94vw)"
        footer={null} destroyOnHidden onCancel={() => setPreviewId(null)}>
        {preview && (['expired', 'stopped', 'unavailable'].includes(preview.status)
          ? <p role="status">{preview.reason || labels[preview.status]}</p>
          : <StandaloneBrowserPreview key={preview.sessionId} session={preview} />)}
      </Modal>
    </main>
  )
}
