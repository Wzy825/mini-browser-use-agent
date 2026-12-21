// 仅用于预览布局。账号、项目范围、验证时间等展示字段尚未约定。
const samples = [
  { id: 'demo-1', name: '电商测试号', site: '智能生活', account: 'test_user_01', status: 'valid', lastUsed: '今天 14:26', scope: '2 个项目' },
  { id: 'demo-2', name: '评测平台账号', site: '评测中心', account: 'eval_user', status: 'expired', lastUsed: '昨天 10:12', scope: '1 个项目' },
  { id: 'demo-3', name: '内容平台测试', site: '内容社区', account: 'content_tester', status: 'unknown', lastUsed: '今天 13:07', scope: '3 个项目' },
  { id: 'demo-4', name: '商品比价账号', site: '商品比价', account: 'price_bot', status: 'valid', lastUsed: '今天 09:48', scope: '2 个项目' },
  { id: 'demo-5', name: '出行预订账号', site: '出行服务', account: 'travel_test', status: 'valid', lastUsed: '昨天 16:20', scope: '1 个项目' },
  { id: 'demo-6', name: '学习平台账号', site: '在线教育', account: 'edu_user', status: 'expired', lastUsed: '前天 11:05', scope: '2 个项目' },
  { id: 'demo-7', name: '资讯平台账号', site: '资讯阅读', account: 'news_tester', status: 'valid', lastUsed: '今天 08:31', scope: '1 个项目' },
  { id: 'demo-8', name: '办公协同账号', site: '办公协同', account: 'office_bot', status: 'unknown', lastUsed: '今天 14:10', scope: '2 个项目' },
]

// 只保存演示数据，不保存浏览器登录凭证。
const storageKey = 'mini-browser.profile-demo.v1'
const projects = [
  ['商品价格对比', '选购助手'], ['评测中心'], ['内容检查', '发布审核', '素材整理'],
  ['商品价格对比', '价格监控'], ['出行助手'], ['课程管理', '学习记录'],
  ['资讯汇总'], ['办公审批', '报表下载'],
]

export function loadProfiles() {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey))
    if (Array.isArray(saved) && saved.every(item =>
      item && ['id', 'name', 'site', 'account'].every(key => typeof item[key] === 'string')
      && Array.isArray(item.projects)
    )) return saved
  } catch {
    // 浏览器禁用本地存储时仍可加载样例。
  }

  return samples.map((item, index) => ({
    ...item,
    projects: projects[index],
    checkedAt: item.status === 'unknown' ? null : item.lastUsed,
  }))
}

export function saveProfiles(items) {
  localStorage.setItem(storageKey, JSON.stringify(items))
}
