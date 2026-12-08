package brain

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestGraphMetadataRoundTripPreservesNativeJSONValues(t *testing.T) {
	stamp := time.Date(2026, 12, 7, 1, 2, 3, 400, time.FixedZone("fixture", -6*3600))
	for name, value := range map[string]any{"timestamp": stamp, "raw": json.RawMessage(`{"known":true}`), "numericKeys": map[int][]string{2: {"two"}}, "nullPointer": (*string)(nil)} {
		t.Run(name, func(t *testing.T) {
			g := Graph{Nodes: []Node{{ID: "node", Type: "service", Data: map[string]any{"value": value}}}}
			before, err := json.Marshal(g.Nodes[0].Data)
			if err != nil {
				t.Fatal(err)
			}
			copied := g.Slice(map[string]bool{"node": true})
			after, err := json.Marshal(copied.Nodes[0].Data)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Fatalf("metadata changed: %s -> %s", before, after)
			}
		})
	}
}

func TestBuildScanRepeatedlyPreservesDerivedEvidence(t *testing.T) {
	g := Graph{Meta: map[string]any{"analyzedAt": "fixed"}, Nodes: []Node{testNode("route", "route"), testNode("handler", "action")}, Edges: []Edge{testEdge("route", "handler", "calls")}}
	first := BuildScan(g, map[string]string{"file.go": "package app"}, nil)
	second := BuildScan(first.Graph, first.Sources, first.Diagnostics)
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(second)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("rebuilding unchanged graph changes exported snapshot")
	}
	first.Graph.Edges = nil
	changed := BuildScan(first.Graph, first.Sources, nil)
	for id, tab := range changed.Tabs {
		if _, stale := tab.Meta["reachability"]; stale {
			t.Errorf("tab %s retained prior full-graph reachability", id)
		}
	}
}

func TestMergeGraphsOwnsAllInputMetadata(t *testing.T) {
	source := testGraph()
	merged, err := MergeGraphs([]Graph{source})
	if err != nil {
		t.Fatal(err)
	}
	merged.Nodes[0].Data["file"] = "changed"
	merged.Meta["project"] = "changed"
	if source.Nodes[0].Data["file"] == "changed" || source.Meta["project"] == "changed" {
		t.Fatal("merged graph aliases source metadata")
	}
}
