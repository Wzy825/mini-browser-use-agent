// URL 留空时交由 Agent 决定，非空则必须是完整的 HTTP(S) 地址。
export function buildCreateRunRequest({
  goal, startUrl = '', expectedTitle = '', profileId = '', confirmSensitive = false,
}) {
  goal = goal?.trim()
  startUrl = startUrl?.trim() || ''
  expectedTitle = expectedTitle?.trim() || ''
  profileId = profileId?.trim() || ''
  if (!goal) throw new Error('请填写任务目标')
  if (startUrl) {
    let url
    try { url = new URL(startUrl) } catch { /* 统一错误提示 */ }
    if (!/^https?:\/\//.test(startUrl) || /\s/.test(startUrl) || !url?.hostname) {
      throw new Error('请输入完整的 HTTP 或 HTTPS 地址')
    }
  }
  return {
    goal,
    ...(startUrl ? { startUrl } : {}),
    ...(expectedTitle ? { expectedTitle } : {}),
    ...(profileId ? { profileId } : {}),
    confirmSensitive: confirmSensitive === true,
  }
}
