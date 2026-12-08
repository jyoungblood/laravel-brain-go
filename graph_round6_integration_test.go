package brain_test

import (
	"context"
	"encoding/json"
	brain "github.com/jyoungblood/laravel-brain-go"
	"github.com/jyoungblood/laravel-brain-go/scanner"
	"sort"
	"testing"
)

func TestRound6MergeActualNativeApplicationTabs(t *testing.T) {
	scan, err := scanner.Scan(context.Background(), "fixtures/laravel", scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(scan.Tabs))
	for key := range scan.Tabs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	tabs := make([]brain.Graph, 0, len(keys))
	for _, key := range keys {
		tabs = append(tabs, scan.Tabs[key])
	}
	merged, err := brain.MergeGraphs(tabs)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range scan.Graph.Nodes {
		if merged.Node(node.ID) == nil {
			t.Errorf("source node missing: %s", node.ID)
		}
	}
	byID := map[string]brain.Edge{}
	for _, edge := range merged.Edges {
		byID[edge.ID] = edge
	}
	for _, edge := range scan.Graph.Edges {
		if byID[edge.ID] != edge {
			t.Errorf("source edge changed: got%+v want%+v", byID[edge.ID], edge)
		}
	}
	// Saved JSON tabs use decoded metadata; they must also remain composable.
	raw, err := json.Marshal(tabs)
	if err != nil {
		t.Fatal(err)
	}
	var decoded []brain.Graph
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, err := brain.MergeGraphs(decoded); err != nil {
		t.Fatalf("saved split tabs: %v", err)
	}
}
