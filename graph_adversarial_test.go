package brain

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestBuildScanOwnsInputsWithoutChangingCallerGraph(t *testing.T) {
	g := testGraph()
	before, _ := json.Marshal(g)
	sources := map[string]string{"app.go": "original"}
	diagnostics := []map[string]any{{"message": "original"}}
	scan := BuildScan(g, sources, diagnostics)
	after, _ := json.Marshal(g)
	if string(after) != string(before) {
		t.Error("BuildScan changed caller's graph")
	}
	sources["app.go"] = "changed"
	diagnostics[0]["message"] = "changed"
	g.Nodes[0].Data["externalMutation"] = true
	if scan.Sources["app.go"] != "original" || scan.Diagnostics[0]["message"] != "original" || scan.Graph.Node(g.Nodes[0].ID).Data["externalMutation"] != nil {
		t.Fatal("published scan aliases caller-owned inputs")
	}
}

func TestGraphCopiesTypedMetadataWithoutAliasing(t *testing.T) {
	type schema struct {
		Columns []string
		Default *string
	}
	value := "original"
	g := Graph{Meta: map[string]any{"counts": map[string]int{"model": 1}}, Nodes: []Node{{ID: "m", Type: "model", Data: map[string]any{"schema": schema{Columns: []string{"id"}, Default: &value}}}}}
	sub := g.Slice(map[string]bool{"m": true})
	sub.Meta["counts"].(map[string]int)["model"] = 9
	copy := sub.Nodes[0].Data["schema"].(schema)
	copy.Columns[0] = "mutated"
	*copy.Default = "mutated"
	if !reflect.DeepEqual(g.Meta["counts"], map[string]int{"model": 1}) || g.Nodes[0].Data["schema"].(schema).Columns[0] != "id" || value != "original" {
		t.Fatal("typed JSON metadata aliases the original graph")
	}
}

func TestGraphCopiesPreserveNestedNullMetadata(t *testing.T) {
	data := map[string]any{"object": map[string]any(nil), "items": []any(nil), "names": []string(nil), "rows": []map[string]any(nil), "nullableRows": []map[string]any{nil}}
	g := Graph{Nodes: []Node{{ID: "n", Type: "service", Data: data}}}
	sub := g.Slice(map[string]bool{"n": true})
	before, _ := json.Marshal(data)
	after, _ := json.Marshal(sub.Nodes[0].Data)
	if string(before) != string(after) {
		t.Fatalf("null metadata changed during copy: %s -> %s", before, after)
	}
}

func TestRebuiltRouteSecurityDropsDisconnectedFindings(t *testing.T) {
	g := testGraph()
	g.Node("route").Data["security"] = map[string]any{"issues": []map[string]any{{"id": "route-own", "severity": "low"}}}
	g.Node("fn::handler").Data["security"] = map[string]any{"issues": []map[string]any{{"id": "callee", "severity": "high"}}}
	first := BuildScan(g, nil, nil)
	first.Graph.Edges = nil
	rebuilt := BuildScan(first.Graph, nil, nil)
	issues, risk := securityIssues(Graph{Nodes: []Node{*rebuilt.Graph.Node("route")}})
	if len(issues) != 1 || issues[0]["id"] != "route-own" || risk != "low" {
		t.Fatalf("disconnected finding persisted on route: %v %s", issues, risk)
	}
	// Removing a callee finding also clears its previous aggregate, even when
	// the route-to-handler edge remains in place.
	second := BuildScan(g, nil, nil)
	delete(second.Graph.Node("fn::handler").Data, "security")
	second = BuildScan(second.Graph, nil, nil)
	issues, risk = securityIssues(Graph{Nodes: []Node{*second.Graph.Node("route")}})
	if len(issues) != 1 || risk != "low" {
		t.Fatalf("removed finding persisted: %v %s", issues, risk)
	}
}
