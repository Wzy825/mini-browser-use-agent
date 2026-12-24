import { useEffect } from 'react'

// 仅在模拟接管期间采集，后续按后端协议替换发送逻辑。
function emit(data) {
  const logData = data.type === 'keyboard'
    ? { type: data.type, action: data.action }
    : data
  console.log('模拟接管', logData)
}

function position(event, image) {
  const rect = image.getBoundingClientRect()
  if (!rect.width || !rect.height) return null
  const limit = value => Math.max(0, Math.min(1, value))
  return {
    x: limit((event.clientX - rect.left) / rect.width),
    y: limit((event.clientY - rect.top) / rect.height),
  }
}

export default function useRemoteInput(imageRef, enabled) {
  useEffect(() => {
    const image = imageRef.current
    if (!import.meta.env.DEV || !enabled || !image) return

    let timer
    let pendingMove
    const keys = new Set()
    const buttons = new Set()

    // 每 17ms 只保留最新位置，按键或滚动前先发出尚未处理的移动。
    function flushMove() {
      clearTimeout(timer)
      timer = undefined
      if (pendingMove) emit(pendingMove)
      pendingMove = null
    }

    function move(event) {
      const point = position(event, image)
      if (!point) return
      pendingMove = { type: 'mouse', action: 'move', ...point, buttons: event.buttons }
      timer ??= setTimeout(flushMove, 17)
    }

    function mouse(event) {
      const button = ['left', 'middle', 'right'][event.button]
      const point = position(event, image)
      if (!button || !point) return
      const down = event.type === 'mousedown'
      if (down) {
        event.preventDefault()
        image.focus({ preventScroll: true })
        buttons.add(button)
      } else if (!buttons.delete(button)) return
      flushMove()
      emit({ type: 'mouse', action: down ? 'down' : 'up', ...point, button, buttons: event.buttons })
    }

    function wheel(event) {
      if (event.ctrlKey || event.metaKey) return
      const point = position(event, image)
      if (!point) return
      event.preventDefault()
      flushMove()
      // 按行滚动时按每行 16px 估算，按页滚动时采用预览区高度。
      const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? image.clientHeight : 1
      emit({ type: 'wheel', ...point, deltaX: event.deltaX * unit, deltaY: event.deltaY * unit })
    }

    function keyboard(event) {
      const { key, code, ctrlKey, shiftKey, altKey, metaKey, repeat } = event
      // 保留 Tab 切换焦点，输入法组合事件留给后续中文输入处理。
      if (key === 'Tab' || event.isComposing) return
      const down = event.type === 'keydown'
      if (down) keys.add(code)
      else if (!keys.delete(code)) return
      if (!ctrlKey && !metaKey && !altKey) event.preventDefault()
      flushMove()
      emit({ type: 'keyboard', action: down ? 'down' : 'up', key, code,
        ctrlKey, shiftKey, altKey, metaKey, repeat })
    }

    function reset() {
      clearTimeout(timer)
      timer = undefined
      pendingMove = null
      if (keys.size || buttons.size) emit({ type: 'input', action: 'reset' })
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
    return () => {
      controller.abort()
      reset()
    }
  }, [imageRef, enabled])
}
