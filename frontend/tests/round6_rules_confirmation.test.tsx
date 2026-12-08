import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { AiRulesModal } from '../src/components/AiRulesModal'

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

for (const change of ['checkbox', 'all', 'none']) {
  test(`changing rules targets with ${change} invalidates the previous overwrite confirmation`, async () => {
    const requests: { targets: string[]; force: boolean }[] = []
    vi.stubGlobal('fetch', vi.fn(async (_url: string, options: RequestInit) => {
      const body = JSON.parse(options.body as string)
      requests.push(body)
      return { ok: false, status: 409, json: async () => ({ existing: [{ target: body.targets[0], path: body.targets[0] + '.md' }] }) }
    }))
    const ui = render(<AiRulesModal onClose={() => {}} />)
    fireEvent.click(ui.getByRole('button', { name: 'None' }))
    fireEvent.click(ui.getAllByRole('checkbox')[0])
    await act(async () => fireEvent.click(ui.getByRole('button', { name: 'Generate 1 File' })))
    expect(ui.getByRole('button', { name: 'Overwrite' })).toBeDefined()
    if (change === 'checkbox') fireEvent.click(ui.getAllByRole('checkbox')[1])
    else fireEvent.click(ui.getByRole('button', { name: change === 'all' ? 'All' : 'None' }))
    expect(ui.queryByRole('button', { name: 'Overwrite' })).toBeNull()
    if (change !== 'none') {
      await act(async () => fireEvent.click(ui.getByRole('button', { name: /Generate \d+ Files/ })))
      expect(requests.at(-1)?.force).toBe(false)
      expect(requests.at(-1)?.targets.length).toBe(change === 'all' ? 8 : 2)
    }
  })
}

test('rules selection controls remain frozen while generating the selected targets', async () => {
  let resolve!: (response: unknown) => void
  vi.stubGlobal('fetch', vi.fn(() => new Promise(r => { resolve = r })))
  const ui = render(<AiRulesModal onClose={() => {}} />)
  fireEvent.click(ui.getByRole('button', { name: 'Generate 8 Files' }))
  fireEvent.click(ui.getByRole('button', { name: 'None' }))
  expect(ui.getAllByRole('checkbox').every(input => (input as HTMLInputElement).checked)).toBe(true)
  await act(async () => resolve({ ok: true, json: async () => ({ results: [] }) }))
})
