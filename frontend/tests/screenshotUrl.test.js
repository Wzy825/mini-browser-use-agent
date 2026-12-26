import { test } from 'node:test'
import assert from 'node:assert/strict'
import { screenshotUrl } from '../src/api/screenshotUrl.js'

test('截图支持两种 Go 路径，并拒绝跨任务、跨会话和路径穿越', () => {
  const root = '/api/runs/run_1/artifacts/'
  const file = root + 'files/ses_1/shot_step4.jpg'
  assert.equal(screenshotUrl('run_1', 4, file, 'ses_1'), file)
  assert.equal(screenshotUrl('run_1', 4, root + 'screenshots/4'), root + 'screenshots/4')
  assert.equal(screenshotUrl('run_2', 4, file), null)
  assert.equal(screenshotUrl('run_1', 4, file, 'ses_2'), null)
  assert.equal(screenshotUrl('run_1', 4, root + 'files/../shot.jpg'), null)
})
