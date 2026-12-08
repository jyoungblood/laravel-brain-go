import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { StressTestPanel } from '../src/components/StressTestPanel'
import { stressCacheKey } from '../src/utils/stressCache'

afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); localStorage.clear(); window.history.replaceState({}, '', '/') })
const panel = (uri: string, selectedId = uri) => <StressTestPanel method="GET" uri={uri} selectedId={selectedId} theme="dark" onStressChange={() => {}} />
const result = { total: 1, succeeded: 1, failed: 0, successRate: 100, errorRate: 0, throughput: 1, timing: { min: 1, max: 1, avg: 1, p50: 1, p95: 1, p99: 1 }, statusDistribution: { 200: 1 }, errors: [], wallTimeMs: 1 }

test('malformed saved stress data cannot crash the inspector', () => {
  const uri = '/round5/corrupt'
  localStorage.setItem(stressCacheKey(uri, 'GET', uri), JSON.stringify({ result: {}, routeParams: 42, baseUrl: 17 }))
  const ui = render(panel(uri))
  expect(ui.getByRole('button', { name: /Run Stress Test/ })).toBeDefined()
})

test('distinct routes sharing method and URI do not share stress configuration', () => {
  const first = render(panel('/round5/shared', 'domain-a'))
  fireEvent.change(first.getAllByRole('spinbutton')[0], { target: { value: '73' } })
  first.unmount()
  const second = render(panel('/round5/shared', 'domain-b'))
  expect((second.getAllByRole('spinbutton')[0] as HTMLInputElement).value).toBe('10')
})

test('distinct viewer mounts do not share stress configuration', () => {
  window.history.replaceState({}, '', '/first/_laravel-brain/')
  const first = render(panel('/round5/mount'))
  fireEvent.change(first.getAllByRole('spinbutton')[0], { target: { value: '73' } })
  first.unmount()
  window.history.replaceState({}, '', '/second/_laravel-brain/')
  const second = render(panel('/round5/mount'))
  expect((second.getAllByRole('spinbutton')[0] as HTMLInputElement).value).toBe('10')
})

test('a pending job resumes only for its own route and preserves its target URL', async () => {
  vi.useFakeTimers()
  const fetcher = vi.fn(async (_url: string, options?: RequestInit) => options?.method === 'POST'
    ? { ok: true, json: async () => ({ jobId: 'round5-resume' }) }
    : { ok: true, json: async () => ({ status: 'done', result }) })
  vi.stubGlobal('fetch', fetcher)
  const first = render(panel('/round5/resume', 'first'))
  fireEvent.change(first.getByPlaceholderText('http://localhost:8000'), { target: { value: 'http://127.0.0.1:9000' } })
  await act(async () => fireEvent.click(first.getByRole('button', { name: /Run Stress Test/ })))
  first.unmount()
  const unrelated = render(panel('/round5/resume', 'second'))
  await act(async () => vi.advanceTimersByTimeAsync(1000))
  expect(fetcher).toHaveBeenCalledTimes(1)
  unrelated.unmount()
  const resumed = render(panel('/round5/resume', 'first'))
  expect((resumed.getByPlaceholderText('http://localhost:8000') as HTMLInputElement).value).toBe('http://127.0.0.1:9000')
  await act(async () => vi.advanceTimersByTimeAsync(1000))
  expect(fetcher).toHaveBeenCalledTimes(2)
  expect(fetcher.mock.calls[1][0]).toContain('/api/stress-test/round5-resume')
  expect(resumed.getByText('100%')).toBeDefined()
})

test('returning to a stress form preserves its selected application URL', () => {
  const first = render(panel('/round5/base'))
  fireEvent.change(first.getByPlaceholderText('http://localhost:8000'), { target: { value: 'http://127.0.0.1:9000' } })
  first.unmount()
  const restored = render(panel('/round5/base'))
  expect((restored.getByPlaceholderText('http://localhost:8000') as HTMLInputElement).value).toBe('http://127.0.0.1:9000')
})

test('reopening results does not reset the last run timestamp', async () => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-12-07T12:00:00Z'))
  vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => result })))
  const first = render(panel('/round5/time'))
  await act(async () => fireEvent.click(first.getByRole('button', { name: /Run Stress Test/ })))
  vi.setSystemTime(new Date('2026-12-07T12:02:00Z'))
  first.unmount()
  const restored = render(panel('/round5/time'))
  expect(restored.getByText('Last run: 2m ago')).toBeDefined()
})

test.each(['/round5/{constructor}', '/round5/{toString}', '/round5/{__proto__}'])('native wildcard name %s renders without inherited object properties', uri => {
  const ui = render(panel(uri))
  expect((ui.getByPlaceholderText('required') as HTMLInputElement).value).toBe('')
})

test('native catch-all parameters stay required and preserve path segments', async () => {
  const fetcher = vi.fn<typeof fetch>(async () => new Response(JSON.stringify({ error: 'test stopped after submit' }), { status: 400 }))
  vi.stubGlobal('fetch', fetcher)
  const ui = render(panel('/round5/files/{path...}'))
  await act(async () => fireEvent.click(ui.getByRole('button', { name: /Run Stress Test/ })))
  expect(fetcher).not.toHaveBeenCalled()
  fireEvent.change(ui.getByPlaceholderText('required'), { target: { value: 'a/b' } })
  await act(async () => fireEvent.click(ui.getByRole('button', { name: /Run Stress Test/ })))
  expect(fetcher).toHaveBeenCalledTimes(1)
  expect(JSON.parse(fetcher.mock.calls[0][1]!.body as string).url).toBe(window.location.origin + '/round5/files/a/b')
})
