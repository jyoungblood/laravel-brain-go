import { useState, useEffect } from 'react'
import type { FileHistory } from '../types/graph'

export function useFileHistory(filePath: string | null) {
  const [data, setData] = useState<FileHistory | null>(null)
  const [loading, setLoading] = useState(Boolean(filePath))
  const [error, setError] = useState<string | null>(null)

  // Adjust state during render when filePath changes
  const [prevFilePath, setPrevFilePath] = useState(filePath)
  if (filePath !== prevFilePath) {
    setPrevFilePath(filePath)
    if (!filePath) {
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
    if (!filePath) return

    let active = true
    const controller = new AbortController()

    fetch(`${import.meta.env.BASE_URL}api/file-history?path=${encodeURIComponent(filePath)}`, { signal: controller.signal })
      .then((r) => {
        if (!r.ok) throw new Error(`HTTP ${r.status}`)
        return r.json()
      })
      .then((data) => {
        if (data.error) throw new Error(data.error)
        if (active) setData(data.history)
      })
      .catch((e) => { if (active) setError(e.message) })
      .finally(() => { if (active) setLoading(false) })

    return () => {
      active = false
      controller.abort()
    }
  }, [filePath])

  return { data, loading, error }
}
