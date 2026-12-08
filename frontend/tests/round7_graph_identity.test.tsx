import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { readFileSync } from 'node:fs'
import { useTabGraph } from '../src/hooks/useTabGraph'
import { useGraph } from '../src/hooks/useGraph'
import { partitionElements } from '../src/utils/graphLayoutD3'
import type { GraphData } from '../src/types/graph'

const fixture = JSON.parse(readFileSync('../artifacts/lifecycle.json', 'utf8'))
const schedule = (fixture.graph as GraphData).nodes.find(node => node.type === 'schedule')!
const graph: GraphData = { meta: { project: 'fixture', analyzedAt: '', nodeCount: 1, edgeCount: 0 }, nodes: [schedule], edges: [] }
afterEach(() => { cleanup(); vi.unstubAllGlobals() })

test('native schedule metadata cannot overwrite the tab graph node kind', async () => {
  expect(schedule.data.type).toBe('command')
  vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => graph })))
  const hook = renderHook(() => useTabGraph())
  await act(async () => hook.result.current.load('schedule.json'))
  const { nodes } = partitionElements(hook.result.current.elements)
  expect(nodes[0].id).toBe(schedule.id)
  expect(nodes[0].data.type).toBe('schedule')
  expect(hook.result.current.state.data?.nodes[0].data.type).toBe('command')
})

test('full graph and tab graph retain the same canonical schedule kind', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => graph })))
  const hook = renderHook(() => useGraph())
  await waitFor(() => expect(hook.result.current.loading).toBe(false))
  expect(hook.result.current.elements[0].data.type).toBe('schedule')
})
