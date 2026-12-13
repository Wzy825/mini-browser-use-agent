// 仅用于本地列表和详情演示，姓名、耗时和工作流均为虚构数据。
export const sampleRuns = [
  {
    runId: 'demo_price', title: '对比三家网站的降噪耳机价格',
    goal: '搜索降噪耳机，对比价格、配置和用户评价。',
    status: 'running', workflowName: '商品比价', creatorName: '张晨', durationText: '02:37',
  },
  {
    runId: 'demo_news', title: '汇总本周新能源汽车行业要闻',
    goal: '整理本周新车发布与行业政策，生成摘要。',
    status: 'paused', workflowName: '行业研究', creatorName: '李明', durationText: '08:21',
  },
  {
    runId: 'demo_rail', title: '查询北京至上海的高铁票',
    goal: '筛选上午出发的班次，按行程时长排序。',
    status: 'succeeded', workflowName: '出行预订', creatorName: '王倩', durationText: '03:46',
  },
  {
    runId: 'demo_review', title: '收集手机用户评价',
    goal: '汇总近期评价，提取用户提到的优缺点。',
    status: 'succeeded', workflowName: '商品调研', creatorName: '张晨', durationText: '07:29',
  },
  {
    runId: 'demo_weather', title: '导出北京未来七天天气',
    goal: '按日期整理气温、降水概率和风力。',
    status: 'pending', workflowName: '信息查询', creatorName: '李明', durationText: '—',
  },
  {
    runId: 'demo_flight', title: '查询航班并记录价格',
    goal: '比较直飞航班的票价、起降时间和行李额度。',
    status: 'failed', workflowName: '出行预订', creatorName: '刘洋', durationText: '00:30',
  },
  {
    runId: 'demo_cloud', title: '整理云厂商的产品定价',
    goal: '对比相同配置下的月付价格和流量费用。',
    status: 'succeeded', workflowName: '价格对比', creatorName: '王倩', durationText: '06:18',
  },
  {
    runId: 'demo_monitor', title: '监控耳机价格变化',
    goal: '记录每日价格，标出低于预算的商品。',
    status: 'running', workflowName: '价格监控', creatorName: '张晨', durationText: '12:04',
  },
  {
    runId: 'demo_hotel', title: '筛选地铁站附近的酒店',
    goal: '按距离和评分筛选可免费取消的房间。',
    status: 'paused', workflowName: '出行预订', creatorName: '刘洋', durationText: '04:15',
  },
  {
    runId: 'demo_events', title: '整理周末展览清单',
    goal: '提取展览地点、开放时间和预约方式。',
    status: 'succeeded', workflowName: '信息查询', creatorName: '李明', durationText: '01:56',
  },
  {
    runId: 'demo_sales', title: '读取销售概览标题',
    goal: '在测试页点击查看详情，读取页面标题。',
    status: 'succeeded', workflowName: '页面测试', creatorName: '王倩', durationText: '00:12',
  },
].map(run => ({
  ...run,
  startUrl: 'https://example.test/' + run.runId,
  steps: [],
  session: ['pending', 'failed'].includes(run.status)
    ? null
    : { sessionId: 'session_' + run.runId, status: 'ready' },
  error: run.status === 'failed'
    ? { code: 'BROWSER_START_TIMEOUT', message: '浏览器启动超时，请稍后重试。' }
    : null,
}))
