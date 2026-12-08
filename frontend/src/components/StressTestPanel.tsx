import { useState, useRef, useEffect } from 'react'
import type { ReactNode } from 'react'
import type { StressTestResult } from '../types/graph'
import { loadCache, saveCache, stressCacheKey } from '../utils/stressCache'

interface Props {
  method: string
  methods?: string[]
  uri: string
  theme: 'dark' | 'light'
  selectedId: string
  onStressChange: (nodeId: string | null) => void
}

// QUERY is here and OPTIONS is not, which is the whole distinction between the two new verbs:
// QUERY exists precisely so that a *safe* request can carry its query in the body, so a stress
// run without a body field would be unable to send the request the route is for. OPTIONS carries
// no body.
const BODY_METHODS = new Set(['POST', 'PUT', 'PATCH', 'QUERY'])
// Whether the panel offers the CSRF checkbox at all. QUERY is offered because whether it needs a
// token depends on the app's Laravel version: `PreventRequestForgery::isReading()` treats it as a
// read only from the 14.x line (laravel/framework#60655), so on 9 through 13 — where a QUERY route
// can only be registered via `Route::match(['query'], …)` — the token is still required. Offering
// an opt-in checkbox is correct on both; withholding it would make the route untestable on one.
// OPTIONS is exempt on every version.
const CSRF_METHODS = new Set(['POST', 'PUT', 'PATCH', 'DELETE', 'QUERY'])

function statusColor(code: string): string {
  const n = parseInt(code, 10)
  if (n >= 200 && n < 300) return '#22c55e'
  if (n >= 400 && n < 500) return '#f97316'
  if (n >= 500) return '#ef4444'
  return '#6b7280'
}

function timeAgo(ts: number): string {
  const secs = Math.floor((Date.now() - ts) / 1000)
  if (secs < 60) return `${secs}s ago`
  if (secs < 3600) return `${Math.floor(secs / 60)}m ago`
  return `${Math.floor(secs / 3600)}h ago`
}

// ---------------------------------------------------------------------------
// Route parameter helpers
// ---------------------------------------------------------------------------
function parameter(raw: string) {
  const catchAll = raw.endsWith('...')
  return { name: raw.replace(/(\.\.\.|\?)$/, '').split(':')[0], optional: raw.endsWith('?'), catchAll }
}

function parameterValue(params: Record<string, string>, name: string): string {
  return Object.hasOwn(params, name) && typeof params[name] === 'string' ? params[name] : ''
}

function extractParams(uri: string): Array<{ name: string; optional: boolean }> {
  const seen = new Set<string>()
  const result: Array<{ name: string; optional: boolean }> = []
  for (const m of uri.matchAll(/\{([^}]+)\}/g)) {
    const parsed = parameter(m[1])
    if (!seen.has(parsed.name)) {
      result.push(parsed)
      seen.add(parsed.name)
    }
  }
  return result
}

function buildUri(uri: string, params: Record<string, string>): string {
  let result = uri
  result = result.replace(/\/\{([^}?]+)\?\}/g, (_, name) => {
    const val = parameterValue(params, parameter(name).name).trim()
    return val ? '/' + encodeURIComponent(val) : ''
  })
  result = result.replace(/\{([^}]+)\}/g, (_, raw) => {
    const parsed = parameter(raw)
    const value = parameterValue(params, parsed.name).trim()
    return parsed.catchAll ? value.split('/').map(encodeURIComponent).join('/') : encodeURIComponent(value)
  })
  return result || '/'
}

