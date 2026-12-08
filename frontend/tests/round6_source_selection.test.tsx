import { cleanup, render, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { SourceView } from '../src/components/SourceView'

vi.mock('../src/components/FileHistoryView', () => ({ FileHistoryView: () => null }))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  delete (HTMLElement.prototype as { scrollIntoView?: unknown }).scrollIntoView
})

test('selecting another method in the same file scrolls to its source line', async () => {
  const scrolled: string[] = []
  Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: function (this: HTMLElement) { scrolled.push(this.textContent ?? '') } })
  const fetcher = vi.fn(async () => ({ ok: true, json: async () => ({ content: 'func First() {}\nfunc Second() {}' }) }))
  vi.stubGlobal('fetch', fetcher)
  const ui = render(<SourceView filePath="service.go" highlightLine={1} theme="dark" />)
  await waitFor(() => expect(scrolled.at(-1)).toContain('First'))
  ui.rerender(<SourceView filePath="service.go" highlightLine={2} theme="dark" />)
  await waitFor(() => expect(scrolled.at(-1)).toContain('Second'))
  expect(fetcher).toHaveBeenCalledTimes(1)
})
