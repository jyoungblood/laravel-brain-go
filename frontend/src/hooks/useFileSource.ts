import { useState, useEffect } from 'react'

export function useFileSource(filePath: string | null) {
  const [content, setContent] = useState<string | null>(null)
  const [loading, setLoading] = useState(Boolean(filePath))
  const [error, setError] = useState<string | null>(null)

  // Adjust state during render when filePath changes
  const [prevFilePath, setPrevFilePath] = useState(filePath)
  if (filePath !== prevFilePath) {
    setPrevFilePath(filePath)
    if (!filePath) {
      setLoading(false)
      setContent(null)
      setError(null)
    } else {
      setLoading(true)
      setError(null)
      setContent(null)
    }
  }

  useEffect(() => {
    if (!filePath) return

    let active = true
    const controller = new AbortController()

    fetch(`${import.meta.env.BASE_URL}api/source?path=${encodeURIComponent(filePath)}`, { signal: controller.signal })
      .then((r) => {
        if (!r.ok) throw new Error(`HTTP ${r.status}`)
        return r.json()
      })
      .then((data) => {
        if (data.error) throw new Error(data.error)
        if (active) setContent(data.content)
      })
      .catch((e) => { if (active) setError(e.message) })
      .finally(() => { if (active) setLoading(false) })

    return () => {
      active = false
      controller.abort()
    }
  }, [filePath])

  return { content, loading, error }
}
