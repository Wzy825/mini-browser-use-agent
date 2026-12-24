import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Select, Table, Empty, Modal, Form, Dropdown, message, Spin, Tag } from 'antd'
import { AppWindow, Ellipsis, Layers, Plus, Search, ShieldCheck, UserRound } from 'lucide-react'
import { loadProfiles, saveProfiles } from '../mocks/Profiles'
import { listProfiles, createProfile, getProfile, renameProfile, deleteProfile } from '../api/profiles'
import './ProfilePage.css'

const useMock = import.meta.env.VITE_USE_MOCK === 'true'
const errorMessage = error => error.response?.data?.error?.message || error.message || '请求失败'
const formatTime = value => value ? new Date(value).toLocaleString('zh-CN') : '未使用'
const statusOptions = [
  { value: 'all', label: '全部状态' },
  { value: 'valid', label: useMock ? '有效' : '有浏览器数据' },
  { value: 'expired', label: useMock ? '需重新认证' : '本地数据失效' },
  { value: 'unknown', label: '未知' },
]

function ProfileStatus({ status }) {
  return (
    <span className={`profile-status profile-status--${status}`}>
      {statusOptions.find(item => item.value === status)?.label ?? '未知'}
    </span>
  )
}

const columns = [
  { title: 'Profile 名称', dataIndex: 'name', ellipsis: true },
  { title: '站点', dataIndex: 'site', ellipsis: true, render: site => site || '暂无记录' },
  ...(useMock ? [{ title: '账号标识', dataIndex: 'account', ellipsis: true }] : []),
  { title: '状态', dataIndex: 'status', width: 114, render: status => <ProfileStatus status={status} /> },
  { title: '最近使用', dataIndex: 'lastUsed', width: useMock ? 104 : 170, render: value => useMock ? value : formatTime(value) },
  { title: '项目范围', dataIndex: 'scope', width: 100, render: scope => scope || '未指定' },
]

