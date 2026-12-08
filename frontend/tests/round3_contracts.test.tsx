import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import mermaid from 'mermaid'
import { useTabGraph } from '../src/hooks/useTabGraph'
import { flowStepsToMermaid, graphToMermaid } from '../src/utils/exportUtils'
import type { GraphData } from '../src/types/graph'

afterEach(() => { cleanup(); vi.unstubAllGlobals() })
const graph = (label: string): GraphData => ({
  meta: { project: label, analyzedAt: '', nodeCount: 1, edgeCount: 0 },
  nodes: [{ id: label, label, type: 'service', data: {} }], edges: [],
})
function requests() {
  const pending: Array<{ resolve: (value: unknown) => void; reject: (error: Error) => void }> = []
  vi.stubGlobal('fetch', vi.fn(() => new Promise((resolve, reject) => pending.push({ resolve, reject }))))
  return pending
}
const response = (label: string) => ({ ok: true, json: async () => graph(label) })

test('returning to a pending tab cannot apply its earlier request', async () => {
  const pending = requests()
  const { result } = renderHook(() => useTabGraph())
  act(() => result.current.load('a.json'))
  act(() => result.current.load('b.json'))
  act(() => result.current.load('a.json'))
  await act(async () => pending[2].resolve(response('latest A')))
  await act(async () => pending[0].resolve(response('old A')))
  expect(result.current.state.data?.meta.project).toBe('latest A')
  act(() => result.current.load('b.json'))
  act(() => result.current.load('a.json'))
  expect(result.current.state.data?.meta.project).toBe('latest A')
})

test('a failed tab can be retried without selecting a different tab', async () => {
  const pending = requests()
  const { result } = renderHook(() => useTabGraph())
  act(() => result.current.load('a.json'))
  await act(async () => pending[0].reject(new Error('temporary failure')))
  expect(result.current.state.error).toBe('temporary failure')
  act(() => result.current.load('a.json'))
  expect(pending).toHaveLength(2)
  await act(async () => pending[1].resolve(response('retried')))
  expect(result.current.state.data?.meta.project).toBe('retried')
  expect(result.current.state.error).toBeNull()
})

test('method export preserves nested branch and loop descendants', async () => {
  const code = flowStepsToMermaid([{ type: 'if', label: 'outer', then: [
    { type: 'if', label: 'inner', then: [{ type: 'call', label: 'nested true' }], else: [{ type: 'call', label: 'nested false' }] },
  ], else: [{ type: 'loop', label: 'items', body: [{ type: 'call', label: 'loop body' }] }] }], 'Run')
  for (const label of ['nested true', 'nested false', 'loop body']) expect(code).toContain(label)
  mermaid.initialize({ startOnLoad: false })
  expect(await mermaid.parse(code)).toBeTruthy()
})

test.each([['end', 'Group'], ['ordinary', 'Group\nwith newline']])('graph export parses node %s and title %s', async (id, title) => {
  const data = graph(id)
  data.nodes.push({ id: '123', label: 'numeric', type: 'service', data: {} })
  data.edges.push({ id: 'edge', source: id, target: '123', type: 'calls', label: 'calls' })
  mermaid.initialize({ startOnLoad: false })
  expect(await mermaid.parse(graphToMermaid(data, title))).toBeTruthy()
})

// Inspect the parsed diagram, so the check asserts exported control flow rather
// than a particular choice of generated IDs or whitespace.
async function flowEdges(steps: Parameters<typeof flowStepsToMermaid>[0]) {
  mermaid.initialize({ startOnLoad: false })
  const diagram = await mermaid.mermaidAPI.getDiagramFromText(flowStepsToMermaid(steps, 'Run'))
  const db = diagram.db as { getVertices: () => Map<string, { text: string }>; getEdges: () => Array<{ start: string; end: string }> }
  const vertices = db.getVertices()
  return db.getEdges().map(edge => [vertices.get(edge.start)?.text, vertices.get(edge.end)?.text])
}

test('method export joins branch exits and stops return paths', async () => {
  const edges = await flowEdges([
    { type: 'if', label: 'condition', then: [{ type: 'call', label: 'do work' }], else: [{ type: 'return', label: 'early return' }] },
    { type: 'call', label: 'after branch' },
  ])
  expect(edges.some(([from, to]) => from?.includes('do work') && to?.includes('after branch'))).toBe(true)
  expect(edges.some(([from, to]) => from?.includes('early return') && to?.includes('after branch'))).toBe(false)
  expect(edges.some(([from, to]) => from === 'condition' && to?.includes('after branch'))).toBe(false)
})

test.each(['GET /path', 'GET /path\nlabel'])('sequence export treats labels as text for title %s', async (title) => {
  const { sequenceDiagramToMermaid } = await import('../src/utils/sequenceUtils')
  const code = sequenceDiagramToMermaid({
    actors: [{ id: 'first', label: 'Service\nworker', type: 'service', color: '#fff' }, { id: 'second', label: 'Model', type: 'model', color: '#fff' }],
    messages: [{ fromIndex: 0, toIndex: 1, label: 'first; second\nend' }],
  }, title)
  mermaid.initialize({ startOnLoad: false })
  expect(await mermaid.parse(code)).toBeTruthy()
})
