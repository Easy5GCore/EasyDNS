// Live status: useLiveQuery is TanStack's useQuery plus a subscription to a
// "status:<name>" topic of the shared socket (ws.ts). The server pushes the
// same JSON the REST endpoint answers, so an update just replaces the
// query's data; while the socket is down, or the topic does not deliver, the
// query polls every 5 s at most. A hidden tab unsubscribes and refetches
// when it is shown again.

import { useEffect, useState } from 'react'
import { useQuery, useQueryClient, type QueryKey, type UseQueryOptions } from '@tanstack/react-query'
import { socket } from './ws.ts'
import { actionOf, intervalOf } from './livecore.ts'

type Opts<T> = Omit<UseQueryOptions<T, Error, T, QueryKey>, 'refetchInterval' | 'refetchIntervalInBackground'> & {
  topic: string
  /** Faster polling while the topic does not deliver (never slower than 5 s). */
  fallbackInterval?: number
}

function useVisible(): boolean {
  const [v, setV] = useState(typeof document === 'undefined' || document.visibilityState !== 'hidden')
  useEffect(() => {
    const f = () => setV(document.visibilityState !== 'hidden')
    document.addEventListener('visibilitychange', f)
    return () => document.removeEventListener('visibilitychange', f)
  }, [])
  return v
}

export function useLiveQuery<T>({ topic, fallbackInterval, ...opts }: Opts<T>) {
  const qc = useQueryClient()
  const visible = useVisible()
  const [delivering, setDelivering] = useState(false)
  const enabled = opts.enabled !== false
  const key = JSON.stringify(opts.queryKey)

  useEffect(() => {
    if (!enabled || !visible) {
      setDelivering(false)
      return
    }
    const off = socket.subscribe(topic, (e) => {
      const a = actionOf<T>(e)
      if (a.kind === 'set') {
        qc.setQueryData(opts.queryKey, a.data)
        setDelivering(true)
      } else if (a.kind === 'invalidate') void qc.invalidateQueries({ queryKey: opts.queryKey })
      else if (a.kind === 'denied') setDelivering(false)
    })
    const offUp = socket.onStatus((up) => {
      if (!up) setDelivering(false)
    })
    // Shown again: read it now rather than wait for the next push.
    void qc.invalidateQueries({ queryKey: opts.queryKey })
    return () => {
      off()
      offUp()
      setDelivering(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [topic, key, enabled, visible, qc])

  return useQuery<T, Error, T, QueryKey>({
    ...opts,
    refetchInterval: intervalOf(delivering, fallbackInterval),
    refetchIntervalInBackground: false,
  })
}
