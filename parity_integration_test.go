package brain_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestRealApplicationGraphContract(t *testing.T) {
	scan, err := scanner.Scan(context.Background(), "fixtures/laravel", scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := scan.Graph.Validate(); err != nil {
		t.Fatal(err)
	}
	routes, events, listeners := 0, 0, 0
	eventID, listenerID := "", ""
	for _, n := range scan.Graph.Nodes {
		switch n.Type {
		case "route":
			routes++
		case "event":
			if n.ID == "type::app/events.OrderPlaced" {
				events++
				eventID = n.ID
			}
		case "listener":
			if n.ID == "fn::app/listeners.QueueReceipt" {
				listeners++
				listenerID = n.ID
			}
		}
	}
	if routes != 8 || events != 1 || listeners != 1 || scan.Manifest["totalRoutes"] != routes {
		t.Fatalf("routes=%d events=%d listeners=%d", routes, events, listeners)
	}
	link := false
	for _, e := range scan.Graph.Edges {
		if e.Source == eventID && e.Target == listenerID && e.Type == "event-to-listener" {
			link = true
		}
	}
	if !link {
		t.Fatal("listener not attached to canonical event")
	}
	data, err := json.Marshal(scan.Graph)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err = json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["meta"].(map[string]any)["project"] != "laravel" || len(decoded["nodes"].([]any)) == 0 || len(decoded["edges"].([]any)) == 0 {
		t.Fatal("invalid viewer graph")
	}
	reach, ok := scan.Tabs["reachability--inventory"]
	if !ok || len(reach.Nodes) == 0 {
		t.Fatal("reachability absent in real fixture")
	}
	for _, entry := range scan.Manifest["tabs"].([]map[string]any) {
		if entry["id"] == "reachability--inventory" && entry["category"] != "Reachability" {
			t.Fatal(entry)
		}
	}
}
func TestMergedUsagesAcrossRouteSubgraphs(t *testing.T) {
	a := brain.Node{ID: "a", Type: "route", Label: "GET /a", Data: map[string]any{"file": "routes/a.go"}}
	b := brain.Node{ID: "b", Type: "route", Label: "GET /b", Data: map[string]any{"file": "routes/b.go"}}
	shared := brain.Node{ID: "s", Type: "service", Label: "Shared", Data: map[string]any{"file": "services/shared.go"}}
	g, err := brain.MergeGraphs([]brain.Graph{{Meta: map[string]any{}, Nodes: []brain.Node{a, shared}, Edges: []brain.Edge{{ID: "as", Source: "a", Target: "s", Type: "calls"}}}, {Meta: map[string]any{}, Nodes: []brain.Node{b, shared}, Edges: []brain.Edge{{ID: "bs", Source: "b", Target: "s", Type: "calls"}}}})
	if err != nil {
		t.Fatal(err)
	}
	usages, err := brain.Usages(&g, "s")
	if err != nil || usages["usageCount"] != 2 || usages["fileCount"] != 2 {
		t.Fatal(usages, err)
	}
}
func TestScanIgnoresStaleViewerFiles(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{"go.mod": "module fixture\n\ngo 1.27\n", "main.go": "package fixture\nfunc Present() {}\n", ".graph-all.json": `{"nodes":[{"id":"stale","type":"model"}]}`, ".graph-manifest.json": `{"stale":true}`} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	scan, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if scan.Graph.Node("stale") != nil || len(scan.Graph.Nodes) != 1 {
		t.Fatal("stale viewer file imported")
	}
}
