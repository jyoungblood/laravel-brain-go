import { cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, expect, test } from 'vitest'
import { LeftSidebar } from '../src/components/LeftSidebar'
import type { TabEntry } from '../src/types/graph'
const noop = () => {}
afterEach(cleanup)
const entry = (method: string): TabEntry => ({ id: method, label: `${method} /probe`, routeCount: 1, nodeCount: 1, edgeCount: 0, file: method+'.json', riskLevel: 'high' })

test('HEAD and extension methods are filterable route verbs', () => {
  const ui = render(<LeftSidebar tabs={[entry('HEAD'), entry('PROPFIND')]} activeId={null} loadingId={null} onSelect={noop} mode="risks" onModeChange={noop} visibleTypes={new Set()} counts={{}} onToggle={noop} onShowAll={noop} onHideAll={noop} graphData={null} complexityFilter="all" onComplexityFilterChange={noop} onNodeSelect={noop} selectedId={null} theme="dark" />)
  const head = ui.getByRole('button', { name: 'HEAD', exact: true })
  const custom = ui.getByRole('button', { name: 'PROPFIND', exact: true })
  expect(ui.container.querySelectorAll('.flag-card')).toHaveLength(2)
  fireEvent.click(head)
  expect(ui.container.querySelectorAll('.flag-card')).toHaveLength(1)
  expect(ui.container.querySelector('.flag-card-method')?.textContent).toBe('PROPFIND')
  fireEvent.click(custom)
  expect(ui.container.querySelectorAll('.flag-card')).toHaveLength(0)
  fireEvent.click(head)
  expect(ui.container.querySelector('.flag-card-method')?.textContent).toBe('HEAD')
})
