import test from 'node:test'
import assert from 'node:assert/strict'
import { actionOf, intervalOf, FALLBACK_MS } from './livecore.ts'
import { wsUrl } from './ws.ts'

test('an update replaces the data, changed re-reads, denied keeps polling', () => {
  assert.deepEqual(actionOf({ type: 'update', data: { a: 1 } }), { kind: 'set', data: { a: 1 } })
  assert.deepEqual(actionOf({ type: 'changed' }), { kind: 'invalidate' })
  assert.deepEqual(actionOf({ type: 'denied' }), { kind: 'denied' })
  assert.deepEqual(actionOf({ type: 'subscribed' }), { kind: 'none' })
  assert.deepEqual(actionOf({ type: 'update' }), { kind: 'none' })
})

test('no polling while the topic delivers, else at most every 5 s', () => {
  assert.equal(intervalOf(true, 3000), false)
  assert.equal(intervalOf(false, undefined), FALLBACK_MS)
  assert.equal(intervalOf(false, 2000), 2000)
  assert.equal(intervalOf(false, 30000), FALLBACK_MS)
  assert.equal(intervalOf(false, false), FALLBACK_MS)
})

test('the socket address carries the EasyManager prefix', () => {
  assert.equal(wsUrl({ protocol: 'https:', host: 'm.example:8443' }, '/p/dns1'), 'wss://m.example:8443/p/dns1/api/v1/ws')
  assert.equal(wsUrl({ protocol: 'http:', host: 'h' }, ''), 'ws://h/api/v1/ws')
})
