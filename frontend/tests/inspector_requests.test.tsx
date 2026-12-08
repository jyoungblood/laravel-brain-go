import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { useFileSource } from '../src/hooks/useFileSource'
import { useFileHistory } from '../src/hooks/useFileHistory'
import { useMethodFlow } from '../src/hooks/useMethodFlow'
import { useNodeUsages } from '../src/hooks/useNodeUsages'

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

const cases = [
  { name: 'source', useHook(key: string | null) { const { content, ...state } = useFileSource(key); return { ...state, value: content } }, body: (value: string) => ({ content: value }) },
  { name: 'history', useHook(key: string | null) { const { data, ...state } = useFileHistory(key); return { ...state, value: data?.subject ?? null } }, body: (value: string) => ({ history: { subject: value } }) },
  { name: 'usages', useHook(key: string | null) { const { data, ...state } = useNodeUsages(key); return { ...state, value: data?.nodeId ?? null } }, body: (value: string) => ({ nodeId: value }) },
  { name: 'method flow', useHook(key: string | null) { const { data, ...state } = useMethodFlow(key, key ? 'Run' : null); return { ...state, value: data?.declaringFqcn ?? null } }, body: (value: string) => ({ flowSteps: [], declaringFqcn: value }) },
]

for (const sample of cases) {
  test(`${sample.name} ignores stale failures while the current request is pending`, async () => {
    const pending: Array<{ resolve: (value: unknown) => void, reject: (error: Error) => void }> = []
    vi.stubGlobal('fetch', vi.fn(() => new Promise((resolve, reject) => pending.push({ resolve, reject }))))
    const { result, rerender } = renderHook(({ key }) => sample.useHook(key), { initialProps: { key: 'first' } })
    expect(result.current.loading).toBe(true)
    rerender({ key: 'second' })
    await act(async () => { pending[0].reject(new Error('old failure')) })
    expect(result.current.error).toBeNull()
    expect(result.current.loading).toBe(true)
    await act(async () => { pending[1].resolve({ ok: true, json: async () => sample.body('second') }) })
    expect(result.current.value).toBe('second')
    expect(result.current.loading).toBe(false)
  })

  test(`${sample.name} keeps the latest selection when responses arrive backwards`, async () => {
    const pending: Array<(value: unknown) => void> = []
    vi.stubGlobal('fetch', vi.fn(() => new Promise(resolve => pending.push(resolve))))
    const { result, rerender } = renderHook(({ key }) => sample.useHook(key), { initialProps: { key: 'first' as string | null } })
    rerender({ key: 'second' })
    await act(async () => { pending[1]({ ok: true, json: async () => sample.body('second') }) })
    expect(result.current.value).toBe('second')
    await act(async () => { pending[0]({ ok: true, json: async () => sample.body('first') }) })
    expect(result.current.value).toBe('second')
    expect(result.current.loading).toBe(false)
    expect(result.current.error).toBeNull()
  })

  test(`${sample.name} discards requests after deselection`, async () => {
    let finish!: (value: unknown) => void
    vi.stubGlobal('fetch', vi.fn(() => new Promise(resolve => { finish = resolve })))
    const { result, rerender } = renderHook(({ key }) => sample.useHook(key), { initialProps: { key: 'first' as string | null } })
    rerender({ key: null })
    await act(async () => { finish({ ok: true, json: async () => sample.body('first') }) })
    expect(result.current.value).toBeNull()
    expect(result.current.loading).toBe(false)
    expect(result.current.error).toBeNull()
  })
}
