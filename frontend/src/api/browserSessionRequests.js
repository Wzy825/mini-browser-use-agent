// Profile ID 是创建请求的一部分：网址相同但 Profile 不同必须使用新幂等键。
export function getBrowserRequest(previous, url, profileId, makeId = () => crypto.randomUUID()) {
  const selected = profileId || ''
  if (previous?.url === url && previous?.profileId === selected) return previous
  return { url, profileId: selected, requestId: makeId() }
}

export function browserCreateBody({ requestId, url, profileId }) {
  return {
    client_request_id: requestId,
    project_id: 'local',
    start_url: url,
    timeout_minutes: 10,
    ...(profileId ? { profile_id: profileId } : {}),
  }
}

export function browserStopResult(id, data) {
  if (data?.session_id !== id || data?.status !== 'stopped') throw new Error('未确认会话已停止')
  return {
    sessionId: id,
    profileSaved: typeof data.profile_saved === 'boolean' ? data.profile_saved : undefined,
    closedAt: data.closed_at,
  }
}
