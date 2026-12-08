import type { GraphData, GraphElement } from '../types/graph'

// Canvas elements flatten metadata for rendering. Canonical graph identity must
// win over payload fields such as a schedule's data.type (command/job/call).
export function graphElements(graph: GraphData): GraphElement[] {
  return [
    ...graph.nodes.map(node => ({
      data: {
        ...node.data,
        id: node.id,
        label: node.label,
        type: node.type,
        metrics_cc: (node.data?.metrics as { cyclomaticComplexity?: number } | undefined)?.cyclomaticComplexity ?? 0,
      },
    })),
    ...graph.edges.map(edge => ({
      data: { id: edge.id, source: edge.source, target: edge.target, label: edge.label, type: edge.type },
    })),
  ]
}
