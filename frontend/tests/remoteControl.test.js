import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createControlChannel, takeControl, returnControl } from '../src/api/controlChannel.js'
import { position, modifiers } from '../src/hooks/useRemoteInput.js'

function fixture() {
  const events = []
  const channel = createControlChannel({ readyState: 1, send: raw => events.push(JSON.parse(raw)) }, 's1')
  return { channel, events }
}
const input = {type: 'keyboard', action: 'down', key: 'a', code: 'KeyA', modifiers: 0}

test('同一连接的 taken 回执之前不发送键鼠，归还时先 reset 后 release', async () => {
  const {channel, events} = fixture()
  assert.equal(channel.sendInput(input), false)
  const request = channel.takeover('u1')
  assert.deepEqual(events, [{type:'control', action:'takeover', user_id:'u1'}])
  channel.handle({type:'control', action:'taken', holder:'human:u2', conn:'other'})
  assert.equal(channel.sendInput(input), false)
  channel.handle({type:'control', action:'taken', holder:'human:u1', conn:'c1'})
  await request
  assert.equal(channel.held,true)
  assert.equal(channel.sendInput(input),true)
  channel.release()
  assert.deepEqual(events.slice(-3), [input,{type:'input',action:'reset'},{type:'control',action:'release'}])
  assert.equal(channel.sendInput(input),false)
})

test('抢占失败或断线不会开放输入', async () => {
  const {channel} = fixture()
  const request = channel.takeover('u1')
  channel.handle({type:'control_error',code:'lease_held',holder:'human:u2'})
  await assert.rejects(request,/控制权/)
  const another = channel.takeover('u1')
  channel.close()
  await assert.rejects(another,/断开/)
  assert.equal(channel.sendInput(input),false)
})

test('归一化使用图片内容区并拒绝留白，修饰键位掩码符合协议', () => {
  const image = {naturalWidth:1440,naturalHeight:900,getBoundingClientRect:()=>({left:0,top:0,width:800,height:450})}
  assert.deepEqual(position({clientX:400,clientY:225},image),{x:.5,y:.5})
  assert.equal(position({clientX:10,clientY:225},image),null)
  assert.deepEqual(position({clientX:10,clientY:225},image,true),{x:0,y:.5})
  assert.equal(modifiers({altKey:true,ctrlKey:true,shiftKey:true}),11)
})


test('HTTP 确认暂停后才发起 WS takeover，确认租约归还后才恢复 Agent', async () => {
  const sequence = []
  let confirmPaused
  const paused = new Promise(resolve => { confirmPaused = resolve })
  const take = takeControl({ pause: async () => sequence.push('HTTP takeover'), confirmPaused: () => paused,
    channel: { held: true, takeover: async () => sequence.push('WS takeover') }, userId: 'u1', check() {} })
  await Promise.resolve()
  assert.deepEqual(sequence, ['HTTP takeover'])
  confirmPaused()
  await take
  assert.deepEqual(sequence, ['HTTP takeover', 'WS takeover'])
  let confirmReleased
  const released = new Promise(resolve => { confirmReleased = resolve })
  const release = returnControl({ channel: { release: () => sequence.push('WS release') }, confirmReleased: () => released,
    resume: async () => sequence.push('HTTP release'), confirmRunning: async () => sequence.push('running'), check() {} })
  assert.deepEqual(sequence, ['HTTP takeover', 'WS takeover', 'WS release'])
  confirmReleased()
  await release
  assert.deepEqual(sequence, ['HTTP takeover','WS takeover','WS release','HTTP release','running'])
})