export default function ProfilePage() {
  const [profiles, setProfiles] = useState(() => useMock ? loadProfiles() : [])
  const [notice, noticeHolder] = message.useMessage()
  const [modal, modalHolder] = Modal.useModal()
  const [keyword, setKeyword] = useState('')
  const [statusFilter, setStatusFilter] = useState('all')
  const [selectedId, setSelectedId] = useState(profiles[0]?.id)
  const [isModalOpen, setIsModalOpen] = useState(false)
  const [editingId, setEditingId] = useState(null)
  const [form] = Form.useForm()
  const [loading, setLoading] = useState(!useMock)
  const [listError, setListError] = useState('')
  const [refreshKey, setRefreshKey] = useState(0)
  const [detail, setDetail] = useState(null)
  const [detailError, setDetailError] = useState(null)
  const [saving, setSaving] = useState(false)
  const mutationLock = useRef(false)

  // 真实模式只读取服务端记录，失败时不回退演示数据。
  useEffect(() => {
    if (useMock) return
    const controller = new AbortController()
    listProfiles(controller.signal).then(rows => {
      if (!controller.signal.aborted) setProfiles(rows)
    }).catch(error => {
      if (!controller.signal.aborted) setListError(errorMessage(error))
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false)
    })
    return () => controller.abort()
  }, [refreshKey])

  const searchText = keyword.trim().toLowerCase()
  const filteredProfiles = profiles.filter(item =>
    [item.name, item.site, item.account || ''].some(value => value.toLowerCase().includes(searchText))
    && (statusFilter === 'all' || item.status === statusFilter))
  const pageSize = 10
  const selectedIndex = Math.max(0, filteredProfiles.findIndex(item => item.id === selectedId))
  const profile = filteredProfiles[selectedIndex]
  const profileId = profile?.id

  // 详情独立请求；快速切换或离开页面时取消旧请求，避免显示另一项数据。
  useEffect(() => {
    if (useMock || !profileId) return
    const controller = new AbortController()
    getProfile(profileId, controller.signal).then(row => {
      if (!controller.signal.aborted) setDetail({ id: profileId, refreshKey, row })
    }).catch(error => {
      if (!controller.signal.aborted) setDetailError({ id: profileId, refreshKey, message: errorMessage(error) })
    })
    return () => controller.abort()
  }, [profileId, refreshKey])

  const displayedProfile = useMock ? profile : detail?.id === profileId && detail?.refreshKey === refreshKey ? detail.row : null
  const busy = loading || saving

  function updateDemoProfiles(next) {
    setProfiles(next)
    try {
      saveProfiles(next)
    } catch {
      notice.warning('本地存储不可用，此次修改只在当前页面有效')
    }
  }

  function refresh() {
    setLoading(true)
    setListError('')
    setDetail(null)
    setDetailError(null)
    setRefreshKey(value => value + 1)
  }

  function closeForm() {
    form.resetFields()
    setIsModalOpen(false)
    setEditingId(null)
  }

  function selectSaved(id) {
    setSelectedId(id)
    setKeyword('')
    setStatusFilter('all')
    closeForm()
  }

  async function handleSave(values) {
    if (useMock) {
      const name = values.name.trim()
      if (editingId) {
        updateDemoProfiles(profiles.map(item => item.id === editingId ? { ...item, name } : item))
        selectSaved(editingId)
      } else {
        const created = {
          id: crypto.randomUUID(), name,
          site: values.site.trim(), account: values.account.trim(),
          status: 'unknown', lastUsed: '未使用', scope: '当前项目', projects: [],
        }
        updateDemoProfiles([created, ...profiles])
        selectSaved(created.id)
      }
      return
    }

    if (mutationLock.current) return
    mutationLock.current = true
    setSaving(true)
    try {
      if (editingId) {
        const response = await renameProfile(editingId, values.name)
        setProfiles(rows => rows.map(row => row.id === editingId
          ? { ...row, name: response.name, updatedAt: response.updated_at } : row))
        selectSaved(editingId)
        notice.success('已重命名 Profile')
      } else {
        const created = await createProfile(values.name)
        setProfiles(rows => [created, ...rows])
        selectSaved(created.id)
        notice.success('已创建 Profile')
      }
      refresh()
    } catch (error) {
      notice.error(errorMessage(error))
    } finally {
      mutationLock.current = false
      setSaving(false)
    }
  }

  function handleAction(key, row) {
    if (key === 'rename') {
      setEditingId(row.id)
      form.setFieldsValue({ name: row.name })
      setIsModalOpen(true)
      return
    }

    modal.confirm({
      title: `删除「${row.name}」？`,
      content: useMock ? '仅移除此浏览器中的演示记录。'
        : '删除后从列表移除。后端支持 7 天内恢复，当前页面暂未提供恢复入口。',
      okText: '删除',
      okButtonProps: { danger: true },
      cancelText: '取消',
      async onOk() {
        if (useMock) {
          updateDemoProfiles(profiles.filter(item => item.id !== row.id))
          return
        }
        if (mutationLock.current) return
        mutationLock.current = true
        setSaving(true)
        try {
          await deleteProfile(row.id)
          setProfiles(rows => rows.filter(item => item.id !== row.id))
          notice.success('已删除 Profile')
          refresh()
        } catch (error) {
          notice.error(errorMessage(error))
          throw error
        } finally {
          mutationLock.current = false
          setSaving(false)
        }
      },
    })
  }

  // 演示认证永远只更新本地记录，不访问真实网站。
  function checkStatus() {
    const checkedAt = new Date().toLocaleString('zh-CN')
    updateDemoProfiles(profiles.map(item => item.id === profile.id ? { ...item, checkedAt } : item))
    notice.info(`模拟检查：${statusOptions.find(item => item.value === profile.status)?.label ?? '未知'}`)
  }

  function simulateLogin() {
    modal.confirm({
      title: `模拟认证「${profile.name}」`,
      content: '确认后将本地状态设为有效，不会登录真实网站。',
      okText: '模拟成功',
      cancelText: '取消',
      onOk() {
        const checkedAt = new Date().toLocaleString('zh-CN')
        updateDemoProfiles(profiles.map(item => item.id === profile.id
          ? { ...item, status: 'valid', checkedAt } : item))
        setSelectedId(profile.id)
        setStatusFilter('all')
      },
    })
  }

  const actionColumn = {
    title: '操作', key: 'actions', width: 56, align: 'center',
    render: (_, row) => (
      <Dropdown trigger={['click']} menu={{
        items: [
          { key: 'rename', label: '重命名' },
          { key: 'delete', label: '删除', danger: true },
        ],
        onClick: ({ key, domEvent }) => {
          domEvent.stopPropagation()
          handleAction(key, row)
        },
      }}>
        <Button disabled={busy || Boolean(listError)} type="text" size="small" aria-label={`${row.name}的更多操作`}
          icon={<Ellipsis size={17} />} onClick={event => event.stopPropagation()} />
      </Dropdown>
    ),
  }

  return (
    <main className="profile-page">
      {noticeHolder}
      {modalHolder}
      <section className="profile-list" aria-label="Profile 列表">
        <header className="profile-heading">
          <div className="profile-title"><h1>Profile</h1><Tag>{useMock ? '本地演示' : '真实数据'}</Tag></div>
          <Button type="primary" icon={<Plus size={18} />} disabled={busy || Boolean(listError)}
            onClick={() => setIsModalOpen(true)}>创建 Profile</Button>
        </header>
        {!useMock && (
          <>
            <Alert type="info" showIcon title="状态仅反映浏览器本地数据的粗略检查，不代表网站登录仍有效。" />
            {listError && <Alert type="error" showIcon title={listError} />}
            <Button disabled={busy} onClick={refresh}>刷新列表</Button>
          </>
        )}
        <div className="profile-filters">
          <Input prefix={<Search size={16} />} aria-label="搜索 Profile"
            placeholder={useMock ? '搜索 Profile 名称、站点或账号标识' : '搜索 Profile 名称、站点'}
            allowClear value={keyword} onChange={event => setKeyword(event.target.value)} />
          <Select aria-label="Profile 状态" options={statusOptions} value={statusFilter} onChange={setStatusFilter} />
        </div>

        <Table
          loading={loading}
          rowKey="id"
          columns={[...columns, actionColumn]}
          dataSource={filteredProfiles}
          onRow={record => ({ onClick: () => setSelectedId(record.id) })}
          rowClassName={row => row.id === profileId ? 'profile-selected' : ''}
          pagination={{
            pageSize,
            current: Math.floor(selectedIndex / pageSize) + 1,
            onChange: page => setSelectedId(filteredProfiles[(page - 1) * pageSize]?.id),
            hideOnSinglePage: true,
            showSizeChanger: false,
          }}
          locale={{ emptyText: listError ? '列表获取失败' : profiles.length ? '暂无匹配的 Profile' : '暂无 Profile' }}
          scroll={{ x: 690 }}
          size="small"
        />
      </section>

      <aside className="profile-detail" aria-label="Profile 详情">
        {displayedProfile ? (
          <>
            <p>Profile 详情</p>
            <div className="profile-heading">
              <h2>{displayedProfile.name}</h2>
              <ProfileStatus status={displayedProfile.status} />
            </div>
            <dl>
              <dt><AppWindow size={16} />站点</dt>
              <dd>{displayedProfile.site || '暂无记录'}</dd>
              {useMock && <>
                <dt><UserRound size={16} />账号</dt>
                <dd>{displayedProfile.account}</dd>
                <dt><ShieldCheck size={16} />最近验证</dt>
                <dd>{displayedProfile.checkedAt || '未验证'}</dd>
              </>}
              <dt><Layers size={16} />项目范围</dt>
              <dd>{displayedProfile.scope || '未指定'}</dd>
              {!useMock && <>
                <dt>Profile ID</dt><dd>{displayedProfile.id}</dd>
                <dt>创建时间</dt><dd>{formatTime(displayedProfile.createdAt)}</dd>
                <dt>更新时间</dt><dd>{formatTime(displayedProfile.updatedAt)}</dd>
                <dt>最近使用</dt><dd>{formatTime(displayedProfile.lastUsed)}</dd>
              </>}
            </dl>
            {useMock ? <>
              <div className="profile-projects">
                {displayedProfile.projects.map(project => <span key={project}>{project}</span>)}
              </div>
              <div className="profile-actions">
                <Button onClick={checkStatus}>模拟检查</Button>
                <Button type="primary" onClick={simulateLogin}>
                  {profile.status === 'unknown' ? '模拟首次认证' : '模拟重新认证'}
                </Button>
              </div>
            </> : <p>当前仅支持 Profile 基本管理，认证和登录状态检查接口待接入。</p>}
          </>
        ) : profileId && !useMock ? (
          detailError?.id === profileId && detailError?.refreshKey === refreshKey ? <Alert type="error" title={detailError.message} /> : <Spin />
        ) : <Empty description="暂无匹配的 Profile" />}
      </aside>

      <Modal
        title={editingId ? '重命名 Profile' : '创建 Profile'}
        forceRender
        open={isModalOpen}
        confirmLoading={saving}
        onCancel={() => { if (!saving) closeForm() }}
        onOk={() => { if (!saving) form.submit() }}
        okText={editingId ? '保存' : '创建'}
        cancelText="取消"
      >
        <Form form={form} layout="vertical" onFinish={handleSave}>
          <Form.Item label="Profile 名称" name="name" rules={[
            { required: true, whitespace: true, message: '请输入 Profile 名称' },
            { validator: (_, value) => !value || (Array.from(value).length <= 40 && (useMock || value === value.trim()))
              ? Promise.resolve() : Promise.reject(new Error('名称最多40个字符，真实名称首尾不能有空格')) },
          ]}>
            <Input placeholder="请输入 Profile 名称" />
          </Form.Item>
          {useMock && !editingId && <>
            <Form.Item label="站点地址" name="site" rules={[
              { required: true, message: '请输入站点地址' },
              { validator(_, value) {
                if (!value) return Promise.resolve()
                try {
                  const url = new URL(value)
                  if (['http:', 'https:'].includes(url.protocol) && !url.username && !url.password) return Promise.resolve()
                } catch {
                  // 不完整的网址统一显示下方提示。
                }
                return Promise.reject(new Error('请输入不含账号密码的 HTTP 或 HTTPS 地址'))
              } },
            ]}>
              <Input placeholder="https://example.com" />
            </Form.Item>
            <Form.Item label="账号标识" name="account" rules={[
              { required: true, whitespace: true, message: '请输入账号标识' },
            ]}>
              <Input placeholder="请输入测试账号标识，请勿填写密码" />
            </Form.Item>
          </>}
        </Form>
      </Modal>
    </main>
  )
}
