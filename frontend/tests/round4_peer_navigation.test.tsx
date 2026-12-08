import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import App from '../src/App'
import type { GraphData, TabEntry } from '../src/types/graph'

vi.mock('../src/components/GraphView', () => ({ GraphView: () => <div>Graph loaded</div> }))
vi.mock('../src/components/Sidebar', () => ({ Sidebar: ({ selectedId }: { selectedId: string }) => <div>Inspector {selectedId}</div> }))
vi.mock('../src/components/LeftSidebar', () => ({ LeftSidebar: ({ tabs, onSelect }: { tabs: TabEntry[]; onSelect: (tab: TabEntry) => void }) => <div>{tabs.map(tab => <button key={tab.id} onClick={() => onSelect(tab)}>{tab.label}</button>)}</div> }))
vi.mock('../src/components/Toolbar', () => ({ Toolbar: () => null }))
vi.mock('../src/components/AnalysisNotes', () => ({ AnalysisNotes: () => null }))

afterEach(() => { cleanup(); vi.unstubAllGlobals(); localStorage.clear(); window.history.replaceState({}, '', '/') })

test('returning to a cached tab while another loads restores its route inspector', async () => {
  const tabs = ['a', 'b'].map(id => ({ id, label: `GET /${id}`, file: `${id}.json`, routeCount: 1, nodeCount: 1, edgeCount: 0 }))
  const graph: GraphData = { meta: { project: 'fixture', analyzedAt: '', nodeCount: 1, edgeCount: 0 }, nodes: [{ id: 'route-a', label: 'GET /a', type: 'route', data: {} }], edges: [] }
  vi.stubGlobal('fetch', vi.fn((url: string) => {
    if (url.endsWith('.graph-manifest.json')) return Promise.resolve({ ok: true, json: async () => ({ tabs }) })
    if (url.endsWith('a.json')) return Promise.resolve({ ok: true, json: async () => graph })
    return new Promise(() => {})
  }))
  const ui = render(<App />)
  fireEvent.click(await ui.findByRole('button', { name: 'GET /a' }))
  await ui.findByText('Inspector route-a')
  await act(async () => fireEvent.click(ui.getByRole('button', { name: 'GET /b' })))
  await act(async () => fireEvent.click(ui.getByRole('button', { name: 'GET /a' })))
  expect(ui.getByText('Inspector route-a')).toBeDefined()
})
