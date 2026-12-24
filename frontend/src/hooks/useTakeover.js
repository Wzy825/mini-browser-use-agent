import { useCallback, useEffect, useRef, useState } from 'react'
import http from '../api/http'
import { takeControl, returnControl } from '../api/controlChannel'
import { useSubmitRunActionMutation } from '../api/runsApi'

const stoppedStatuses = ['blocked', 'interrupt', 'paused']
const delay = ms => new Promise(resolve => setTimeout(resolve, ms))

// 当前项目尚无登录身份接口：每个标签页使用独立联调标识，不作为身份认证依据。
function controlUserId() {
  const key = 'mini-browser-use-agent:control-user'
  let id = sessionStorage.getItem(key)
  if (!id) {
    id = crypto.randomUUID()
    sessionStorage.setItem(key, id)
  }
  return id
}

async function waitUntil(read, accepts, check, errorMessage) {
  for (let i = 0; i < 12; i++) {
    check()
    const value = await read()
    check()
    if (accepts(value)) return value
    await delay(1000)
  }
  throw new Error(errorMessage)
}

export default function useTakeover({ runId, run, refetch, enabled, stale }) {
  const [submitAction] = useSubmitRunActionMutation()
  const [channel, setChannel] = useState(null)
  const scope = JSON.stringify([runId, enabled, run?.session?.sessionId])
  const [errorEntry, setErrorEntry] = useState(null)
  const [phaseEntry, setPhaseEntry] = useState(null)
  const controlError = errorEntry?.scope === scope ? errorEntry.value : ''
  const phase = phaseEntry?.scope === scope ? phaseEntry.value : 'idle'
  const setControlError = useCallback(value => setErrorEntry({ scope, value }), [scope])
  const setPhase = value => setPhaseEntry({ scope, value })
  const operation = useRef(null)
  // 同一任务的预览切换、任务变化或卸载时，不继续原来的异步控制请求。
  useEffect(() => () => { operation.current = null }, [scope])

  const ready = enabled && !stale && channel?.available && channel?.sessionId === run?.session?.sessionId && run?.session?.status === 'ready'
  const occupied = run?.controlOwner === 'human' && run?.canControl === false
  const held = Boolean(ready && channel?.held && !occupied && stoppedStatuses.includes(run?.status))
  const controlling = held && phase === 'held'
  const busy = ['taking','releasing'].includes(phase)
  const eligible = ready && ['running', ...stoppedStatuses].includes(run?.status)
  const canTake = Boolean(eligible && !occupied && !channel?.held && !busy)
  const canRelease = Boolean(ready && channel?.held && !occupied && !busy)
  const canResume = Boolean(ready && !channel?.held && !occupied && !busy && stoppedStatuses.includes(run?.status) && (phase === 'resume' || phase === 'held' || run?.status === 'interrupt'))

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
        setControlError(error?.message || '操作未确认，请重试')
      }
    } finally { if (operation.current === token) operation.current = null }
  }

  const readRun = () => refetch().unwrap()
  const statusReady = next => stoppedStatuses.includes(next?.status) && next?.session?.sessionId === channel?.sessionId

  async function take() {
    if (!canTake) return
    await transact('taking', async check => {
      // HTTP 202 只代表受理，等详情确认 Agent 停手后才申请当前连接的租约。
      await takeControl({
        pause: () => submitAction({ runId, action: 'takeover' }).unwrap(),
        confirmPaused: () => waitUntil(readRun, statusReady, check, '任务尚未确认暂停，请稍后重试'),
        channel, userId: controlUserId(), check,
      })
      setPhase('held')
    }, 'resume')
  }

  async function restore(check, releaseChannel) {
    // release 的 WS 成功回执字段未定，使用已约定的 GET session holder 作为确认依据。
    // 不能在其他人持有租约或查询失败时恢复 Agent。
    await returnControl({
      channel: releaseChannel,
      confirmReleased: () => waitUntil(async () => {
        const { data } = await http.get('/v1/sessions/' + encodeURIComponent(run.session.sessionId))
        return data
      }, next => next?.session_id === run.session.sessionId && next?.status === 'running' && next?.holder === 'agent', check, '尚未确认租约已归还，请重试继续执行'),
      resume: () => submitAction({ runId, action: 'release' }).unwrap(),
      confirmRunning: () => waitUntil(readRun, next => next?.status === 'running' && next?.session?.sessionId === run.session.sessionId, check, '已提交恢复请求，任务状态仍未更新'),
      check,
    })
    setPhase('idle')
  }

  async function release() {
    if (!canRelease) return
    await transact('releasing', async check => {
      await restore(check, channel)
    }, 'resume')
  }

  async function resume() {
    if (!canResume) return
    await transact('releasing', restore, 'resume')
  }

  return { controlling, busy, phase, canTake, canRelease, canResume, take, release, resume,
    controlError, setControlError, setChannel }
}
