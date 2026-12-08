import { useState, useEffect } from 'react'
import type { FlowStep } from '../types/graph'

interface MethodFlowData {
  flowSteps: FlowStep[]
  declaringFqcn: string
}

/** A method's flow chart, resolved on demand — for a method that may never have been traced. */
export function useMethodFlow(fqcn: string | null, method: string | null) {
  const key = fqcn && method ? `${fqcn}::${method}` : null

  const [data, setData] = useState<MethodFlowData | null>(null)
  const [loading, setLoading] = useState(Boolean(key))
  const [error, setError] = useState<string | null>(null)

  // Adjust state during render when the fqcn/method pair changes
  const [prevKey, setPrevKey] = useState(key)
  if (key !== prevKey) {
    setPrevKey(key)
    if (!key) {
      setLoading(false)
      setData(null)
      setError(null)
    } else {
      setLoading(true)
      setError(null)
      setData(null)
    }
  }

  useEffect(() => {
    if (!fqcn || !method) return

    let active = true
    const controller = new AbortController()

    const params = new URLSearchParams({ fqcn, method })
    fetch(`${import.meta.env.BASE_URL}api/method-flow?${params.toString()}`, { signal: controller.signal })
      .then((r) => {
        if (!r.ok) throw new Error(`HTTP ${r.status}`)
        return r.json()
      })
      .then((json) => {
        if (json.error) throw new Error(json.error)
        if (active) setData({ flowSteps: json.flowSteps, declaringFqcn: json.declaringFqcn })
      })
      .catch((e) => { if (active) setError(e.message) })
      .finally(() => { if (active) setLoading(false) })

    return () => {
      active = false
      controller.abort()
    }
  }, [fqcn, method])

  return { data, loading, error }
}
