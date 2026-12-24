import { useEffect } from 'react'

// 模拟接管日志始终去掉原始键值，真实键鼠只走已获授权的发送通道。
function emit(data) {
  const logData = data.type === 'keyboard'
    ? { type: data.type, action: data.action }
    : data
  console.log('模拟接管', logData)
}

export function position(event, image, clamp = false) {
  const rect = image.getBoundingClientRect()
  if (!rect.width || !rect.height || !image.naturalWidth || !image.naturalHeight) return null
  // object-fit: contain：扣除两侧或上下留白，坐标相对实际画面。
  const scale = Math.min(rect.width / image.naturalWidth, rect.height / image.naturalHeight)
  const width = image.naturalWidth * scale
  const height = image.naturalHeight * scale
  const x = (event.clientX - rect.left - (rect.width - width) / 2) / width
  const y = (event.clientY - rect.top - (rect.height - height) / 2) / height
  if (!clamp && (x < 0 || x > 1 || y < 0 || y > 1)) return null
  const limit = value => Math.max(0, Math.min(1, value))
  return { x: limit(x), y: limit(y) }
}

export function modifiers(event) {
  return (event.altKey ? 1 : 0) | (event.ctrlKey ? 2 : 0) | (event.metaKey ? 4 : 0) | (event.shiftKey ? 8 : 0)
}

export default function useRemoteInput(imageRef, enabled, sendInput) {
  useEffect(() => {
    const image = imageRef.current
    if (!enabled || !image || (!sendInput && !import.meta.env.DEV)) return
    // 无真实发送通道时只允许开发环境的模拟日志，绝不把原始键值打印出来。
    const send = sendInput || emit

    let timer
    let pendingMove
    const keys = new Set()
    const buttons = new Set()

    // 每 17ms 只保留最新位置，按键或滚动前先发出尚未处理的移动。
    function flushMove() {
      clearTimeout(timer)
      timer = undefined
      if (pendingMove) send(pendingMove)
      pendingMove = null
    }

    function move(event) {
      if (document.activeElement !== image) return
      const point = position(event, image)
      if (!point) return
      pendingMove = { type: 'mouse', action: 'move', ...point, buttons: event.buttons }
      timer ??= setTimeout(flushMove, 17)
    }

    function mouse(event) {
      const button = ['left', 'middle', 'right'][event.button]
      const down = event.type === 'mousedown'
      const point = position(event, image, !down)
      if (!button || !point) return
      if (down) {
        event.preventDefault()
        image.focus({ preventScroll: true })
        buttons.add(button)
      } else if (!buttons.delete(button)) return
      flushMove()
      send({ type: 'mouse', action: down ? 'down' : 'up', ...point, button, buttons: event.buttons })
    }

    function wheel(event) {
      if (document.activeElement !== image || event.ctrlKey || event.metaKey) return
      const point = position(event, image)
      if (!point) return
      event.preventDefault()
      flushMove()
      // 按行滚动时按每行 16px 估算，按页滚动时采用预览区高度。
      const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? image.clientHeight : 1
      send({ type: 'wheel', ...point, deltaX: event.deltaX * unit, deltaY: event.deltaY * unit, modifiers: modifiers(event) })
    }

    function keyboard(event) {
      const { key, code, ctrlKey, altKey, metaKey } = event
      // 保留 Tab 切换焦点，输入法组合事件留给后续中文输入处理。
      if (key === 'Tab' || event.isComposing) return
      const down = event.type === 'keydown'
      if (down) keys.add(code)
      else if (!keys.delete(code)) return
      if (!ctrlKey && !metaKey && !altKey) event.preventDefault()
      flushMove()
      send({ type: 'keyboard', action: down ? 'down' : 'up', key, code, modifiers: modifiers(event) })
    }

    function reset() {
      clearTimeout(timer)
      timer = undefined
      pendingMove = null
      if (keys.size || buttons.size) send({ type: 'input', action: 'reset' })
      keys.clear()
      buttons.clear()
    }

    const controller = new AbortController()
    const options = { signal: controller.signal }
    image.addEventListener('mousemove', move, options)
    image.addEventListener('mousedown', mouse, options)
    // 在画面外松开鼠标时也能结束本次按下。
    window.addEventListener('mouseup', mouse, options)
    image.addEventListener('contextmenu', event => event.preventDefault(), options)
    image.addEventListener('wheel', wheel, { ...options, passive: false })
    image.addEventListener('keydown', keyboard, options)
    image.addEventListener('keyup', keyboard, options)
    image.addEventListener('blur', reset, options)
    window.addEventListener('blur', reset, options)
    document.addEventListener('visibilitychange', () => { if (document.hidden) reset() }, options)
    return () => {
      controller.abort()
      reset()
    }
  }, [imageRef, enabled, sendInput])
}
