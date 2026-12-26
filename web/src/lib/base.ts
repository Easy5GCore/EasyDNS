// Where the app lives and how it is shown. The server injects
// window.__EASY__ = {base, embed} into index.html: base is the path prefix
// a reverse proxy serves the app under (X-Forwarded-Prefix; "" without
// one), embed says EasyManager's console shows it inside its own page (no
// sidebar, no top bar, no sign-in page). Without the injection (tests, the
// Vite dev server) both take their plain values and nothing changes.
// Pure apart from reading window (tested in base.test.ts).

type Env = { base?: unknown; embed?: unknown }

const PREFIX = /^\/[A-Za-z0-9/_-]{1,64}$/

/** envOf reads the injected values: a valid prefix without a trailing slash (or ""), and the embed flag. */
export function envOf(raw: Env | undefined): { base: string; embed: boolean } {
  const b = typeof raw?.base === 'string' ? raw.base.replace(/\/+$/, '') : ''
  return { base: PREFIX.test(b) && !b.includes('//') ? b : '', embed: raw?.embed === true }
}

declare global {
  interface Window {
    __EASY__?: { base: string; embed: boolean }
  }
}

const env = envOf(typeof window === 'undefined' ? undefined : window.__EASY__)

/** The path prefix the app is served under ("" when it is at the root). */
export const BASE = env.base
/** True when EasyManager shows the app inside its console. */
export const EMBED = env.embed

/** withBase puts the prefix in front of an absolute path of this app ("/api/v1/x"); anything else is left alone. */
export function withBase(path: string, base: string = BASE): string {
  return base && path.startsWith('/') && !path.startsWith('//') ? base + path : path
}

/** stripBase is withBase reversed: a path under the prefix without it. */
export function stripBase(path: string, base: string = BASE): string {
  if (!base) return path
  if (path === base) return '/'
  return path.startsWith(base + '/') ? path.slice(base.length) : path
}
