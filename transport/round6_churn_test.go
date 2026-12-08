package transport

import (
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func TestRankRiskRemovesExpiredChurnAnnotations(t *testing.T) {
	g := brain.Graph{Nodes: []brain.Node{{ID: "handler", Type: "action", Data: map[string]any{"file": "handler.go", "metrics": map[string]any{"cyclomaticComplexity": 3}}}}}
	if ranked := RankRisk(&g, map[string]map[string]any{"handler.go": {"commitCount": 2}}, 10); len(ranked) != 1 {
		t.Fatal("initial churn was not ranked")
	}
	if ranked := RankRisk(&g, nil, 10); len(ranked) != 0 {
		t.Fatal("expired churn remained ranked")
	}
	if _, exists := g.Nodes[0].Data["churn"]; exists {
		t.Fatal("expired churn still displayed on the graph node")
	}
	if g.Nodes[0].Data["metrics"] == nil {
		t.Fatal("unrelated source metadata removed")
	}
}
