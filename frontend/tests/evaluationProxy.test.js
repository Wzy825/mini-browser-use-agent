import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { test } from 'node:test'
import { createServer as createViteServer } from 'vite'
import config from '../vite.config.js'

test('Vite 保留产物与回放的 /api 前缀，普通任务详情仍走 /runs', async t => {
  const backend = createServer((req, res) => res.end(req.url))
  await new Promise(resolve => backend.listen(0, '127.0.0.1', resolve))
  t.after(() => backend.close())
  const target = 'http://127.0.0.1:' + backend.address().port
  const proxy = Object.fromEntries(Object.entries(config.server.proxy)
    .map(([path, rule]) => [path, { ...rule, target }]))
  const vite = await createViteServer({
    configFile: false,
    server: { host: '127.0.0.1', port: 0, hmr: false, watch: null, proxy },
    optimizeDeps: { noDiscovery: true },
  })
  t.after(() => vite.close())
  await vite.listen()
  const origin = 'http://127.0.0.1:' + vite.httpServer.address().port
  const paths = [
    '/api/runs/run_1/artifacts/downloads/ses_1/%E6%B5%8B%20test.csv',
    '/api/runs/run_1/artifacts/recordings/ses_1/recording.mp4',
    '/api/runs/run_1/artifacts/files/ses_1/shot.jpg',
    '/api/runs/run_1/artifacts/screenshots/1',
    '/api/runs/run_1/replay?step_no=1',
  ]
  const requests = [...paths, '/api/runs/run_1']
  const forwarded = await Promise.all(requests.map(async path => (await fetch(origin + path)).text()))
  assert.deepEqual(forwarded, [...paths, '/runs/run_1'])
})
