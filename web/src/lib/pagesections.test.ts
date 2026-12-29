import { test } from 'node:test'
import assert from 'node:assert/strict'
import { pageSections, sectionPermissions } from './pagesections.ts'
import { navSections } from './nav.ts'
import { DEPLOYMENT_TABS, DNSSEC_TABS, SERVER_TABS, SYSTEM_TABS, TELECOM_TABS, USERS_TABS } from './routesearch.ts'
import { haTabs, validateHASearch } from './hapage.ts'
import { networkTabs } from './networktabs.ts'

const ids = (p: string) => pageSections(p).map((s) => s.id)

// The sections nav.json lists (the UI's second navbar and EasyManager's children of the page) drift from the page's
// own tab ids (the URL validators) when one is changed without the other: this fails then.
test('every page with sections lists the ids its URL validator knows, in order', () => {
  assert.deepEqual(ids('/server'), [...SERVER_TABS])
  assert.deepEqual(ids('/deployments'), [...DEPLOYMENT_TABS])
  assert.deepEqual(ids('/dnssec'), [...DNSSEC_TABS])
  assert.deepEqual(ids('/telecom'), [...TELECOM_TABS])
  assert.deepEqual(ids('/users'), [...USERS_TABS])
  assert.deepEqual(ids('/network'), networkTabs.map((t) => t.key))
  assert.deepEqual(ids('/ha'), haTabs(true))
  assert.deepEqual(ids('/system'), SYSTEM_TABS.filter((t) => t !== 'time'))
  assert.deepEqual(ids('/logs'), ['live', 'shipping'])
  for (const id of ids('/ha')) assert.deepEqual(validateHASearch({ tab: id }), { tab: id })
})

test('labels are Title Case words and ids are unique per page', () => {
  for (const s of navSections) {
    for (const it of s.items) {
      const secs = it.sections ?? []
      assert.equal(new Set(secs.map((c) => c.id)).size, secs.length, it.path)
      for (const c of secs) {
        assert.match(c.label, /^[A-Z]/, `${it.path}/${c.id}`)
        assert.ok(!c.label.includes(' · '), c.label)
      }
    }
  }
})

test('section permissions are named', () => {
  assert.deepEqual(sectionPermissions('/system'), { diag: 'diag.run', backup: 'backup.full' })
})
