import { afterEach, expect, test, vi } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { render, cleanup, fireEvent } from '@testing-library/react'
import { renderToStaticMarkup } from 'react-dom/server'
import { Sidebar } from '../src/components/Sidebar'
import { buildSequenceDiagram } from '../src/utils/sequenceUtils'
import { membershipsOf } from '../src/utils/graphRegions'
import type { GraphData } from '../src/types/graph'

const snapshot = JSON.parse(readFileSync(resolve(process.cwd(), '../artifacts/lifecycle.json'), 'utf8'))
const graph: GraphData = snapshot.graph
const noop = () => {}
afterEach(() => { cleanup(); vi.unstubAllGlobals() })
test('every generated node renders in the upstream inspector in both themes', () => {
  for (const theme of ['dark', 'light'] as const) {
    for (const node of graph.nodes) {
      const html = renderToStaticMarkup(<Sidebar selectedId={node.id} graphData={graph} theme={theme} onClose={noop} onStressChange={noop} />)
      expect(html.length, `${theme}: ${node.id}`).toBeGreaterThan(0)
    }
  }
})
test('Go source inspection sends the original viewer API request', async () => {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => ({ ok: true, json: async () => url.includes('file-history') ? { history: null } : { content: 'func PlaceOrder() {}' } })))
  const { getByRole, findByText } = render(<Sidebar selectedId="fn::app/services.OrderService.Place" graphData={graph} theme="dark" onClose={noop} onStressChange={noop} />)
  fireEvent.click(getByRole('button', { name: 'Source' }))
  await findByText('services/orders.go')
  expect(fetch).toHaveBeenCalledWith(expect.stringContaining('api/source?path=services%2Forders.go'), expect.objectContaining({ signal: expect.any(AbortSignal) }))
})
test('route sequence and transaction rendering consume native Go graph data', () => {
  const route = graph.nodes.find(n => n.type === 'route' && n.data.uri === '/api/orders')!
  const sequence = buildSequenceDiagram(route.id, graph)
  expect(sequence.actors.some(a => a.id === "type::app/jobs.SendReceipt")).toBe(true)
  expect(graph.nodes.flatMap(n => membershipsOf(n)).some(r => r.kind === 'transaction')).toBe(true)
})

if (process.env.BRAIN_EXTRA_SNAPSHOT) {
  const extra: GraphData = JSON.parse(readFileSync(process.env.BRAIN_EXTRA_SNAPSHOT, 'utf8')).graph
  test('real application nodes render through the original inspector', () => {
    for (const theme of ['light', 'dark'] as const) {
      for (const node of extra.nodes) {
        expect(() => renderToStaticMarkup(<Sidebar selectedId={node.id} graphData={extra} theme={theme} onClose={noop} onStressChange={noop} />), `${theme}: ${node.id}`).not.toThrow()
      }
    }
  })
}
