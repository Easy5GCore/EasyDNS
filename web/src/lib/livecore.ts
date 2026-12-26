// The pure parts of live status (live.ts uses them): what a socket event
// does to a query, and how fast a query falls back to polling.

/** The slowest a status query may refresh, in ms (the app-wide rule). */
export const FALLBACK_MS = 5000

export type LiveAction<T> =
  | { kind: 'set'; data: T } // update: the new value
  | { kind: 'invalidate' } // changed: read it again
  | { kind: 'denied' } // this user may not read the topic: keep polling (the REST call answers 403)
  | { kind: 'none' }

/** actionOf maps a socket event of a status topic to what the query does. */
export function actionOf<T>(e: { type: string; data?: unknown }): LiveAction<T> {
  switch (e.type) {
    case 'update':
      return e.data === undefined ? { kind: 'none' } : { kind: 'set', data: e.data as T }
    case 'changed':
      return { kind: 'invalidate' }
    case 'denied':
      return { kind: 'denied' }
    default:
      return { kind: 'none' }
  }
}

/** intervalOf is the query's refetchInterval: none while the topic delivers, else every 5 s (or the caller's, if faster). */
export function intervalOf(delivering: boolean, own: number | false | undefined): number | false {
  if (delivering) return false
  if (typeof own === 'number' && own > 0) return Math.min(own, FALLBACK_MS)
  return FALLBACK_MS
}
