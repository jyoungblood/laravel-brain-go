import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { StressTestPanel } from '../src/components/StressTestPanel'
import { stressCacheKey } from '../src/utils/stressCache'

afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); localStorage.clear() })

test('a missing stress job stops polling and clears its saved job ID', async () => {
  vi.useFakeTimers()
  const fetcher = vi.fn(async (_url: string, options?: RequestInit) => options?.method === 'POST'
    ? { ok: true, json: async () => ({ jobId: 'lost-job' }) }
    : { ok: false, status: 404, json: async () => ({ error: 'Job not found' }) })
  vi.stubGlobal('fetch', fetcher)
  const ui = render(<StressTestPanel method="GET" uri="/missing-job" selectedId="missing-job" theme="dark" onStressChange={() => {}} />)
  await act(async () => fireEvent.click(ui.getByRole('button', { name: /Run Stress Test/ })))
  await act(async () => vi.advanceTimersByTimeAsync(1000))
  expect(ui.getByText('Job not found')).toBeDefined()
  expect((ui.getByRole('button', { name: /Run Stress Test/ }) as HTMLButtonElement).disabled).toBe(false)
  expect(JSON.parse(localStorage.getItem(stressCacheKey('missing-job', 'GET', '/missing-job'))!).jobId).toBeNull()
  await act(async () => vi.advanceTimersByTimeAsync(5000))
  expect(fetcher).toHaveBeenCalledTimes(2)
})

test('an unmounted stress poll cannot clear a newer route animation', async () => {
  vi.useFakeTimers()
  vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({ jobId: 'old-job' }) })))
  const changed = vi.fn()
  const ui = render(<StressTestPanel method="GET" uri="/old-job" selectedId="old" theme="dark" onStressChange={changed} />)
  await act(async () => fireEvent.click(ui.getByRole('button', { name: /Run Stress Test/ })))
  expect(changed).toHaveBeenLastCalledWith('old')
  ui.unmount()
  changed('new')
  await act(async () => vi.advanceTimersByTimeAsync(1000))
  expect(changed).toHaveBeenLastCalledWith('new')
})

test('non-JSON HTTP errors stop stress polling', async () => {
  vi.useFakeTimers()
  const fetcher = vi.fn(async (_url: string, options?: RequestInit) => options?.method === 'POST'
    ? { ok: true, json: async () => ({ jobId: 'html-error' }) }
    : { ok: false, status: 502, json: async () => { throw new SyntaxError('not JSON') } })
  vi.stubGlobal('fetch', fetcher)
  const ui = render(<StressTestPanel method="GET" uri="/html-error" selectedId="html-error" theme="dark" onStressChange={() => {}} />)
  await act(async () => fireEvent.click(ui.getByRole('button', { name: /Run Stress Test/ })))
  await act(async () => vi.advanceTimersByTimeAsync(1000))
  expect(ui.getByText('Request failed (502)')).toBeDefined()
})

test('user content type overrides form defaults case-insensitively', async () => {
  const fetcher = vi.fn(async () => ({ ok: false, status: 400, json: async () => ({ error: 'fixture end' }) }))
  vi.stubGlobal('fetch', fetcher)
  const ui = render(<StressTestPanel method="POST" uri="/headers" selectedId="headers" theme="dark" onStressChange={() => {}} />)
  fireEvent.change(ui.getByPlaceholderText(/Authorization: Bearer token/), { target: { value: 'content-type: application/json' } })
  await act(async () => fireEvent.click(ui.getByRole('button', { name: /Run Stress Test/ })))
  const request = JSON.parse((fetcher.mock.calls[0] as unknown as [string, RequestInit])[1].body as string)
  const types = Object.entries(request.headers).filter(([key]) => key.toLowerCase() === 'content-type')
  expect(types).toHaveLength(1)
  expect(types[0][1]).toBe('application/json')
})

test('multi-method routes send one selected HTTP verb', async () => {
  const fetcher = vi.fn<typeof fetch>(async () => new Response(JSON.stringify({ error: 'fixture end' }), { status: 400 }))
  vi.stubGlobal('fetch', fetcher)
  const ui = render(<StressTestPanel method="GET|POST" uri="/multi-verb" selectedId="multi-verb" theme="dark" onStressChange={() => {}} />)
  await act(async () => fireEvent.click(ui.getByRole('button', { name: /Run Stress Test/ })))
  expect(JSON.parse(fetcher.mock.calls[0][1]!.body as string).method).toBe('GET')
  fireEvent.change(ui.getByRole('combobox', { name: 'HTTP method' }), { target: { value: 'POST' } })
  await act(async () => fireEvent.click(ui.getByRole('button', { name: /Run Stress Test/ })))
  expect(JSON.parse(fetcher.mock.calls[1][1]!.body as string).method).toBe('POST')
  expect(ui.getByPlaceholderText('{}')).toBeDefined()
})

test('the route inspector preserves a literal pipe in an explicit HTTP method', async () => {
  const { Sidebar } = await import('../src/components/Sidebar')
  const fetcher = vi.fn<typeof fetch>(async () => new Response(JSON.stringify({ error: 'fixture end' }), { status: 400 }))
  vi.stubGlobal('fetch', fetcher)
  const ui = render(<Sidebar selectedId="custom-method" graphData={{ meta: { project: 'fixture', analyzedAt: '', nodeCount: 1, edgeCount: 0 }, nodes: [{ id: 'custom-method', type: 'route', label: 'CUSTOM|VERB /pipe', data: { method: 'CUSTOM|VERB', httpMethods: ['CUSTOM|VERB'], uri: '/pipe' } }], edges: [] }} theme="dark" onClose={() => {}} onStressChange={() => {}} />)
  fireEvent.click(ui.getByRole('button', { name: 'Stress' }))
  expect(ui.queryByRole('combobox', { name: 'HTTP method' })).toBeNull()
  await act(async () => fireEvent.click(ui.getByRole('button', { name: /Run Stress Test/ })))
  expect(JSON.parse(fetcher.mock.calls[0][1]!.body as string).method).toBe('CUSTOM|VERB')
})
