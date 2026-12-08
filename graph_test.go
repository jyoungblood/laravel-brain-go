package brain

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func testNode(id, kind string) Node {
	return Node{ID: id, Type: kind, Label: id, Data: map[string]any{"file": id + ".go", "symbol": id, "fqcn": id}}
}
func testEdge(source, target, kind string) Edge {
	return Edge{ID: Digest(source + target + kind), Source: source, Target: target, Label: kind, Type: kind}
}
func testGraph() Graph {
	return Graph{Meta: map[string]any{"project": "fixture", "analyzedAt": "2026-12-07T00:00:00Z"}, Nodes: []Node{testNode("route", "route"), testNode("fn::handler", "action"), testNode("fn::sibling", "action"), testNode("type::owner", "controller"), testNode("model::Order", "model"), testNode("model::User", "model"), testNode("type::Event", "event"), testNode("fn::Listener", "listener")}, Edges: []Edge{testEdge("route", "fn::handler", "route-to-action"), testEdge("type::owner", "fn::handler", "controller-to-action"), testEdge("type::owner", "fn::sibling", "controller-to-action"), testEdge("fn::handler", "model::Order", "calls"), testEdge("model::Order", "model::User", "model-relationship"), testEdge("fn::handler", "type::Event", "dispatches"), testEdge("type::Event", "fn::Listener", "event-to-listener"), testEdge("fn::Listener", "type::Event", "listener-to-event")}}
}

