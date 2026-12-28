import assert from 'node:assert/strict'
import { test } from 'node:test'
import { downloadUrl, recordingUrl, gifFrameAt } from '../src/api/evaluationMedia.js'

const root = '/api/runs/run_1/artifacts/'
const source = root + 'downloads/ses_1/dl_%E6%8A%A5%E8%A1%A8%20A.csv'
const row = { run_id: 'run_1', session_id: 'ses_1', kind: 'download', source_ref: source }

test('下载文件保留原始转义，只接受当前运行和会话的下载路径', () => {
  assert.equal(downloadUrl('run_1', row), source)
  assert.equal(downloadUrl('run_2', row), null)
  for (const field of [{ run_id: 'run_2' }, { session_id: 'ses_2' }, { session_id: '' }, { kind: 'screenshot' }]) {
    assert.equal(downloadUrl('run_1', { ...row, ...field }), null)
  }
  for (const ref of [
    'https://example.test' + source, source + '?key=1', source + '#foo',
    root + 'recordings/ses_1/recording.gif', '/api/runs/run_2/artifacts/downloads/ses_1/a.csv',
    ...['../a', '%2E%2E', 'a%2fb', 'a%5cb', 'a%00b', 'a%'].map(name => root + 'downloads/ses_1/' + name),
  ]) assert.equal(downloadUrl('run_1', { ...row, source_ref: ref }), null, ref)
})

test('录像只能来自当前运行的站内 GIF 或 MP4 资源', () => {
  const prefix = root + 'recordings/ses_1/recording.'
  for (const ext of ['gif', 'mp4']) assert.equal(recordingUrl('run_1', prefix + ext), prefix + ext)
  assert.equal(recordingUrl('run_2', prefix + 'gif'), null)
  for (const ref of [
    null, source, prefix + 'html', prefix + 'mp4?token=1', '//example.test' + prefix + 'gif',
    root + 'recordings/../recording.gif', root + 'recordings/ses_1/%2E%2E%2Fsecret.gif',
  ]) assert.equal(recordingUrl('run_1', ref), null)
})

test('按 GIF 每帧的实际时长定位，包含零偏移，越界时不冒用最后一帧', async () => {
  // ImageDecoder 返回的帧时长以微秒为单位，此处模拟三帧不同的编码时长。
  const durations = [250000, 500000, 250000]
  const decoder = {
    tracks: { selectedTrack: { frameCount: 3 } },
    async decode({ frameIndex }) {
      return { image: { id: frameIndex, duration: durations[frameIndex], close() {} } }
    },
  }
  const signal = new AbortController().signal
  for (const [ms, id] of [[0, 0], [249, 0], [250, 1], [749, 1], [750, 2]]) {
    assert.equal((await gifFrameAt(decoder, ms, signal)).id, id)
  }
  assert.equal(await gifFrameAt(decoder, 1000, signal), null)
  await assert.rejects(gifFrameAt(decoder, 0, AbortSignal.abort()), { name: 'AbortError' })
})
