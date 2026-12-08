package brain

import (
	"encoding/json"
	"testing"
)

func TestRound5SecurityCyclesRetainDirectFindingsAcrossRebuilds(t *testing.T) {
	graph := Graph{Meta: map[string]any{"analyzedAt": "fixed"}, Nodes: []Node{
		{ID: "a", Type: "route", Data: map[string]any{"security": map[string]any{"issues": []map[string]any{{"id": "a-finding", "severity": "high"}}}}},
		{ID: "b", Type: "route", Data: map[string]any{"security": map[string]any{"issues": []map[string]any{{"id": "b-finding", "severity": "medium"}}}}},
	}, Edges: []Edge{{ID: "ab", Source: "a", Target: "b", Type: "calls"}, {ID: "ba", Source: "b", Target: "a", Type: "calls"}}}
	for round := 0; round < 3; round++ {
		scan := BuildScan(graph, nil, nil)
		for _, id := range []string{"a", "b"} {
			security := scan.Graph.Node(id).Data["security"].(map[string]any)
			foundDirect := false
			for _, issue := range objects(security["issues"]) {
				if issue["id"] == id+"-finding" && issue["propagatedFrom"] == nil {
					foundDirect = true
				}
			}
			if !foundDirect {
				t.Errorf("round%d route%s lost its direct finding: %v", round, id, security)
			}
		}
		if count := scan.Graph.IssueSummary()["securityCount"]; count != 2 {
			t.Errorf("round%d finding count=%v", round, count)
		}
		raw, err := json.Marshal(scan.Graph)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &graph); err != nil {
			t.Fatal(err)
		}
	}
}
