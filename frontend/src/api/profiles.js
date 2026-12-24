import http from './http.js'

const path = '/v1/profiles'

const profilePath = id => {
  if (typeof id !== 'string' || !id.trim()) {
    throw new Error('缺少真实 Profile 编号')
  }
  return path + '/' + encodeURIComponent(id)
}

// 统一校验、转换后端字段，视图只展示服务端实际返回的数据。
function toProfile(data) {
  if (!data?.profile_id || typeof data.name !== 'string' ||
      !['valid', 'expired', 'unknown'].includes(data.status)) {
    throw new Error('Profile 响应格式不正确')
  }
  return {
    id: data.profile_id,
    name: data.name,
    site: data.sites?.join('、') || '',
    status: data.status,
    scope: data.project_id || '',
    lastUsed: data.last_used_at || '',
    createdAt: data.created_at,
    updatedAt: data.updated_at,
  }
}

export async function listProfiles(signal) {
  const { data } = await http.get(path, { signal })
  if (!Array.isArray(data?.profiles)) throw new Error('Profile 列表响应格式不正确')
  return data.profiles.map(toProfile)
}

export async function createProfile(name) {
  const { data, status } = await http.post(path, { name })
  if (status !== 201) throw new Error('Profile 创建未获确认')
  return toProfile(data)
}

export async function getProfile(profileId, signal) {
  const { data } = await http.get(profilePath(profileId), { signal })
  if (data?.profile_id !== profileId) throw new Error('Profile 详情编号不匹配')
  return toProfile(data)
}
// 不接入本地演示列表：调用方须传后端提供的 profile_id，不能传演示 ID。
export async function renameProfile(profileId, name) {
  const { data } = await http.patch(profilePath(profileId), { name })
  if (data?.profile_id !== profileId || data?.renamed !== true ||
      typeof data?.name !== 'string' || typeof data?.updated_at !== 'string') {
    throw new Error('Profile 改名响应未获确认')
  }
  return data
}

export async function deleteProfile(profileId) {
  const { data } = await http.delete(profilePath(profileId))
  if (data?.profile_id !== profileId || data?.deleted !== true ||
      typeof data?.deleted_at !== 'string' || typeof data?.restorable_until !== 'string') {
    throw new Error('Profile 删除响应未获确认')
  }
  return data
}