function jsonToFormEncoded(jsonStr: string): string | null {
  try {
    const obj = JSON.parse(jsonStr)
    if (typeof obj !== 'object' || obj === null || Array.isArray(obj)) return null
    return Object.entries(obj)
      .map(([k, v]) => `${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`)
      .join('&')
  } catch {
    return null
  }
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------
export function StressTestPanel(props: Props) {
  const methods = [...new Set(props.methods?.length ? props.methods : props.method.split('|').filter(Boolean))]
  const [selected, setSelected] = useState(methods[0] ?? 'GET')
  const method = methods.includes(selected) ? selected : methods[0] ?? 'GET'
  const selector = methods.length > 1 ? (
    <div className="st-form-row">
      <label className="st-label" htmlFor="stress-http-method">HTTP method</label>
      <select id="stress-http-method" className="st-input" value={method} onChange={event => setSelected(event.target.value)}>
        {methods.map(value => <option key={value} value={value}>{value}</option>)}
      </select>
    </div>
  ) : null
  // Each verb has its own body/configuration and cached job. Changing verbs
  // unmounts the old poll before the new form can start or resume work.
  return <StressTestForm key={`${props.selectedId}:${method}`} {...props} method={method} methodSelector={selector} />
}

function StressTestForm({ method, uri, selectedId, onStressChange, methodSelector }: Props & { methodSelector: ReactNode }) {
  const currentKey = stressCacheKey(selectedId, method, uri)
  const uriParams = extractParams(uri)

  // Derive base URL from the /_laravel-brain URL path so subdirectory
  // installs (e.g. http://myapp.test/sub/_laravel-brain) also work correctly.
  const [baseUrl, setBaseUrl] = useState(() => {
    const cached = loadCache(currentKey)
    if (cached) return cached.baseUrl
    const path = window.location.pathname
    const idx = path.indexOf('/_laravel-brain')
    return window.location.origin + (idx !== -1 ? path.slice(0, idx) : '')
  })

  // Initialise all state lazily from the cache (memory + localStorage).
  // This correctly handles the remount case where the user visited a non-route
  // node and then came back — the component remounts fresh but reads saved data.
  const [count, setCount] = useState(() => loadCache(currentKey)?.count ?? 10)
  const [concurrency, setConcurrency] = useState(() => loadCache(currentKey)?.concurrency ?? 2)
  const [headersRaw, setHeadersRaw] = useState(() => loadCache(currentKey)?.headersRaw ?? '')
  const [body, setBody] = useState(() => {
    const cached = loadCache(currentKey)
    return cached?.body ?? (BODY_METHODS.has(method.toUpperCase()) ? '{}' : '')
  })
  const [timeout, setTimeout_] = useState(() => loadCache(currentKey)?.timeout ?? 10)
  const [running, setRunning] = useState(() => {
    const c = loadCache(currentKey)
    return !!(c?.jobId && !c?.result)
  })
  const [jobId, setJobId] = useState<string | null>(() => loadCache(currentKey)?.jobId ?? null)
  const [result, setResult] = useState<StressTestResult | null>(() => loadCache(currentKey)?.result ?? null)
  const [error, setError] = useState<string | null>(() => loadCache(currentKey)?.error ?? null)
  const [routeParams, setRouteParams] = useState<Record<string, string>>(
    () => loadCache(currentKey)?.routeParams ?? {}
  )
  const [includeCsrf, setIncludeCsrf] = useState<boolean>(
    () => loadCache(currentKey)?.includeCsrf ?? CSRF_METHODS.has(method.toUpperCase())
  )
  const [sendAsFormData, setSendAsFormData] = useState<boolean>(
    () => loadCache(currentKey)?.sendAsFormData ?? CSRF_METHODS.has(method.toUpperCase())
  )
  const [pollCount, setPollCount] = useState(0)

  // AbortController so in-flight requests are cancelled when component unmounts
  const abortRef = useRef<AbortController | null>(null)

  // Ref that always holds the latest state — used by the unmount cleanup so the
  // closure doesn't go stale (no need to list state in cleanup deps).
  const latestRef = useRef({ result, error, baseUrl, count, concurrency, headersRaw, body, timeout, jobId, routeParams, includeCsrf, sendAsFormData, onStressChange, key: currentKey })

  async function pollForResult(jobId: string, signal: AbortSignal) {
    const MAX_WAIT_S = 180
    let waited = 0

    while (waited < MAX_WAIT_S) {
      if (signal.aborted) return

      await new Promise<void>((resolve) => setTimeout(resolve, 1000))
      if (signal.aborted) return
      waited++
      setPollCount(waited)

      try {
        const res = await fetch(`/_laravel-brain/api/stress-test/${jobId}`, { signal })
        const data = await res.json().catch((error: unknown) => {
          if (res.ok) throw error
          return { error: `Request failed (${res.status})` }
        })
        if (signal.aborted) return

        if (!res.ok || data.status === 'error') {
          const message = data.error ?? `Request failed (${res.status})`
          setError(message)
          setJobId(null)
          saveCache(currentKey, { result: null, error: message, baseUrl, count, concurrency, headersRaw, body, timeout, jobId: null, routeParams, includeCsrf, sendAsFormData })
          setPollCount(0)
          return
        }

        if (data.status === 'done') {
          const finalResult = data.result as StressTestResult
          setResult(finalResult)
          setJobId(null)
          saveCache(currentKey, { result: finalResult, error: null, baseUrl, count, concurrency, headersRaw, body, timeout, jobId: null, routeParams, includeCsrf, sendAsFormData }, true)
          setPollCount(0)
          return
        }

        // status === 'running' → keep polling
      } catch (e) {
        if ((e as Error).name === 'AbortError') return
        // Network hiccup during poll — retry next cycle
      }
    }

    setPollCount(0)
    setJobId(null)
    saveCache(currentKey, { result: null, error: 'Stress test timed out after 3 minutes', baseUrl, count, concurrency, headersRaw, body, timeout, jobId: null, routeParams, includeCsrf, sendAsFormData })
    setError('Stress test timed out after 3 minutes')
  }

  // Keep latestRef in sync after every render (must be declared before the
  // unmount effect so it runs first and the cleanup reads fresh values).
  useEffect(() => {
    latestRef.current = { result, error, baseUrl, count, concurrency, headersRaw, body, timeout, jobId, routeParams, includeCsrf, sendAsFormData, onStressChange, key: currentKey }
  })

  // Resume polling if a jobId was cached (e.g. panel was closed mid-run)
  useEffect(() => {
    const cached = loadCache(currentKey)
    if (cached?.jobId && !cached?.result) {
      onStressChange(selectedId)
      abortRef.current = new AbortController()
      const signal = abortRef.current.signal
      pollForResult(cached.jobId, signal).finally(() => {
        if (signal.aborted) return
        setRunning(false)
        setPollCount(0)
        onStressChange(null)
      })
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Save state to cache + localStorage on unmount
  useEffect(() => {
    return () => {
      abortRef.current?.abort()
      const s = latestRef.current
      s.onStressChange(null)
      saveCache(s.key, {
        result: s.result, error: s.error, baseUrl: s.baseUrl,
        count: s.count, concurrency: s.concurrency,
        headersRaw: s.headersRaw, body: s.body, timeout: s.timeout,
        jobId: s.jobId, routeParams: s.routeParams, includeCsrf: s.includeCsrf, sendAsFormData: s.sendAsFormData,
      })
    }
  }, [])

  const cached = loadCache(currentKey)
  const lastRunLabel = cached?.savedAt && cached.result ? timeAgo(cached.savedAt) : null

  function parseHeaders(raw: string): Record<string, string> {
    const out: Record<string, string> = {}
    for (const line of raw.split('\n')) {
      const idx = line.indexOf(':')
      if (idx > 0) {
        const k = line.slice(0, idx).trim().toLowerCase()
        const v = line.slice(idx + 1).trim()
        if (k) out[k] = v
      }
    }
    return out
  }

  async function handleRun() {
    const missingRequired = uriParams.filter((p) => !p.optional && !parameterValue(routeParams, p.name).trim())
    if (missingRequired.length > 0) {
      setError(`Required route param${missingRequired.length > 1 ? 's' : ''} missing: ${missingRequired.map((p) => p.name).join(', ')}`)
      return
    }

    setRunning(true)
    setResult(null)
    setError(null)
    onStressChange(selectedId)

    const resolvedUri = buildUri(uri, routeParams)
    const url = baseUrl.replace(/\/$/, '') + '/' + resolvedUri.replace(/^\//, '')
    abortRef.current = new AbortController()
    const signal = abortRef.current.signal

    const extraHeaders: Record<string, string> = {}
    let resolvedBody: string | null = body || null

    const useFormData = BODY_METHODS.has(method.toUpperCase()) && sendAsFormData
    if (useFormData && body) {
      const encoded = jsonToFormEncoded(body)
      if (encoded !== null) {
        resolvedBody = encoded
        extraHeaders['content-type'] = 'application/x-www-form-urlencoded'
      }
    }

    // User-supplied headers override the auto-injected Content-Type
    const mergedHeaders = { ...extraHeaders, ...parseHeaders(headersRaw) }

    try {
      const res = await fetch('/_laravel-brain/api/stress-test', {
        method: 'POST',
        signal,
        headers: { 'Content-Type': 'application/json', 'Accept': 'application/json' },
        body: JSON.stringify({
          method: method.toUpperCase(),
          url,
          count,
          concurrency,
          headers: mergedHeaders,
          body: resolvedBody,
          timeout,
          includeCsrf: CSRF_METHODS.has(method.toUpperCase()) ? includeCsrf : false,
        }),
      })

      const data = await res.json()
      if (signal.aborted) return

      if (!res.ok) {
        setError(data.error ?? `Request failed (${res.status})`)
        return
      }

      // Background job — server freed its thread immediately; poll for results
      if (data.jobId) {
        setJobId(data.jobId)
        saveCache(currentKey, { result: null, error: null, baseUrl, count, concurrency, headersRaw, body, timeout, jobId: data.jobId, routeParams, includeCsrf, sendAsFormData })
        await pollForResult(data.jobId, signal)
        return
      }

      // Synchronous result (multi-threaded server fallback)
      const finalResult = data as StressTestResult
      setResult(finalResult)
      setJobId(null)
      saveCache(currentKey, { result: finalResult, error: null, baseUrl, count, concurrency, headersRaw, body, timeout, jobId: null, routeParams, includeCsrf, sendAsFormData }, true)

    } catch (e) {
      if (!signal.aborted && (e as Error).name !== 'AbortError') {
        setError(e instanceof Error ? e.message : 'Network error')
      }
    } finally {
      if (!signal.aborted) {
        setRunning(false)
        setPollCount(0)
        onStressChange(null)
      }
    }
  }

  const metrics = result
    ? [
        { label: 'Min',     value: `${result.timing.min}ms` },
        { label: 'Avg',     value: `${result.timing.avg}ms` },
        { label: 'P50',     value: `${result.timing.p50}ms` },
        { label: 'P95',     value: `${result.timing.p95}ms` },
        { label: 'P99',     value: `${result.timing.p99}ms` },
        { label: 'Max',     value: `${result.timing.max}ms` },
        { label: 'Req/s',   value: String(result.throughput) },
        { label: 'Success', value: `${result.successRate}%` },
        { label: 'Wall',    value: `${result.wallTimeMs}ms` },
      ]
    : []

  return (
    <div className="st-section sidebar-section">
      <div className="st-toggle">
        <h3>Stress Test</h3>
      </div>

      <div className="st-body">

        <div className="st-form">
            {methodSelector}
            <div className="st-form-row">
              <span className="st-label">Base URL</span>
              <input
                className="st-input"
                type="text"
                placeholder="http://localhost:8000"
                value={baseUrl}
                onChange={(e) => setBaseUrl(e.target.value)}
              />
            </div>

            <div className="st-docker-hint">
              Brain sends requests from its server. Use the application's loopback address there,
              such as <code>http://localhost:8000</code>.
            </div>

            <div className="st-form-row">
              <span className="st-label">Target</span>
              <span className="st-uri-preview">
                <span className="st-method-badge">{method.toUpperCase()}</span>
                {uriParams.length > 0 ? buildUri(uri, routeParams) : uri}
              </span>
            </div>

            {uriParams.length > 0 && (
              <div className="st-form-col">
                <span className="st-label">Route Params</span>
                {uriParams.map(({ name, optional }) => (
                  <div key={name} className="st-form-row" style={{ marginTop: 4 }}>
                    <span className="st-label" style={{ minWidth: 80 }}>
                      {name}{optional ? ' (opt)' : ''}
                    </span>
                    <input
                      className="st-input"
                      type="text"
                      placeholder={optional ? 'optional' : 'required'}
                      value={parameterValue(routeParams, name)}
                      onChange={(e) =>
                        setRouteParams((prev) => ({ ...prev, [name]: e.target.value }))
                      }
                    />
                  </div>
                ))}
              </div>
            )}

            <div className="st-form-row">
              <span className="st-label">Requests</span>
              <input
                className="st-input st-input--short"
                type="number"
                min={1}
                max={200}
                value={count}
                onChange={(e) => setCount(Math.max(1, Math.min(200, parseInt(e.target.value) || 1)))}
              />
              <span className="st-label" style={{ minWidth: 'auto', marginLeft: 8 }}>Concurrency</span>
              <input
                className="st-input st-input--short"
                type="number"
                min={1}
                max={20}
                value={concurrency}
                onChange={(e) => setConcurrency(Math.max(1, Math.min(20, parseInt(e.target.value) || 1)))}
              />
            </div>

            <div className="st-form-row">
              <span className="st-label">Timeout (s)</span>
              <input
                className="st-input st-input--short"
                type="number"
                min={1}
                max={30}
                value={timeout}
                onChange={(e) => setTimeout_(Math.max(1, Math.min(30, parseInt(e.target.value) || 10)))}
              />
            </div>

            {CSRF_METHODS.has(method.toUpperCase()) && (
              <div className="st-form-row">
                <span className="st-label">CSRF Token</span>
                <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer', fontSize: 13 }}>
                  <input
                    type="checkbox"
                    checked={includeCsrf}
                    onChange={(e) => setIncludeCsrf(e.target.checked)}
                  />
                  Auto-inject from session
                </label>
              </div>
            )}

            {BODY_METHODS.has(method.toUpperCase()) && (
              <div className="st-form-row">
                <span className="st-label">Body Format</span>
                <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer', fontSize: 13 }}>
                  <input
                    type="checkbox"
                    checked={sendAsFormData}
                    onChange={(e) => setSendAsFormData(e.target.checked)}
                  />
                  Form data (application/x-www-form-urlencoded)
                </label>
              </div>
            )}

            <div className="st-form-col">
              <span className="st-label">Headers</span>
              <textarea
                className="st-textarea"
                rows={3}
                placeholder={'Authorization: Bearer token\nAccept: application/json'}
                value={headersRaw}
                onChange={(e) => setHeadersRaw(e.target.value)}
              />
            </div>

            {BODY_METHODS.has(method.toUpperCase()) && (
              <div className="st-form-col">
                <span className="st-label">{sendAsFormData ? 'Body (JSON → form)' : 'Body (JSON)'}</span>
                <textarea
                  className="st-textarea"
                  rows={4}
                  placeholder="{}"
                  value={body}
                  onChange={(e) => setBody(e.target.value)}
                />
              </div>
            )}

            <button
              className="st-run-btn"
              onClick={handleRun}
              disabled={running}
            >
              {running ? `⏳ Running… ${pollCount > 0 ? `(${pollCount}s)` : ''}` : '▶ Run Stress Test'}
            </button>

            {lastRunLabel && (
              <span className="st-last-run st-last-run--form">Last run: {lastRunLabel}</span>
            )}

          {error && (
            <div className="st-error-box">
              {error}
            </div>
          )}

          {result && (
            <div className="st-results">
              <div className="st-metrics-grid">
                {metrics.map((m) => (
                  <div key={m.label} className="st-metric">
                    <div className="st-metric-value">{m.value}</div>
                    <div className="st-metric-label">{m.label}</div>
                  </div>
                ))}
              </div>

              {Object.keys(result.statusDistribution).length > 0 && (
                <div className="st-dist">
                  <div className="st-dist-title">Status Distribution</div>
                  {Object.entries(result.statusDistribution)
                    .sort(([a], [b]) => parseInt(a) - parseInt(b))
                    .map(([code, cnt]) => (
                      <div key={code} className="st-dist-row">
                        <span className="st-dist-label">{code === '0' ? 'err' : code}</span>
                        <div className="st-dist-bar-wrap">
                          <div
                            className="st-dist-bar"
                            style={{
                              width: `${(cnt / result.total) * 100}%`,
                              background: statusColor(code),
                            }}
                          />
                        </div>
                        <span className="st-dist-count">{cnt}</span>
                      </div>
                    ))}
                </div>
              )}

              {result.errors.length > 0 && (
                <div className="st-error-box" style={{ marginTop: 8 }}>
                  {result.errors.map((e, i) => (
                    <div key={i}>{e}</div>
                  ))}
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
