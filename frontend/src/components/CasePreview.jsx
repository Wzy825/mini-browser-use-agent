// 固定比例的静态示意图，不发起外部网页请求。
function SiteContent({ id }) {
  if (id === 'compare') {
    return <>
      <text x="20" y="45">智能生活</text>
      <text x="112" y="45" fontSize="9">首页　选购指南　产品对比　排行榜</text>
      <text x="24" y="83" fontSize="17">降噪耳机 产品对比</text>
      {['#252526', '#c5bfb6', '#151515'].map((color, i) => (
        <g key={color} transform={`translate(${62 + i * 116} 134)`}>
          <rect x="-50" y="-35" width="100" height="68" rx="6" fill="#efeeec" />
          <path d="M-20 9V-3a20 20 0 0 1 40 0V9" stroke={color} strokeWidth="6" fill="none" />
          {[-1, 1].map(side => (
            <g key={side} transform={`translate(${side * 18} 13) rotate(24)`}>
              <rect x="-9" y="-14" width="18" height="28" rx="8" fill={color} />
              <ellipse cx="3" rx="6" ry="11" fill="#fff" opacity=".18" />
            </g>
          ))}
        </g>
      ))}
    </>
  }

  if (id === 'login') {
    return <>
      <text x="18" y="48" fontSize="16">企业数据平台</text>
      {[38, 22, 57, 45, 74].map((h, i) => (
        <rect key={h} x={25 + i * 24} y={144 - h} width="15" height={h} fill="#e4e3e1" />
      ))}
      <rect x="173" y="32" width="166" height="133" rx="6" fill="#fff" stroke="#ebe8e4" />
      <text x="188" y="55">登录</text>
      {['用户名', '密码', '登录'].map((label, i) => (
        <g key={label} transform={`translate(188 ${64 + i * 32})`}>
          <rect width="136" height="24" rx="4" fill={i === 2 ? '#ca4900' : '#fafafa'} stroke="#eee" />
          <text x={i === 2 ? 55 : 10} y="16" fontSize="11" fill={i === 2 ? 'white' : '#888'}>{label}</text>
        </g>
      ))}
    </>
  }

  if (id === 'search') {
    return <>
      <rect x="60" y="31" width="240" height="26" rx="13" fill="white" stroke="#ccc" />
      <text x="77" y="48">行业动态</text>
      <path d="M281 44a5 5 0 1 1 0-.1m-1 4 4 4" fill="none" stroke="#333" strokeWidth="2" />
      <text x="28" y="80" fill="#c54a0a">全部</text>
      <text x="82" y="80">资讯　　 报告　　 文章</text>
      <path d="M26 87h31" stroke="#cf4b08" strokeWidth="3" />
      {[96, 137].map(y => (
        <g key={y} transform={`translate(28 ${y})`}>
          <rect width="34" height="32" rx="4" fill="#ddd" />
          <path d="M46 3h204M46 14h247M46 25h120" stroke="#d5d4d3" strokeWidth="5" strokeLinecap="round" />
        </g>
      ))}
    </>
  }

  if (id === 'form') {
    return <>
      <text x="30" y="52" fontSize="16">申请与审批</text>
      {['申请类型', '金额（元）', '事由'].map((label, i) => (
        <g key={label} transform={`translate(30 ${62 + i * 27})`}>
          <text y="15" fontSize="11">{label}</text>
          <rect x="94" width="202" height="22" rx="4" stroke="#ccc" fill="white" />
          <text x="104" y="15" fontSize="11">{['费用报销', '3,200', '参加行业会议'][i]}</text>
        </g>
      ))}
      <text x="162" y="159" fontSize="11">保存草稿</text>
      <rect x="237" y="143" width="89" height="24" rx="4" fill="#ca4900" />
      <text x="260" y="159" fontSize="11" fill="white">提交审批</text>
    </>
  }

  const testing = id === 'test'
  const rows = testing ? ['首页访问', '核心功能流程', '关键页面展示'] : ['站点 A', '站点 B', '站点 C']
  return <>
    <text x="24" y="53" fontSize="16">{testing ? '产品回归测试' : '站点列表'}</text>
    {rows.map((label, i) => {
      const failed = !testing && i === 2
      const color = failed ? '#d96c0f' : '#37811d'
      return (
        <g key={label} transform={`translate(24 ${64 + i * 34})`}>
          <path d="M0 0H312" stroke="#e5e3df" />
          <text x={testing ? 30 : 6} y="22">{label}</text>
          <circle cx={testing ? 10 : 111} cy="17" r="7" fill={color} />
          <text x={testing ? 5 : 106} y="21" fill="white">{failed ? '！' : '✓'}</text>
          {testing && <rect x="248" y="7" width="60" height="21" rx="10" fill="#e4f2db" />}
          <text x={testing ? 265 : 128} y="22" fill={color}>{testing ? '通过' : failed ? '存在异常' : '页面正常'}</text>
        </g>
      )
    })}
  </>
}

export default function CasePreview({ id }) {
  return (
    <svg className="case-preview" viewBox="0 0 360 176" aria-hidden="true" fill="#292826" fontSize="12" fontWeight="600">
      <rect width="360" height="21" fill="#eeece9" />
      <path d="M11 10h.1M20 10h.1M29 10h.1" stroke="#938f89" strokeWidth="5" strokeLinecap="round" />
      <rect x="54" y="5" width="280" height="11" rx="6" fill="#fcfbfa" stroke="#dedbd8" />
      <SiteContent id={id} />
    </svg>
  )
}
