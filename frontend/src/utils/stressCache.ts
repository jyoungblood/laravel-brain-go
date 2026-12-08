import type { StressTestResult } from '../types/graph'

export interface RouteCache {
  result: StressTestResult | null
  error: string | null
  baseUrl: string
  count: number
  concurrency: number
  headersRaw: string
  body: string
  timeout: number
  jobId: string | null
  savedAt: number
  routeParams: Record<string, string>
  includeCsrf: boolean
  sendAsFormData: boolean
}

const routeCache = new Map<string, RouteCache>()

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}
function finite(value: unknown): value is number { return typeof value === 'number' && Number.isFinite(value) }
function nullableString(value: unknown) { return value === null || typeof value === 'string' }
function validResult(value: unknown): value is StressTestResult {
  if (!record(value) || !record(value.timing) || !record(value.statusDistribution)) return false
  return ['total', 'succeeded', 'failed', 'successRate', 'errorRate', 'throughput', 'wallTimeMs'].every(key => finite(value[key])) &&
    ['min', 'max', 'avg', 'p50', 'p95', 'p99'].every(key => finite((value.timing as Record<string, unknown>)[key])) &&
    Object.values(value.statusDistribution).every(finite) && Array.isArray(value.errors) && value.errors.every(error => typeof error === 'string')
}
function validCache(value: unknown): value is RouteCache {
  if (!record(value) || !record(value.routeParams)) return false
  return (value.result === null || validResult(value.result)) && nullableString(value.error) && nullableString(value.jobId) &&
    ['baseUrl', 'headersRaw', 'body'].every(key => typeof value[key] === 'string') &&
    ['count', 'concurrency', 'timeout', 'savedAt'].every(key => finite(value[key])) &&
    Object.values(value.routeParams).every(param => typeof param === 'string') &&
    typeof value.includeCsrf === 'boolean' && typeof value.sendAsFormData === 'boolean'
}

export function stressCacheKey(selectedId: string, method: string, uri: string): string {
  const mount = window.location.pathname.split('/_laravel-brain')[0]
  return 'lb_st_v2_' + JSON.stringify([window.location.origin, mount, selectedId, method, uri])
}

export function loadCache(key: string): RouteCache | undefined {
  const mem = routeCache.get(key)
  if (mem) return mem
  try {
    const raw = localStorage.getItem(key)
    if (raw) {
      const parsed: unknown = JSON.parse(raw)
      if (!validCache(parsed)) return undefined
      routeCache.set(key, parsed)
      return parsed
    }
  } catch { /* Storage may be unavailable in a restricted browser session. */ }
  return undefined
}

export function saveCache(key: string, data: Omit<RouteCache, 'savedAt'>, completed = false) {
  const previous = routeCache.get(key)
  const entry: RouteCache = { ...data, savedAt: completed ? Date.now() : previous?.savedAt ?? Date.now() }
  routeCache.set(key, entry)
  try { localStorage.setItem(key, JSON.stringify(entry)) } catch { /* Keep the in-memory cache. */ }
}
