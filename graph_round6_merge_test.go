package brain

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestRound6MergeReconstructsRegionsFromActualSplitTabs(t *testing.T) {
	graph := Graph{Nodes: []Node{
		{ID: "route-a", Type: "route", Data: map[string]any{}},
		{ID: "route-b", Type: "route", Data: map[string]any{}},
		{ID: "handler-a", Type: "action", Data: map[string]any{}},
		{ID: "handler-b", Type: "action", Data: map[string]any{}},
		{ID: "model", Type: "model", Data: map[string]any{"regions": []map[string]any{{"id": "tx-a", "owner": "handler-a", "kind": "transaction"}, {"id": "tx-b", "owner": "handler-b", "kind": "transaction"}}}},
	}, Edges: []Edge{testEdge("route-a", "handler-a", "handles"), testEdge("route-b", "handler-b", "handles"), testEdge("handler-a", "model", "calls"), testEdge("handler-b", "model", "calls")}}
	scan := BuildScan(graph, nil, nil)
	fragments := []Graph{scan.Tabs["route-"+Digest("route-a")], scan.Tabs["route-"+Digest("route-b")], scan.Tabs["erd--models"]}
	merged, err := MergeGraphs(fragments)
	if err != nil {
		t.Fatal("actual split tabs cannot be reconstructed:", err)
	}
	if regions := objects(merged.Node("model").Data["regions"]); len(regions) != 2 {
		t.Fatalf("merged regions=%v", regions)
	}
	if len(merged.Nodes) != 5 || len(merged.Edges) != 4 {
		t.Fatal("split topology changed")
	}
}

func TestRound6MergeProjectedRegionsRetainsConflictAndOwnershipChecks(t *testing.T) {
	region := func(id, owner string) Graph {
		return Graph{Nodes: []Node{{ID: "model", Type: "model", Data: map[string]any{"regions": []map[string]any{{"id": id, "owner": owner, "kind": "transaction"}}}}}}
	}
	first, second := region("tx", "one"), region("tx", "two")
	if _, err := MergeGraphs([]Graph{first, second}); err == nil {
		t.Fatal("same region identity with conflicting owner accepted")
	}
	second = region("other", "two")
	forward, err := MergeGraphs([]Graph{first, second})
	if err != nil {
		t.Fatal(err)
	}
	reverse, err := MergeGraphs([]Graph{second, first})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(forward, reverse) {
		t.Fatal("region union depends on fragment order")
	}
	objects(forward.Node("model").Data["regions"])[0]["owner"] = "changed"
	if objects(first.Node("model").Data["regions"])[0]["owner"] != "one" || objects(second.Node("model").Data["regions"])[0]["owner"] != "two" {
		t.Fatal("merged evidence aliases source")
	}
}

func TestRound6MergeERDEdgeProjectionKeepsRealConflictsRejected(t *testing.T) {
	base := Graph{Nodes: []Node{{ID: "one", Type: "model"}, {ID: "two", Type: "model"}}, Edges: []Edge{{ID: "relationship", Source: "one", Target: "two", Type: "model-relationship", Label: "belongs to"}}}
	erd := base.ModelERD()
	for _, fragments := range [][]Graph{{base, erd}, {erd, base}} {
		merged, err := MergeGraphs(fragments)
		if err != nil {
			t.Fatal(err)
		}
		if len(merged.Edges) != 1 || merged.Edges[0] != base.Edges[0] {
			t.Fatalf("edge projection was not restored: %v", merged.Edges)
		}
	}
	for _, field := range []string{"type", "source", "target", "label"} {
		t.Run(field, func(t *testing.T) {
			changed := base.ModelERD()
			switch field {
			case "type":
				changed.Edges[0].Type = "calls"
			case "source":
				changed.Edges[0].Source = "two"
			case "target":
				changed.Edges[0].Target = "one"
			case "label":
				changed.Edges[0].Label = "different"
			}
			if _, err := MergeGraphs([]Graph{base, changed}); err == nil {
				t.Fatalf("conflicting %s accepted", field)
			}
		})
	}
}

func TestRound6MergePreservesExplicitNullRegions(t *testing.T) {
	for _, value := range []any{nil, []map[string]any(nil), []any(nil), []map[string]any{}, []any{}} {
		graph := Graph{Nodes: []Node{{ID: "model", Type: "model", Data: map[string]any{"regions": value}}}}
		merged, err := MergeGraphs([]Graph{graph, graph})
		if err != nil {
			t.Fatal(err)
		}
		want, _ := json.Marshal(value)
		got, _ := json.Marshal(merged.Node("model").Data["regions"])
		if string(got) != string(want) {
			t.Errorf("regions changed from%s to%s", want, got)
		}
	}
}
