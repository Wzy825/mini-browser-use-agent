// 与 a238669 的 allowsControl 一致；任务状态与浏览器连接租约分别判断。
export function isWaitingRun(run) {
  return run?.status === 'blocked' && ['human', 'approval'].includes(run.waitReason)
}

export function isTerminalRun(run) {
  return ['succeeded', 'failed', 'canceled'].includes(run?.status) ||
    (run?.status === 'blocked' && !isWaitingRun(run))
}

export function allowsRunAction(run, action) {
  if (!run || run.pendingAction || isTerminalRun(run)) return false
  const { status, waitReason } = run
  switch (action) {
    case 'pause': return status === 'running'
    case 'resume': return status === 'paused' && !waitReason
    case 'stop': return ['pending', 'running', 'paused'].includes(status) || isWaitingRun(run)
    case 'takeover': return status === 'running' ||
      (status === 'paused' && !waitReason) ||
      (status === 'blocked' && waitReason === 'human')
    case 'release': return status === 'paused' && waitReason === 'takeover'
    default: return false
  }
}

function matchesReadySession(run, sessionId) {
  return Boolean(sessionId && run?.session?.sessionId === sessionId && run.session.status === 'ready')
}

export function isTakeoverConfirmed(run, sessionId) {
  return Boolean(matchesReadySession(run, sessionId) &&
    run.status === 'paused' && run.waitReason === 'takeover' && run.controlOwner === 'human' &&
    run.canControl === true && !run.pendingAction)
}

const busyPhases = ['taking', 'releasing', 'pausing', 'resuming', 'stopping']

// 只派生本次渲染的权限。任务暂停可跨刷新保留，租约只能属于当前连接。
export function getControlPermissions({ run, channel, enabled, stale, phase }) {
  const confirmed = isTakeoverConfirmed(run, run?.session?.sessionId)
  const localBusy = busyPhases.includes(phase)
  const busy = localBusy || Boolean(run?.pendingAction)
  const idle = !stale && !busy
  const ready = Boolean(enabled && idle && channel?.available &&
    matchesReadySession(run, channel.sessionId))
  const canRelease = ready && confirmed && Boolean(channel.held)
  const canResume = ready && confirmed && !channel.held

  return {
    confirmed, localBusy, busy, canRelease, canResume,
    controlling: canRelease && phase === 'held',
    canTake: canResume || (ready && !channel.held && allowsRunAction(run, 'takeover')),
    canPause: idle && !channel?.held && allowsRunAction(run, 'pause'),
    canResumeOrdinary: idle && !channel?.held && allowsRunAction(run, 'resume'),
    canStop: idle && allowsRunAction(run, 'stop'),
  }
}

export function isActionConfirmed(run, action) {
  if (action === 'stop') return run?.status === 'canceled'
  if (run?.pendingAction) return false
  if (action === 'pause') return run?.status === 'paused' && !run.waitReason
  if (action === 'resume' || action === 'release') return run?.status === 'running' && !run.waitReason
  return false
}

const delay = ms => new Promise(resolve => setTimeout(resolve, ms))

// 202 表示异步受理，不能直接切换任务状态。只接受相同 run 的详情；
// 旧请求的 controlError 不影响当前操作。
export async function waitForRunControl({
  read, runId, requestId, accepts, check, timeoutMessage, attempts = 15, sleep = () => delay(1000),
}) {
  for (let i = 0; i < attempts; i++) {
    check()
    const value = await read()
    check()
    if (value?.runId !== runId) throw new Error('任务编号不匹配，请重新打开任务详情')
    if (requestId && value.controlError?.requestId === requestId) {
      throw new Error(value.controlError.reason || 'Agent 未能执行该操作，请查看任务状态')
    }
    if (accepts(value)) return value
    if (isTerminalRun(value)) throw new Error('任务已结束，请查看最终状态')
    if (i + 1 < attempts) await sleep()
  }
  throw new Error(timeoutMessage)
}
