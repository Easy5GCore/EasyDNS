import test from 'node:test'
import assert from 'node:assert/strict'
import { navigateTarget } from './embedbridge.ts'

const origin = 'https://manager.example'
const msg = (path: unknown, over: Record<string, unknown> = {}) => ({
  origin,
  data: { source: 'easymanager', type: 'navigate', path, ...over },
})

test('a navigate message from the same origin gives its path', () => {
  assert.equal(navigateTarget(msg('/zones'), origin, ''), '/zones')
  assert.equal(navigateTarget(msg('/zones/example.org?tab=records'), origin, ''), '/zones/example.org?tab=records')
  assert.equal(navigateTarget(msg('/p/dns-a/zones'), origin, '/p/dns-a'), '/zones')
})

test('other origins, sources, types and paths are ignored', () => {
  assert.equal(navigateTarget({ ...msg('/zones'), origin: 'https://evil.example' }, origin, ''), null)
  assert.equal(navigateTarget(msg('/zones', { source: 'easy-app' }), origin, ''), null)
  assert.equal(navigateTarget(msg('/zones', { type: 'route' }), origin, ''), null)
  assert.equal(navigateTarget({ origin, data: null }, origin, ''), null)
  assert.equal(navigateTarget({ origin, data: 'navigate' }, origin, ''), null)
  for (const p of ['zones', '//evil.example', 'https://evil.example/', '/a\\b', 7, undefined, '/' + 'a'.repeat(3000)]) {
    assert.equal(navigateTarget(msg(p), origin, ''), null, String(p).slice(0, 20))
  }
})
