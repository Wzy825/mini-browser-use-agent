import { useState } from 'react'
import { Button, Input, Select, Table, Empty, Modal, Form, Dropdown, message, Tag } from 'antd'
import { AppWindow, Ellipsis, Layers, Plus, Search, ShieldCheck, UserRound } from 'lucide-react'
import { loadProfiles, saveProfiles } from '../mocks/Profiles'
import './ProfilePage.css'

const statusOptions = [
  { value: 'all', label: '全部状态' },
  { value: 'valid', label: '有效' },
  { value: 'expired', label: '需重新认证' },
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
  { title: '站点', dataIndex: 'site', ellipsis: true },
  { title: '账号标识', dataIndex: 'account', ellipsis: true },
  { title: '状态', dataIndex: 'status', width: 114, render: status => <ProfileStatus status={status} /> },
  { title: '最近使用', dataIndex: 'lastUsed', width: 104 },
  { title: '使用范围', dataIndex: 'scope', width: 80 },
]

export default function ProfilePage() {
  const [profiles, setProfiles] = useState(loadProfiles)
  const [notice, noticeHolder] = message.useMessage()
  const [modal, modalHolder] = Modal.useModal()
  //搜索框输入的关键词
  const [keyword, setKeyword] = useState('')
  //当前选中的登录状态，默认展示全部
  const [statusFilter, setStatusFilter] = useState('all')
  // 只记录选中的编号，详情从最新列表中读取。
  const [selectedId, setSelectedId] = useState(profiles[0]?.id)
  //控制创建Profile 弹窗是否显示
  const [isModalOpen, setIsModalOpen] = useState(false)
  const [editingId, setEditingId] = useState(null)
  //创建表单实例，用于控制表单提交，校验和重置
  const [form] = Form.useForm()
  //实现筛选逻辑
  const searchText = keyword.trim().toLowerCase()
  const filteredProfiles = profiles.filter((item) => {
    const matchKeyword = 
      item.name.toLowerCase().includes(searchText) ||
      item.site.toLowerCase().includes(searchText) ||
      item.account.toLowerCase().includes(searchText)
    const matchStatus = statusFilter === 'all' || item.status === statusFilter
    return matchKeyword && matchStatus
  })
  // 选中项被过滤或删除后回到第一条，页码始终跟随选中项。
  const pageSize = 10
  const selectedIndex = Math.max(0, filteredProfiles.findIndex(item => item.id === selectedId))
  const profile = filteredProfiles[selectedIndex]

  function updateProfiles(next) {
    setProfiles(next)
    try {
      saveProfiles(next)
    } catch {
      notice.warning('本地存储不可用，此次修改只在当前页面有效')
    }
  }

  function closeForm() {
    form.resetFields()
    setIsModalOpen(false)
    setEditingId(null)
  }

  // 新建和改名共用弹窗，改名时只更新名称。
  function handleSave(values) {
    const name = values.name.trim()
    if (editingId) {
      updateProfiles(profiles.map(item => item.id === editingId ? { ...item, name } : item))
      setSelectedId(editingId)
    } else {
      const created = {
        id: crypto.randomUUID(),
        name,
        site: values.site.trim(),
        account: values.account.trim(),
        status: 'unknown',
        lastUsed: '未使用',
        scope: '当前项目',
        projects: [],
      }
      updateProfiles([created, ...profiles])
      setSelectedId(created.id)
      setStatusFilter('all')
    }
    // 避免新名称被原搜索条件隐藏。
    setKeyword('')
    closeForm()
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
      content: '仅移除此浏览器中的演示记录。',
      okText: '删除',
      okButtonProps: { danger: true },
      cancelText: '取消',
      onOk() {
        updateProfiles(profiles.filter(item => item.id !== row.id))
      },
    })
  }

  // 认证接口未接入，演示操作只更新本地状态。
  function checkStatus() {
    const checkedAt = new Date().toLocaleString('zh-CN')
    updateProfiles(profiles.map(item => item.id === profile.id ? { ...item, checkedAt } : item))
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
        updateProfiles(profiles.map(item => item.id === profile.id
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
        <Button type="text" size="small" aria-label={`${row.name}的更多操作`}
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
          <div className="profile-title"><h1>Profile</h1><Tag>本地演示</Tag></div>
          <Button 
            type="primary" 
            icon={<Plus size={18} />} 
            onClick={() => setIsModalOpen(true)}
          >
              创建 Profile
          </Button>
        </header>

        {/* 搜索关键词和状态筛选 */}
        <div className="profile-filters">
          <Input 
            prefix={<Search size={16} />} 
            aria-label="搜索 Profile"
            placeholder="搜索 Profile 名称、站点或账号标识" 
            allowClear 

            //输入框显示的内容由React状态控制
            value={keyword}
            //每次输入时更新关键字
            onChange={(event) => setKeyword(event.target.value)}
          />
          <Select 
            aria-label="登录状态" 
            options={statusOptions}

            //当前选中的状态
            value={statusFilter}
            //切换选项更新状态
            onChange={(value) => setStatusFilter(value)}
          />
        </div>

        <Table
          rowKey="id"
          columns={[...columns, actionColumn]}
          dataSource={filteredProfiles}

          onRow = {(record) => ({
            onClick: () => setSelectedId(record.id),
          })}
          rowClassName = {(row) =>
            row.id === profile?.id ? 'profile-selected' : ''
          }

          pagination={{
            pageSize,
            current: Math.floor(selectedIndex / pageSize) + 1,
            onChange: page => setSelectedId(filteredProfiles[(page - 1) * pageSize]?.id),
            hideOnSinglePage: true,
            showSizeChanger: false,
          }}
          locale={{ emptyText: profiles.length ? '暂无匹配的 Profile' : '暂无 Profile' }}
          scroll={{ x: 690 }}
          size="small"
        />
      </section>

      <aside className="profile-detail" aria-label="Profile 详情">
          {profile ? (
            <>
              <p>Profile 详情</p>
              <div className="profile-heading">
                <h2>{profile.name}</h2>
                <ProfileStatus status={profile.status} />
              </div>
              <dl>
                <dt><AppWindow size={16} />站点</dt>
                <dd>{profile.site}</dd>
                <dt><UserRound size={16} />账号</dt>
                <dd>{profile.account}</dd>
                <dt><ShieldCheck size={16} />最近验证</dt>
                <dd>{profile.checkedAt || '未验证'}</dd>
                <dt><Layers size={16} />项目范围</dt>
                <dd>{profile.scope}</dd>
              </dl>
              <div className="profile-projects">
                {profile.projects.map(project => <span key={project}>{project}</span>)}
              </div>
              <div className="profile-actions">
                <Button onClick={checkStatus}>模拟检查</Button>
                <Button type="primary" onClick={simulateLogin}>
                  {profile.status === 'unknown' ? '模拟首次认证' : '模拟重新认证'}
                </Button>
              </div>
            </>
          ) : (
              <Empty description = "暂无匹配的Profile" />
            )}
      </aside>

      {/*创建Profile弹窗 */}
      <Modal
        title={editingId ? '重命名 Profile' : '创建 Profile'}
        forceRender
        open = {isModalOpen}
        onCancel={closeForm}
        onOk={() => form.submit()}
        okText={editingId ? '保存' : '创建'}
        cancelText = "取消"
      >
        <Form
          form={form}
          layout="vertical"
          onFinish={handleSave}
        >
          {/* Profile 名称 */}
          <Form.Item
            label="Profile 名称"
            name="name"
            rules={[
              { required: true, whitespace: true, message: '请输入 Profile 名称' },
              { max: 40, message: '名称不能超过40个字符' }
            ]}
          >
            <Input placeholder="请输入 Profile 名称" />
          </Form.Item>

          {!editingId && <>
          {/* 仅接收普通站点地址，避免保存网址中的账号密码。 */}
          <Form.Item
            label="站点地址"
            name="site"
            rules={[
              { required: true, message: '请输入站点地址' },
              {
                validator(_, value) {
                  if (!value) return Promise.resolve()
                  try {
                    const url = new URL(value)
                    if (['http:', 'https:'].includes(url.protocol) && !url.username && !url.password) {
                      return Promise.resolve()
                    }
                  } catch {
                    // 不完整的网址统一显示下方提示。
                  }
                  return Promise.reject(new Error('请输入不含账号密码的 HTTP 或 HTTPS 地址'))
                },
              }
            ]}
          >
            <Input placeholder="https://example.com" />
          </Form.Item>

          {/* 账号标识 */}
          <Form.Item
            label="账号标识"
            name="account"
            rules={[
              { required: true, whitespace: true, message: '请输入账号标识' }
            ]}
          >
            <Input placeholder="请输入测试账号标识，请勿填写密码" />
          </Form.Item>
          </>}
        </Form>
      </Modal>
    </main>
  )
}
