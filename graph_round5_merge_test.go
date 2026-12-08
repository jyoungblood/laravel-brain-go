package brain

import "testing"

// Mirrors pinned upstream MergedGraphTest's split files: a repeated edge in
// the second fragment references an endpoint supplied by the first fragment.
func TestRound5MergeResolvesEndpointsAcrossFragments(t *testing.T) {
	shared := Node{ID: "action", Type: "action", Data: map[string]any{}}
	edge := Edge{ID: "edge-a", Source: "route-a", Target: "action", Type: "handles"}
	first := Graph{Nodes: []Node{{ID: "route-a", Type: "route", Data: map[string]any{}}, shared}, Edges: []Edge{edge}}
	second := Graph{Nodes: []Node{shared, {ID: "route-b", Type: "route", Data: map[string]any{}}}, Edges: []Edge{edge, {ID: "edge-b", Source: "route-b", Target: "action", Type: "handles"}}}
	combined, err := MergeGraphs([]Graph{first, second})
	if err != nil {
		t.Fatal("compatible split files failed to merge:", err)
	}
	if len(combined.Nodes) != 3 || len(combined.Edges) != 2 {
		t.Fatalf("merged counts=%d/%d", len(combined.Nodes), len(combined.Edges))
	}
	if err := combined.Validate(); err != nil {
		t.Fatal(err)
	}
	second.Edges[1].Target = "nowhere"
	if _, err := MergeGraphs([]Graph{first, second}); err == nil {
		t.Fatal("unresolved final endpoint accepted")
	}
}
