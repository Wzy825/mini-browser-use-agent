// 仅允许 Go 产物路由中的单个文件，保留服务端登记的转义形式。
function assetPath(runId, kind, ref) {
  if (typeof ref !== 'string') return null
  const match = /^\/api\/runs\/([\w-]+)\/artifacts\/(downloads|recordings)\/([\w-]+)\/([^/?#\\]+)$/.exec(ref)
  if (!match || match[1] !== runId || match[2] !== kind) return null
  return { session: match[3], file: match[4] }
}

export function downloadUrl(runId, row) {
  if (row?.kind !== 'download' || row.run_id !== runId) return null
  const path = assetPath(runId, 'downloads', row.source_ref)
  if (!path || path.session !== row.session_id) return null
  try {
    const name = decodeURIComponent(path.file)
    if (name.startsWith('.') || /[/\\\p{Cc}]/u.test(name)) return null
    return row.source_ref
  } catch {
    return null
  }
}

export function recordingUrl(runId, ref) {
  const path = assetPath(runId, 'recordings', ref)
  return path && /^[\w-][\w.-]*\.(gif|mp4)$/i.test(path.file) ? ref : null
}

// GIF 各帧的显示时长可能不同。只保留命中帧，由绘制方负责释放。
export async function gifFrameAt(decoder, offsetMs, signal) {
  const { frameCount } = decoder.tracks.selectedTrack
  let endUs = 0
  for (let frameIndex = 0; frameIndex < frameCount; frameIndex++) {
    signal.throwIfAborted()
    const { image } = await decoder.decode({ frameIndex })
    endUs += image.duration
    if (offsetMs * 1000 < endUs || offsetMs === 0) return image
    image.close()
  }
  return null
}
