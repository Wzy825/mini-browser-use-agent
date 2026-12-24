// 仅绑定当前预览 WebSocket。租约回执之前不转发任何真实键鼠事件。
export function createControlChannel(socket, sessionId) {
  let lease = null
  let pending = null
  let closed = false

  const send = data => {
    if (closed || socket.readyState !== 1) throw new Error('预览连接已断开')
    socket.send(JSON.stringify(data))
  }

  function finish(error, value) {
    if (!pending) return
    const request = pending
    pending = null
    clearTimeout(request.timer)
    if (error) request.reject(error)
    else request.resolve(value)
  }

  return {
    sessionId,
    get available() { return !closed && socket.readyState === 1 },
    get held() { return Boolean(lease) && !closed && socket.readyState === 1 },
    takeover(userId) {
      if (pending) return Promise.reject(new Error('正在申请控制权'))
      if (closed || socket.readyState !== 1) return Promise.reject(new Error('预览连接已断开'))
      if (lease) return Promise.resolve(lease)
      return new Promise((resolve, reject) => {
        pending = { resolve, reject, userId, timer: setTimeout(() => finish(new Error('等待控制权确认超时，请重新接管')), 10000) }
        try { send({ type: 'control', action: 'takeover', user_id: userId }) }
        catch (error) { finish(error) }
      })
    },
    handle(message) {
      if (message.type === 'control' && message.action === 'taken') {
        if (!pending || message.holder !== 'human:' + pending.userId || !message.conn) return
        lease = { holder: message.holder, conn: message.conn }
        finish(null, lease)
      } else if (message.type === 'control_error' || message.type === 'input_error') {
        if (message.code?.toLowerCase() === 'lease_held') lease = null
        const error = new Error(message.code?.toLowerCase() === 'lease_held' ? '控制权已被占用或失效，请重新接管' : '浏览器操作未确认，请重试')
        finish(error)
        return error.message
      } else if (message.type === 'control' && message.action === 'released') {
        lease = null
      }
    },
    sendInput(data) {
      if (!lease || closed || socket.readyState !== 1) return false
      try { send(data); return true } catch { lease = null; return false }
    },
    release() {
      if (!lease) throw new Error('当前连接未持有控制权')
      // reset 与 release 通过同一条 WebSocket 顺序发送；归还后立即封闭输入。
      send({ type: 'input', action: 'reset' })
      send({ type: 'control', action: 'release' })
      lease = null
    },
    close() {
      closed = true
      lease = null
      finish(new Error('预览连接已断开，请重新接管'))
    },
  }
}

// 显式分离 HTTP 受理、状态确认、连接租约三个步骤，便于单测顺序。
export async function takeControl({ pause, confirmPaused, channel, userId, check }) {
  await pause()
  check()
  await confirmPaused()
  check()
  await channel.takeover(userId)
  check()
  if (!channel.held) throw new Error('控制权已失效，请重新接管')
}

export async function returnControl({ channel, confirmReleased, resume, confirmRunning, check }) {
  channel?.release()
  await confirmReleased()
  check()
  await resume()
  check()
  await confirmRunning()
  check()
}
