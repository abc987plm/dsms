import { useEffect, useRef, useState } from 'react'

// 通用轮询 Hook：intervalMs 间隔拉取，fetchFn 返回 Promise
// 返回 [data, loading, error, refresh]
export function usePolling<T>(
  fetchFn: () => Promise<T>,
  intervalMs: number,
  deps: unknown[] = [],
): [T | null, boolean, string | null, () => void] {
  const [data, setData] = useState<T | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const fnRef = useRef(fetchFn)
  fnRef.current = fetchFn

  const refresh = useRef(() => {
    fnRef
      .current()
      .then((d) => {
        setData(d)
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => setLoading(false))
  }).current

  useEffect(() => {
    refresh()
    const timer = setInterval(refresh, intervalMs)
    return () => clearInterval(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps)

  return [data, loading, error, refresh]
}
