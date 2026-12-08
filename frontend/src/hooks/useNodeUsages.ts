import { useState, useEffect } from 'react'
import type { NodeUsages } from '../types/graph'

export function useNodeUsages(nodeId: string | null) {
  const [data, setData] = useState<NodeUsages | null>(null)
  const [loading, setLoading] = useState(Boolean(nodeId))
  const [error, setError] = useState<string | null>(null)

  // Adjust state during render when nodeId changes
  const [prevNodeId, setPrevNodeId] = useState(nodeId)
  if (nodeId !== prevNodeId) {
    setPrevNodeId(nodeId)
    if (!nodeId) {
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
    if (!nodeId) return

    let active = true
    const controller = new AbortController()

    fetch(`${import.meta.env.BASE_URL}api/usages?nodeId=${encodeURIComponent(nodeId)}`, { signal: controller.signal })
      .then((r) => {
        if (!r.ok) throw new Error(`HTTP ${r.status}`)
        return r.json()
      })
      .then((data) => {
        if (data.error) throw new Error(data.error)
        if (active) setData(data)
      })
      .catch((e) => { if (active) setError(e.message) })
      .finally(() => { if (active) setLoading(false) })

    return () => {
      active = false
      controller.abort()
    }
  }, [nodeId])

  return { data, loading, error }
}
