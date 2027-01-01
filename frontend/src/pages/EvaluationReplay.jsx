import { useEffect, useRef, useState } from 'react'
import { Alert, Button } from 'antd'
import { gifFrameAt, recordingUrl } from '../api/evaluationMedia.js'

const outsideRecording = '该步骤超出录像时长，可从头播放完整录像。'

async function drawStep(blob, canvas, offsetMs, signal) {
  if (!globalThis.ImageDecoder) return '当前浏览器不支持 GIF 按步定位，可从头播放完整录像。'
  const data = await blob.arrayBuffer()
  signal.throwIfAborted()
  const decoder = new ImageDecoder({ type: 'image/gif', data, preferAnimation: true })
  try {
    await decoder.tracks.ready
    const image = await gifFrameAt(decoder, offsetMs, signal)
    if (!image) return outsideRecording
    try {
      signal.throwIfAborted()
      canvas.width = image.displayWidth
      canvas.height = image.displayHeight
      canvas.getContext('2d').drawImage(image, 0, 0)
    } finally {
      image.close()
    }
  } finally {
    decoder.close()
  }
}

function GifReplay({ href, offsetMs }) {
  const canvas = useRef(null)
  const [result, setResult] = useState(null)
  const [playing, setPlaying] = useState(false)
  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    let src
    async function load() {
      const response = await fetch(href, { signal, redirect: 'error' })
      if (!response.ok) throw new Error('录像请求失败')
      const blob = await response.blob()
      signal.throwIfAborted()
      src = URL.createObjectURL(blob)
      const message = await drawStep(blob, canvas.current, offsetMs, signal)
      if (!signal.aborted) setResult({ src, message })
    }
    load().catch(() => {
      if (!signal.aborted) setResult({
        src, message: src ? '无法定位 GIF 画面，可从头播放完整录像。' : '录像加载失败，请确认文件可用后刷新。',
      })
    })
    return () => {
      controller.abort()
      if (src) URL.revokeObjectURL(src)
    }
  }, [href, offsetMs])

  return (
    <>
      {!result && <p role="status">正在定位录像画面…</p>}
      {result?.message && <Alert type={result.src ? 'info' : 'error'} title={result.message} />}
      {result?.src && <Button onClick={() => setPlaying(!playing)}>
        {playing ? (result.message ? '停止播放' : '返回步骤画面') : '播放完整录像'}
      </Button>}
      <canvas ref={canvas} role="img" aria-label="步骤画面" hidden={!result || !!result.message || playing} />
      {playing && <img src={result.src} alt="完整录像" onError={() => {
        setPlaying(false)
        setResult({ message: '无法播放 GIF，请下载原录像查看。' })
      }} />}
    </>
  )
}

function VideoReplay({ href, offsetMs }) {
  const [status, setStatus] = useState('loading')
  function seek({ currentTarget: video }) {
    const seconds = offsetMs / 1000
    if (seconds >= video.duration) setStatus('outside')
    else video.currentTime = seconds
  }
  if (status === 'error') return <Alert type="error" title="无法播放视频，请下载原录像查看。" />
  return (
    <>
      {status === 'outside' && <Alert type="warning" title={outsideRecording} />}
      <video src={href} controls playsInline preload="metadata" aria-label="任务录像"
        onLoadedMetadata={seek} onError={() => setStatus('error')} />
    </>
  )
}

export default function EvaluationReplay({ runId, report }) {
  const href = recordingUrl(runId, report.recording_ref)
  const offset = report.offset_ms
  if (!href) return <Alert type="warning" title="没有可安全访问的站内录像。" />
  const validOffset = Number.isSafeInteger(offset) && offset >= 0
  const Player = /\.gif$/i.test(href) ? GifReplay : VideoReplay
  return (
    <div className="eval-replay">
      <div className="eval-heading">
        <span>第 {report.step_no} 步{validOffset && ` · 录像偏移 ${offset} 毫秒`}</span>
        <Button type="link" href={href} download>下载原录像</Button>
      </div>
      {validOffset ? <Player key={href + ':' + offset} href={href} offsetMs={offset} /> :
        <Alert type="warning" title="录像偏移无效，无法定位步骤。" />}
    </div>
  )
}
