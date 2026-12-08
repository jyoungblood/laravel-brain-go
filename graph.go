// Package brain defines the architecture graph shared by the scanner, viewer and MCP tools.
package brain

// Node is a source symbol or architecture entity with a stable ID.
type Node struct {
	ID    string         `json:"id"`
	Type  string         `json:"type"`
	Label string         `json:"label"`
	Data  map[string]any `json:"data"`
}

// Edge is a directed, typed relationship between two nodes.
type Edge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	Label  string `json:"label"`
	Type   string `json:"type"`
}

// Graph is the original Laravel Brain viewer's graph contract.
type Graph struct {
	Meta  map[string]any `json:"meta"`
	Nodes []Node         `json:"nodes"`
	Edges []Edge         `json:"edges"`
}

// Scan is an immutable published snapshot. Sources are project-relative paths.
type Scan struct {
	Manifest     map[string]any    `json:"manifest"`
	Graph        Graph             `json:"graph"`
	Tabs         map[string]Graph  `json:"tabs"`
	Diagnostics  []map[string]any  `json:"diagnostics"`
	Capabilities map[string]any    `json:"capabilities"`
	Sources      map[string]string `json:"sources"`
}
