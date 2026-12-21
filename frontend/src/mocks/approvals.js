// 产品方案图 9 的展示样例，字段不代表后端接口约定。
export const approvalMessages = [
  { id: 'draft', time: '14:27', text: '我已打开供应商申请表，正在填写基本信息、联系方式和业务信息。' },
  { id: 'review', time: '14:29', text: '申请表已填好，尚未提交。请核对下方的供应商信息。' },
]

export const approvalFields = [
  { label: '供应商名称', value: '云拓科技有限公司' },
  { label: '统一社会信用代码', value: '91310115MA1K3C8P9X' },
  { label: '主营业务', value: '企业软件与云服务' },
  { label: '合作品类', value: 'IT 设备、软件服务' },
]

export const approvalSteps = [
  { title: '打开供应商申请页面', time: '14:25', detail: '已打开供应商申请表。' },
  { title: '填写申请信息', time: '14:27', detail: '已填写基本信息、联系方式和业务信息。' },
  { title: '等待人工确认', time: '14:29', detail: '已暂停在提交前，等待核对申请内容。' },
  { title: '提交申请并获取结果' },
]
