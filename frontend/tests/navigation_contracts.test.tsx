import { act, cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import App from '../src/App'
import type { GraphData, TabEntry } from '../src/types/graph'

// Keep real App state, hooks and fetches; replace canvas-heavy presentation.
vi.mock('../src/components/GraphView', () => ({ GraphView: () => <div>Graph loaded</div> }))
vi.mock('../src/components/Sidebar', () => ({ Sidebar: ({ selectedId }: { selectedId: string }) => <div>Inspector {selectedId}</div> }))
vi.mock('../src/components/LeftSidebar', () => ({ LeftSidebar: ({ tabs, onSelect }: { tabs: TabEntry[]; onSelect: (tab: TabEntry) => void }) => <div>{tabs.map(tab => <button key={tab.id} onClick={() => onSelect(tab)}>{tab.label}</button>)}</div> }))
vi.mock('../src/components/Toolbar', () => ({ Toolbar: () => null }))
vi.mock('../src/components/AnalysisNotes', () => ({ AnalysisNotes: () => null }))

const tab = { id: 'route', label: 'GET /route', file: 'route.json', routeCount: 1, nodeCount: 1, edgeCount: 0 }
const graph: GraphData = { meta: { project: 'fixture', analyzedAt: '', nodeCount: 1, edgeCount: 0 }, nodes: [{ id: 'route-node', label: 'GET /route', type: 'route', data: {} }], edges: [] }
function setup(failFirst = false) {
  let graphRequests = 0
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('.graph-manifest.json')) return { ok: true, json: async () => ({ tabs: [tab] }) }
    graphRequests++
    return { ok: !failFirst || graphRequests > 1, status: 503, json: async () => graph }
  }))
  return { ...render(<App />), graphRequests: () => graphRequests }
}
afterEach(() => { cleanup(); vi.unstubAllGlobals(); localStorage.clear(); window.history.replaceState({}, '', '/') })

test('a failed selected tab retries through the actual application', async () => {
  const ui = setup(true)
  fireEvent.click(await ui.findByRole('button', { name: tab.label }))
  await ui.findByText('Error: HTTP 503')
  fireEvent.click(ui.getByRole('button', { name: tab.label }))
  await waitFor(() => expect(ui.graphRequests()).toBe(2))
  await ui.findByText('Graph loaded')
})

test('browser history returning to no tab clears the graph and inspector', async () => {
  const ui = setup()
  fireEvent.click(await ui.findByRole('button', { name: tab.label }))
  await ui.findByText('Graph loaded')
  expect(ui.getByText('Inspector route-node')).toBeDefined()
  await act(async () => {
    window.history.replaceState({}, '', '/')
    window.dispatchEvent(new PopStateEvent('popstate'))
  })
  expect(ui.queryByText('Graph loaded')).toBeNull()
  expect(ui.queryByText('Inspector route-node')).toBeNull()
  expect(ui.getByText('Select a route to explore')).toBeDefined()
})
