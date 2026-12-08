package scanner

import "testing"

func TestLocalTypeNodesKeepReadableDeclarationLabels(t *testing.T) {
	scan := effectsScan(t, `package app;func Example(){type Local struct{};_ = Local{}}`, Options{})
	found := false
	for _, node := range scan.Graph.Nodes {
		if node.Type == "service" && node.Data["surface"] == "struct" {
			found = true
			if node.Label != "Local" {
				t.Errorf("local declaration label=%q, want Local", node.Label)
			}
		}
	}
	if !found {
		t.Fatalf("local declaration missing: %#v", scan.Graph.Nodes)
	}
}

func TestLocalTypeScopesRestoreOuterDeclaration(t *testing.T) {
	scan := effectsScan(t, `package app
type First struct{};func(First)Work(){}
type Second struct{};func(Second)Work(){}
func Example(){
 type Local=First
 Local{}.Work()
 {type Local=Second;Local{}.Work()}
 Local{}.Work()
}`, Options{})
	calls := map[string]int{}
	for _, edge := range scan.Graph.Edges {
		if edge.Source == "fn::app/handlers.Example" && edge.Type == "calls" {
			calls[edge.Target]++
		}
	}
	if calls["fn::app/handlers.First.Work"] != 2 || calls["fn::app/handlers.Second.Work"] != 1 || len(calls) != 2 {
		t.Fatalf("local block types leaked across scope: %v", calls)
	}
}
