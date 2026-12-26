// No status refreshes slower than 5 s: every refetchInterval above 5000 in
// the web sources must be on this list, with the reason it is not status.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

const SRC = fileURLToPath(new URL('..', import.meta.url))

// file (under src/) -> why its slow interval is not status.
const ALLOW: Record<string, string> = {
  'components/ha/HAActions.tsx': 'the list of archives left by dissolved pairs: history, not status',
  'routes/ha.tsx': 'the list of archives left by dissolved pairs: history, not status',
  'components/system/OSUpdates.tsx': 'the list of available OS packages (an apt check): not live state',
  'routes/dashboards.tsx': 'the catalogue of Grafana dashboards: not status (the boards update themselves)',
  'routes/network/routing/dialogs.tsx': 'the routing settings the editor opens: a form, not status',
}

function walk(dir: string, out: string[] = []): string[] {
  for (const n of readdirSync(dir)) {
    const p = join(dir, n)
    if (statSync(p).isDirectory()) walk(p, out)
    else if (/\.(ts|tsx)$/.test(n) && !/\.test\.ts$/.test(n)) out.push(p)
  }
  return out
}

test('every refetchInterval above 5 s is allowlisted with a reason', () => {
  const bad: string[] = []
  const used = new Set<string>()
  for (const f of walk(SRC)) {
    const rel = f.slice(SRC.length)
    const text = readFileSync(f, 'utf8')
    for (const m of text.matchAll(/refetchInterval\s*[:=][^\n]*/g)) {
      for (const n of m[0].matchAll(/\b(\d[\d_]*)\b/g)) {
        const v = Number(n[1].replace(/_/g, ''))
        if (v > 5000) {
          used.add(rel)
          if (!ALLOW[rel]) bad.push(`${rel}: ${m[0].trim()}`)
        }
      }
    }
  }
  assert.deepEqual(bad, [])
  for (const k of Object.keys(ALLOW)) assert.ok(used.has(k), `${k} no longer has a slow interval: drop it from the allowlist`)
})
