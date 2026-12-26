import test from 'node:test'
import assert from 'node:assert/strict'
import { envOf, stripBase, withBase } from './base.ts'

test('envOf takes a valid prefix and the embed flag', () => {
  assert.deepEqual(envOf(undefined), { base: '', embed: false })
  assert.deepEqual(envOf({ base: '/p/dns-a', embed: true }), { base: '/p/dns-a', embed: true })
  assert.deepEqual(envOf({ base: '/p/dns-a/', embed: false }), { base: '/p/dns-a', embed: false })
  assert.deepEqual(envOf({ base: '', embed: 'yes' }), { base: '', embed: false })
})

test('envOf ignores an invalid prefix', () => {
  for (const b of ['p/dns-a', '//evil.example', '/a b', '/a.b', '/a//b', '/', 7, null, '/' + 'a'.repeat(65)]) {
    assert.equal(envOf({ base: b }).base, '', String(b))
  }
})

test('withBase and stripBase', () => {
  assert.equal(withBase('/api/v1/x', '/p/dns-a'), '/p/dns-a/api/v1/x')
  assert.equal(withBase('/api/v1/x', ''), '/api/v1/x')
  assert.equal(withBase('//evil.example/x', '/p/dns-a'), '//evil.example/x')
  assert.equal(withBase('https://x/y', '/p/dns-a'), 'https://x/y')
  assert.equal(stripBase('/p/dns-a/zones', '/p/dns-a'), '/zones')
  assert.equal(stripBase('/p/dns-a', '/p/dns-a'), '/')
  assert.equal(stripBase('/p/dns-ab/zones', '/p/dns-a'), '/p/dns-ab/zones')
  assert.equal(stripBase('/zones', ''), '/zones')
})
