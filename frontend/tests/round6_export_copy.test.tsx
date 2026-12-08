import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { ExportModal } from '../src/components/ExportModal'

const clipboardDescriptor = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
const commandDescriptor = Object.getOwnPropertyDescriptor(document, 'execCommand')
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  if (clipboardDescriptor) Object.defineProperty(navigator, 'clipboard', clipboardDescriptor)
  else Reflect.deleteProperty(navigator, 'clipboard')
  if (commandDescriptor) Object.defineProperty(document, 'execCommand', commandDescriptor)
  else Reflect.deleteProperty(document, 'execCommand')
})

for (const fallback of [false, true, undefined]) {
  test(`export reports clipboard success only when copying succeeds (fallback ${String(fallback)})`, async () => {
    vi.useFakeTimers()
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: vi.fn().mockRejectedValue(new Error('Denied')) } })
    Object.defineProperty(document, 'execCommand', { configurable: true, value: fallback === undefined ? undefined : vi.fn(() => fallback) })
    const ui = render(<ExportModal mermaidCode="flowchart TD\nA --> B" filename="diagram.mmd" title="Diagram" onClose={() => {}} />)
    await act(async () => fireEvent.click(ui.getByRole('button', { name: /Copy Code/ })))
    if (fallback) expect(ui.getByRole('button', { name: /Copied/ })).toBeDefined()
    else {
      expect(ui.queryByRole('button', { name: /Copied/ })).toBeNull()
      expect(ui.getByRole('alert').textContent).toContain('Copy failed')
    }
    await act(async () => vi.runAllTimers())
  })
}
