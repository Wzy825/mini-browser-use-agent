import { useCallback, useEffect, useRef, useState } from 'react'
import http from '../api/http'
import { takeControl, returnControl } from '../api/controlChannel'
import { useSubmitRunActionMutation } from '../api/runsApi'
import { allowsRunAction, isActionConfirmed, isTakeoverConfirmed, waitForRunControl } from '../constants/runControl'

const delay = ms => new Promise(resolve => setTimeout(resolve, ms))
const busyPhases = ['taking', 'releasing', 'pausing', 'resuming', 'stopping']

// 每个标签页使用独立联调标识，不作为身份认证依据。
function controlUserId() {
  const key = 'mini-browser-use-agent:control-user'
  let id = sessionStorage.getItem(key)
  if (!id) {
    id = crypto.randomUUID()
    sessionStorage.setItem(key, id)
  }
  return id
}

export default function useTakeover({ runId, run, refetch, enabled, stale }) {
  const [submitAction] = useSubmitRunActionMutation()
  const [channel, setChannelState] = useState(null)
  const channelRef = useRef(null)
  const setChannel = useCallback(next => {
    channelRef.current = next
    setChannelState(next)
  }, [])
  const scope = runId
  const [errorEntry, setErrorEntry] = useState(null)
  const [phaseEntry, setPhaseEntry] = useState(null)
  const phase = phaseEntry?.scope === scope ? phaseEntry.value : 'idle'
  const setControlError = useCallback(value => setErrorEntry({ scope, value }), [scope])
  const setPhase = value => setPhaseEntry({ scope, value })
  const operation = useRef(null)
  // 路由切换、卸载时取消后续操作；不在断线或卸载时自动恢复 Agent。
  useEffect(() => () => { operation.current = null }, [scope])

  const sessionId = run?.session?.sessionId
  const ready = enabled && !stale && channel?.available && channel.sessionId === sessionId &&
    run?.session?.status === 'ready'
  const confirmed = isTakeoverConfirmed(run, sessionId)
  const held = Boolean(ready && channel?.held && confirmed)
  const localBusy = busyPhases.includes(phase)
  const busy = localBusy || Boolean(run?.pendingAction)
  const controlling = held && phase === 'held' && !busy
  const idle = !stale && !busy
  const canTake = Boolean(ready && idle && !channel?.held &&
    (allowsRunAction(run, 'takeover') || confirmed))
  const canRelease = Boolean(held && idle)
  // 断线后重新连接仅观看；显式请求才可以再次申请租约或在确认已归还后恢复。
  const canResume = Boolean(ready && confirmed && !channel?.held && idle)
  const canPause = idle && !channel?.held && allowsRunAction(run, 'pause')
  const canResumeOrdinary = idle && !channel?.held && allowsRunAction(run, 'resume')
  const canStop = idle && allowsRunAction(run, 'stop')

  const controlError = errorEntry?.scope === scope && errorEntry.value
    ? errorEntry.value : !busy && run?.controlError?.reason || ''

  async function transact(nextPhase, fn, failedPhase = 'idle') {
    if (operation.current) return
    const token = {}
    operation.current = token
    setPhase(nextPhase)
    setControlError('')
    const check = () => { if (operation.current !== token) throw new Error('操作已取消') }
    try { await fn(check) }
    catch (error) {
      if (operation.current === token) {
        setPhase(failedPhase)
        setControlError(error?.message || '操作未确认，请查看最新状态后重试')
      }
    } finally { if (operation.current === token) operation.current = null }
  }

  const readRun = () => refetch().unwrap()
  const waitRun = (accepts, requestId, check, timeoutMessage) => waitForRunControl({
    read: readRun, runId, requestId, accepts, check, timeoutMessage,
  })
  const submit = (action) => submitAction({ runId, action }).unwrap()

  function connectionGuard(check, current) {
    return () => {
      check()
      if (channelRef.current !== current || !current?.available) {
        throw new Error('预览连接已变化，请重新连接并确认任务状态')
      }
    }
  }

  async function take() {
    if (!canTake) return
    const current = channel
    await transact('taking', async check => {
      const verify = connectionGuard(check, current)
      let receipt
      await takeControl({
        // 已确认处于 takeover 等待状态时，直接重新申请新连接的租约，
        // 不再发送一个必然冲突的 HTTP takeover。
        pause: async () => {
          verify()
          if (!confirmed) receipt = await submit('takeover')
        },
        confirmPaused: () => waitRun(
          next => isTakeoverConfirmed(next, current.sessionId),
          receipt?.requestId, verify, '任务尚未确认接管暂停，请查看最新状态后重试',
        ),
        channel: current, userId: controlUserId(), check: verify,
      })
      setPhase('held')
    })
  }

  async function confirmReleased(current, check) {
    for (let i = 0; i < 12; i++) {
      check()
      const { data } = await http.get('/v1/sessions/' + encodeURIComponent(current.sessionId))
      check()
      if (data?.session_id === current.sessionId && data?.status === 'running' && data?.holder === 'agent') return
      if (i < 11) await delay(1000)
    }
    throw new Error('尚未确认租约已归还，请重新连接后重试')
  }

  async function restore(check, current, releaseOwnLease) {
    const verify = connectionGuard(check, current)
    verify()
    let receipt
    await returnControl({
      channel: releaseOwnLease ? current : undefined,
      confirmReleased: () => confirmReleased(current, verify),
      // 归还当前 WS 连接的租约后，再请求 Worker 恢复执行。
      resume: async () => { receipt = await submit('release') },
      confirmRunning: () => waitRun(
        next => isActionConfirmed(next, 'release') && next?.session?.sessionId === current.sessionId,
        receipt?.requestId, verify, '已提交恢复请求，任务状态仍未更新',
      ),
      check: verify,
    })
    setPhase('idle')
  }

  async function release() {
    if (!canRelease) return
    await transact('releasing', check => restore(check, channel, true))
  }

  async function resume() {
    if (!canResume) return
    await transact('releasing', check => restore(check, channel, false))
  }

  // pause / resume / stop 与接管使用同一操作锁，不能并发提交控制请求。
  async function ordinary(action) {
    if (!(action === 'pause' ? canPause : action === 'resume' ? canResumeOrdinary : canStop)) return
    const phases = { pause: 'pausing', resume: 'resuming', stop: 'stopping' }
    await transact(phases[action], async check => {
      if (action === 'stop' && channel?.held) {
        // 先封闭本连接键鼠再停止任务，绝不在停止时请求恢复 Agent。
        const verify = connectionGuard(check, channel)
        verify()
        channel.release()
        await confirmReleased(channel, verify)
      }
      check()
      const receipt = await submit(action)
      check()
      await waitRun(next => isActionConfirmed(next, action), receipt?.requestId, check,
        '控制请求已受理，任务状态尚未更新，请查看最新状态')
      setPhase('idle')
    })
  }

  return {
    controlling, busy, localBusy, phase, canTake, canRelease, canResume, take, release, resume,
    canPause, canResumeOrdinary, canStop, ordinary, controlError, setControlError, setChannel,
  }
}