func TestGraphValidate(t *testing.T) {
	for _, tt := range []struct {
		name   string
		mutate func(*Graph)
		want   bool
	}{
		{"valid", func(*Graph) {}, true},
		{"duplicate_node", func(g *Graph) { g.Nodes = append(g.Nodes, g.Nodes[0]) }, false},
		{"missing_id", func(g *Graph) { g.Nodes[0].ID = "" }, false},
		{"missing_type", func(g *Graph) { g.Nodes[0].Type = "" }, false},
		{"dangling_source", func(g *Graph) { g.Edges[0].Source = "absent" }, false},
		{"dangling_target", func(g *Graph) { g.Edges[0].Target = "absent" }, false},
		{"duplicate_edge", func(g *Graph) { g.Edges = append(g.Edges, g.Edges[0]) }, false},
		{"empty_edge_id", func(g *Graph) { g.Edges[0].ID = "" }, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := testGraph()
			tt.mutate(&g)
			if (g.Validate() == nil) != tt.want {
				t.Fatal(g.Validate())
			}
		})
	}
}
func TestReachabilityTraversesCyclesWithoutERDOrSiblingLeaks(t *testing.T) {
	g := testGraph()
	ids := g.Reachable([]string{"route", "absent"}, -1)
	want := map[string]bool{"route": true, "fn::handler": true, "model::Order": true, "type::Event": true, "fn::Listener": true}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("got %v", ids)
	}
	if got := g.Reachable([]string{"route"}, 0); len(got) != 1 || !got["route"] {
		t.Fatal(got)
	}
	if got := g.Reachable([]string{"route"}, 1); len(got) != 2 || !got["fn::handler"] {
		t.Fatal(got)
	}
	for _, kind := range []string{"declares", "contains", "implements", "container-binding", "provider-binding", "relationship"} {
		g.Edges = append(g.Edges, testEdge("route", "fn::sibling", kind))
	}
	if g.Reachable([]string{"route"}, -1)["fn::sibling"] {
		t.Fatal("structural relationship reached sibling")
	}
}
func TestGraphSlicePreservesOrderAndRegionOwnership(t *testing.T) {
	g := testGraph()
	order := g.Node("model::Order")
	order.Data["regions"] = []map[string]any{{"id": "current", "owner": "fn::handler", "kind": "transaction"}, {"id": "other", "owner": "fn::sibling", "kind": "transaction"}}
	sub := g.Slice(g.Reachable([]string{"route"}, -1))
	if err := sub.Validate(); err != nil {
		t.Fatal(err)
	}
	if sub.Nodes[0].ID != "route" || sub.Nodes[1].ID != "fn::handler" {
		t.Fatal("node order changed")
	}
	selected := g.Reachable([]string{"route"}, -1)
	wantNodes, wantEdges, gotNodes, gotEdges := []string{}, []string{}, []string{}, []string{}
	for _, node := range g.Nodes {
		if selected[node.ID] {
			wantNodes = append(wantNodes, node.ID)
		}
	}
	for _, edge := range g.Edges {
		if selected[edge.Source] && selected[edge.Target] {
			wantEdges = append(wantEdges, edge.ID)
		}
	}
	for _, node := range sub.Nodes {
		gotNodes = append(gotNodes, node.ID)
	}
	for _, edge := range sub.Edges {
		gotEdges = append(gotEdges, edge.ID)
	}
	if !reflect.DeepEqual(gotNodes, wantNodes) || !reflect.DeepEqual(gotEdges, wantEdges) {
		t.Fatalf("slice reordered elements: %v %v", gotNodes, gotEdges)
	}
	regions := objects(sub.Node("model::Order").Data["regions"])
	if len(regions) != 1 || regions[0]["id"] != "current" {
		t.Fatal(regions)
	}
	regions[0]["id"] = "modified"
	if objects(order.Data["regions"])[0]["id"] != "current" {
		t.Fatal("slice mutated original")
	}
	if number(sub.Meta["nodeCount"]) != len(sub.Nodes) || number(sub.Meta["edgeCount"]) != len(sub.Edges) {
		t.Fatal(sub.Meta)
	}
}
func TestModelERDPreservesOnlyRelationshipsAndClearsRegions(t *testing.T) {
	g := testGraph()
	g.Node("model::Order").Data["regions"] = []map[string]any{{"owner": "model::Order"}}
	g.Edges = append(g.Edges, testEdge("model::Order", "model::User", "calls"))
	erd := g.ModelERD()
	if len(erd.Nodes) != 2 || len(erd.Edges) != 1 || erd.Edges[0].Type != "relationship" {
		t.Fatal(erd)
	}
	if _, ok := erd.Node("model::Order").Data["regions"]; ok {
		t.Fatal("transaction leaked into ERD")
	}
	if g.Node("model::Order").Data["regions"] == nil {
		t.Fatal("original regions removed")
	}
}
func TestBuildScanTabsAndManifest(t *testing.T) {
	g := testGraph()
	g.Nodes = append(g.Nodes, testNode("command", "command"), testNode("channel", "channel"), testNode("schedule", "schedule"))
	g.Node("command").Data["signature"] = "orders:report"
	g.Edges = append(g.Edges, testEdge("type::Event", "channel", "event-to-channel"))
	scan := BuildScan(g, nil, nil)
	if scan.Manifest["totalRoutes"] != 1 || scan.Manifest["totalNodes"] != len(g.Nodes) || scan.Manifest["totalEdges"] != len(g.Edges) {
		t.Fatal(scan.Manifest)
	}
	if scan.Sources == nil || scan.Diagnostics == nil {
		t.Fatal("empty JSON collections must not be null")
	}
	for _, kind := range []string{"route", "command", "channel", "schedule"} {
		tab := scan.Tabs[kind+"-"+Digest(kind)]
		if tab.Node(kind) == nil {
			t.Fatalf("missing %s tab", kind)
		}
	}
	route := scan.Tabs["route-"+Digest("route")]
	if route.Node("type::owner") == nil || route.Node("fn::sibling") != nil || route.Node("model::User") != nil {
		t.Fatal("wrong route membership")
	}
	if route.Node("fn::Listener") == nil {
		t.Fatal("event listener missing from route")
	}
	channel := scan.Tabs["channel-"+Digest("channel")]
	if channel.Node("type::Event") == nil {
		t.Fatal("broadcast event missing from channel")
	}
	events := scan.Tabs["events--choreography"]
	if len(events.Nodes) != 2 || len(events.Edges) != 2 {
		t.Fatal(events)
	}
	for id, tab := range scan.Tabs {
		if err := tab.Validate(); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	data, err := json.Marshal(scan)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Scan
	if err = json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if err = decoded.Graph.Validate(); err != nil {
		t.Fatal(err)
	}
	again := BuildScan(g, nil, nil)
	bytes2, _ := json.Marshal(again)
	if string(data) != string(bytes2) {
		t.Fatal("fixed inputs must produce identical snapshots")
	}
	if scan.Capabilities["fullFeatureParity"] != false || scan.Capabilities["scanExecutesTarget"] != false {
		t.Fatal("overclaimed capabilities")
	}
}
func TestIssueAggregationAndCleanTabOmission(t *testing.T) {
	g := testGraph()
	n := g.Node("fn::handler")
	n.Data["hasN1"] = true
	n.Data["fatMethod"] = true
	n.Data["fatClass"] = true
	structural := BuildScan(g, nil, nil)
	foundStructural := false
	for _, entry := range objects(structural.Manifest["tabs"]) {
		if entry["label"] == "route" {
			foundStructural = true
			for key, want := range map[string]any{"issueCount": 3, "securityCount": 0, "n1Count": 1, "fatMethodCount": 1, "fatClassCount": 1, "riskLevel": "none"} {
				if entry[key] != want {
					t.Fatalf("structural manifest %s=%v want %v", key, entry[key], want)
				}
			}
		}
	}
	if !foundStructural {
		t.Fatal("structural route tab missing")
	}
	issue := map[string]any{"type": "SQL_INJECTION", "severity": "high", "message": "unbound SQL"}
	n.Data["security"] = map[string]any{"issues": []map[string]any{issue}}
	g.Node("fn::Listener").Data["security"] = map[string]any{"issues": []map[string]any{issue}}
	g.Nodes = append(g.Nodes, testNode("safe", "route"))
	scan := BuildScan(g, nil, nil)
	if summary := scan.Graph.IssueSummary(); summary["issueCount"] != 4 || summary["securityCount"] != 1 || summary["n1Count"] != 1 || summary["riskLevel"] != "high" {
		t.Fatal(summary)
	}
	foundRoute, foundSafe := false, false
	for _, entry := range objects(scan.Manifest["tabs"]) {
		if entry["label"] == "route" {
			foundRoute = true
			if entry["issueCount"] != 4 || entry["securityCount"] != 1 || entry["riskLevel"] != "high" || entry["n1Count"] != 1 || entry["fatMethodCount"] != 1 || entry["fatClassCount"] != 1 {
				t.Fatal(entry)
			}
		}
		if entry["label"] == "safe" {
			foundSafe = true
			if _, ok := entry["issueCount"]; ok {
				t.Fatal("clean tab contains issueCount")
			}
			if _, ok := entry["riskLevel"]; ok {
				t.Fatal("clean tab contains riskLevel")
			}
		}
	}
	if !foundRoute || !foundSafe {
		t.Fatal("missing tested manifest tab")
	}
}
func TestProvenanceIncludesUnattachedNodesAndCallerFiles(t *testing.T) {
	g := testGraph()
	anonymous := testNode("anonymous", "service")
	delete(anonymous.Data, "file")
	g.Nodes = append(g.Nodes, anonymous)
	g.Edges = append(g.Edges, testEdge("anonymous", "fn::handler", "calls"))
	p := g.Provenance()
	nodeFile := p["node_file"].(map[string]string)
	edgeFile := p["edge_file"].(map[string]string)
	byFile := p["by_file"].(map[string]map[string][]string)
	if nodeFile["fn::sibling"] != "fn::sibling.go" || len(byFile["fn::sibling.go"]["nodes"]) != 1 {
		t.Fatal(p)
	}
	if edgeFile[g.Edges[0].ID] != "route.go" || len(byFile["route.go"]["edges"]) != 1 {
		t.Fatal(p)
	}
	if len(nodeFile) != len(g.Nodes) || len(edgeFile) != len(g.Edges) {
		t.Fatal("provenance cardinality differs from graph")
	}
	wantNodes, wantEdges, partitionNodes, partitionEdges := []string{}, []string{}, []string{}, []string{}
	for _, node := range g.Nodes {
		wantNodes = append(wantNodes, node.ID)
	}
	for _, edge := range g.Edges {
		wantEdges = append(wantEdges, edge.ID)
	}
	for file, bucket := range byFile {
		for _, id := range bucket["nodes"] {
			if g.Node(id) == nil || nodeFile[id] != file {
				t.Fatalf("invalid node ownership %s in %s", id, file)
			}
			partitionNodes = append(partitionNodes, id)
		}
		for _, id := range bucket["edges"] {
			if edgeFile[id] != file {
				t.Fatalf("invalid edge ownership %s in %s", id, file)
			}
			partitionEdges = append(partitionEdges, id)
		}
	}
	for _, ids := range [][]string{wantNodes, wantEdges, partitionNodes, partitionEdges} {
		sort.Strings(ids)
	}
	if !reflect.DeepEqual(wantNodes, partitionNodes) || !reflect.DeepEqual(wantEdges, partitionEdges) {
		t.Fatalf("partition loses or duplicates graph elements: %v", p)
	}
}
func TestReachabilityInventoryKeepsUncertainty(t *testing.T) {
	scan := BuildScan(testGraph(), nil, []map[string]any{{"subject": "fn::sibling", "code": "dynamic_dispatch", "message": "unresolved"}})
	tab := scan.Tabs["reachability--inventory"]
	found := false
	for _, n := range tab.Nodes {
		if n.Data["fqcn"] == "fn::sibling" {
			found = true
			if n.Type != "unreached_class" || n.Data["tracerBlind"] != false || len(n.Data["unfollowableReferences"].([]string)) != 1 || !strings.Contains(str(n.Data["note"]), "not about whether the code runs") {
				t.Fatal(n)
			}
		}
	}
	if !found {
		t.Fatal("unreached declaration absent")
	}
}

func TestERDOrderAndAliasMetadata(t *testing.T) {
	g := testGraph()
	g.Node("model::User").Data["morphAlias"] = "user"
	g.Node("model::Order").Data["morphAliasMissing"] = true
	for i, j := 0, len(g.Nodes)-1; i < j; i, j = i+1, j-1 {
		g.Nodes[i], g.Nodes[j] = g.Nodes[j], g.Nodes[i]
	}
	erd := g.ModelERD()
	if erd.Nodes[0].ID != "model::User" || erd.Nodes[1].ID != "model::Order" {
		t.Fatal("model order lost")
	}
	if erd.Node("model::User").Data["morphAlias"] != "user" || erd.Node("model::Order").Data["morphAliasMissing"] != true {
		t.Fatal("model metadata dropped")
	}
}
func TestContentAddressedEdgeIDsSurviveAdditionalEdges(t *testing.T) {
	before := testEdge("a", "b", "calls")
	again := testEdge("a", "b", "calls")
	if before.ID != again.ID {
		t.Fatal("unstable edge")
	}
	g := Graph{Meta: map[string]any{}, Nodes: []Node{testNode("a", "service"), testNode("b", "service"), testNode("c", "service")}, Edges: []Edge{before}}
	g.Edges = append(g.Edges, testEdge("a", "c", "calls"))
	g.Normalize()
	found := false
	for _, e := range g.Edges {
		if e.ID == before.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("old edge disappeared")
	}
}
