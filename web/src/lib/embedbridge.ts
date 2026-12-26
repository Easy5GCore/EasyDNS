// The conversation with EasyManager's console when it shows this app in an
// iframe on its own origin (embed mode). Messages out: {source:"easy-app",
// type:"auth"} when a request answers 401 (the console signs in again),
// {type:"ready"} once the app has started, {type:"route", path, title} on
// every navigation. Message in: {source:"easymanager", type:"navigate",
// path}. Only the same origin is heard and spoken to.

import { BASE, EMBED, stripBase } from './base.ts'

export type OutMessage =
  | { type: 'auth' }
  | { type: 'ready' }
  | { type: 'route'; path: string; title: string }

/** post sends a message to the console (nothing when not embedded). */
export function post(m: OutMessage, target: Pick<Window, 'postMessage'> | null = typeof window === 'undefined' || window.parent === window ? null : window.parent) {
  if (!EMBED || !target) return
  target.postMessage({ source: 'easy-app', ...m }, location.origin)
}

/** navigateTarget is the router path a "navigate" message names, or null when the message is not one to act on: wrong origin, source or type, or a path that is not a path of this app. */
export function navigateTarget(e: { origin: string; data: unknown }, origin: string, base: string = BASE): string | null {
  if (e.origin !== origin) return null
  const d = e.data as { source?: unknown; type?: unknown; path?: unknown } | null
  if (!d || d.source !== 'easymanager' || d.type !== 'navigate' || typeof d.path !== 'string') return null
  const p = stripBase(d.path, base)
  if (!p.startsWith('/') || p.startsWith('//') || p.includes('\\') || p.length > 2048) return null
  return p
}

/** start announces the app and follows the console's requests; navigate goes to a router path. Returns a stop function. */
export function startBridge(navigate: (path: string) => void): () => void {
  if (!EMBED || typeof window === 'undefined') return () => {}
  const onMessage = (e: MessageEvent) => {
    const p = navigateTarget(e, location.origin)
    if (p) navigate(p)
  }
  window.addEventListener('message', onMessage)
  post({ type: 'ready' })
  return () => window.removeEventListener('message', onMessage)
}
