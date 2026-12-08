import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { GraphData } from '../types/graph'
import type { GraphElement } from '../types/graph'
import { graphElements } from '../utils/graphElements'

interface TabGraphState {
  data: GraphData | null
  loading: boolean
  error: string | null
}

interface UseTabGraphResult {
  state: TabGraphState
  elements: GraphElement[]
  load: (file: string | null) => void
}

export function useTabGraph(): UseTabGraphResult {
  const [state, setState] = useState<TabGraphState>({ data: null, loading: false, error: null })
  // Cache loaded tabs so switching back is instant
  const cache = useRef<Map<string, GraphData>>(new Map())
  const currentFile = useRef<string | null>(null)
  const requestVersion = useRef(0)
  const controller = useRef<AbortController | null>(null)

  useEffect(() => () => {
    requestVersion.current++
    currentFile.current = null
    controller.current?.abort()
  }, [])

  const load = useCallback((file: string | null) => {
    if (file === null) {
      requestVersion.current++
      currentFile.current = null
      controller.current?.abort()
      controller.current = null
      setState({ data: null, loading: false, error: null })
      return
    }
    if (currentFile.current === file) return
    currentFile.current = file
    const version = ++requestVersion.current
    controller.current?.abort()
    controller.current = null

    // Return cached immediately
    const cached = cache.current.get(file)
    if (cached) {
      setState({ data: cached, loading: false, error: null })
      return
    }

    setState((prev) => ({ ...prev, loading: true, error: null }))

    controller.current = new AbortController()
    fetch(import.meta.env.BASE_URL + file, { signal: controller.current.signal })
      .then((r) => {
        if (!r.ok) throw new Error(`HTTP ${r.status}`)
        return r.json()
      })
      .then((data: GraphData) => {
        // A → B → A can leave two requests for the same file in flight.
        // Only the current request may update either the display or the cache.
        if (requestVersion.current !== version) return
        cache.current.set(file, data)
        setState({ data, loading: false, error: null })
      })
      .catch((e: Error) => {
        if (requestVersion.current === version) {
          currentFile.current = null
          setState({ data: null, loading: false, error: e.message })
        }
      })
  }, [])

  const elements = useMemo(() => (state.data ? graphElements(state.data) : []), [state.data])

  return { state, elements, load }
}
