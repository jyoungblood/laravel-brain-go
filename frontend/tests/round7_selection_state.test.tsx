import { act, cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import App from '../src/App'
import type { TabEntry } from '../src/types/graph'

// Exercise real App, Toolbar and SVG GraphView; only unrelated inspector and
// navigation presentation are replaced. No browser/canvas implementation needed.
vi.mock('../src/components/Sidebar', () => ({ Sidebar: ({ selectedId, onClose }: { selectedId: string; onClose: () => void }) => <div>Inspector {selectedId}<button onClick={onClose}>Close inspector</button></div> }))
vi.mock('../src/components/AnalysisNotes', () => ({ AnalysisNotes: () => null }))
vi.mock('../src/components/LeftSidebar', () => ({ LeftSidebar: ({ tabs, onSelect, onNodeSelect }: { tabs: TabEntry[]; onSelect: (tab: TabEntry) => void; onNodeSelect: (id: string) => void }) => <div>{tabs.map(tab => <button key={tab.id} onClick={() => onSelect(tab)}>{tab.label}</button>)}<button onClick={() => onNodeSelect('second')}>Select second</button></div> }))

afterEach(() => { cleanup(); vi.unstubAllGlobals(); localStorage.clear(); window.history.replaceState({}, '', '/') })

function setup() {
  vi.stubGlobal('requestAnimationFrame', vi.fn(() => 1))
  vi.stubGlobal('cancelAnimationFrame', vi.fn())
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  const tabs = ['a', 'b'].map(id => ({ id, label: `GET /${id}`, file: `${id}.json`, routeCount: 1, nodeCount: 2, edgeCount: 1 }))
  const graph = { meta: { project: 'fixture', analyzedAt: '', nodeCount: 2, edgeCount: 1 }, nodes: [
    { id: 'first', label: 'First', type: 'route', data: { file: 'routes/web.go' } },
    { id: 'second', label: 'Second', type: 'service', data: { file: 'app/services/second.go' } },
  ], edges: [{ id: 'edge', source: 'first', target: 'second', type: 'calls', label: 'calls' }] }
  vi.stubGlobal('fetch', vi.fn(async (url: string) => ({ ok: true, json: async () => url.endsWith('.graph-manifest.json') ? { tabs } : graph })))
  return render(<App />)
}

test('inspector selection and SVG selection stay in sync for external selection and close', async () => {
  const ui = setup()
  fireEvent.click(await ui.findByRole('button', { name: 'GET /a' }))
  await ui.findByText('Inspector first')
  const node = (label: string) => [...ui.container.querySelectorAll('.g-node')].find(element => element.textContent?.includes(label))!
  fireEvent.click(node('First'))
  expect(node('First').querySelector('rect[stroke-width="6"]')).not.toBeNull()
  fireEvent.click(ui.getByRole('button', { name: 'Select second' }))
  expect(ui.getByText('Inspector second')).toBeDefined()
  expect(node('Second').querySelector('rect[stroke-width="6"]')).not.toBeNull()
  expect(node('First').querySelector('rect[stroke-width="6"]')).toBeNull()
  fireEvent.click(ui.getByRole('button', { name: 'Close inspector' }))
  expect(ui.container.querySelector('.g-node rect[stroke-width="6"]')).toBeNull()
})

test('tab navigation clears both the search input and applied graph query', async () => {
  const ui = setup()
  fireEvent.click(await ui.findByRole('button', { name: 'GET /a' }))
  await ui.findByText('Inspector first')
  const input = ui.getByPlaceholderText('Search routes, nodes, files…') as HTMLInputElement
  fireEvent.change(input, { target: { value: 'First' } })
  await waitFor(() => expect([...ui.container.querySelectorAll('.g-node')].find(element => element.textContent?.includes('Second'))?.getAttribute('opacity')).toBe('0.07'))
  await act(async () => fireEvent.click(ui.getByRole('button', { name: 'GET /b' })))
  expect(input.value).toBe('')
  for (const node of ui.container.querySelectorAll('.g-node')) expect(node.getAttribute('opacity')).toBe('1')
})


test('a pending search debounce cannot reappear after navigating or returning through history', async () => {
  const ui = setup()
  fireEvent.click(await ui.findByRole('button', { name: 'GET /a' }))
  await ui.findByText('Inspector first')
  const input = ui.getByPlaceholderText('Search routes, nodes, files…') as HTMLInputElement
  fireEvent.change(input, { target: { value: 'Second' } })
  await act(async () => fireEvent.click(ui.getByRole('button', { name: 'GET /b' })))
  await act(async () => { await new Promise(resolve => setTimeout(resolve, 300)) })
  expect(input.value).toBe('')
  for (const node of ui.container.querySelectorAll('.g-node')) expect(node.getAttribute('opacity')).toBe('1')
  fireEvent.change(input, { target: { value: 'First' } })
  await act(async () => {
    window.history.replaceState({}, '', '/?tab=a')
    window.dispatchEvent(new PopStateEvent('popstate'))
  })
  await act(async () => { await new Promise(resolve => setTimeout(resolve, 300)) })
  expect(input.value).toBe('')
  for (const node of ui.container.querySelectorAll('.g-node')) expect(node.getAttribute('opacity')).toBe('1')
})


test('the advertised file search matches source paths and trims pasted whitespace', async () => {
  const ui = setup()
  fireEvent.click(await ui.findByRole('button', { name: 'GET /a' }))
  await ui.findByText('Inspector first')
  const input = ui.getByPlaceholderText('Search routes, nodes, files…')
  fireEvent.change(input, { target: { value: ' services/second.go ' } })
  const node = (label: string) => [...ui.container.querySelectorAll('.g-node')].find(element => element.textContent?.includes(label))!
  await waitFor(() => expect(node('First').getAttribute('opacity')).toBe('0.07'))
  expect(node('Second').getAttribute('opacity')).toBe('1')
})
