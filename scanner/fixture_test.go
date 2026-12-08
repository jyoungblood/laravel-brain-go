package scanner_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func fixtureRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "../fixtures/laravel")
}
func fixtureScan(t *testing.T) *brain.Scan {
	t.Helper()
	scan, err := scanner.Scan(context.Background(), fixtureRoot(t), scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err = scan.Graph.Validate(); err != nil {
		t.Fatal(err)
	}
	return scan
}
func fixtureNode(t *testing.T, scan *brain.Scan, id string) brain.Node {
	t.Helper()
	for _, node := range scan.Graph.Nodes {
		if node.ID == id {
			return node
		}
	}
	t.Fatalf("missing fixture node %s", id)
	return brain.Node{}
}
func fixtureEdge(t *testing.T, scan *brain.Scan, source, target, kind string) {
	t.Helper()
	for _, edge := range scan.Graph.Edges {
		if edge.Source == source && edge.Target == target && (kind == "" || edge.Type == kind) {
			return
		}
	}
	t.Errorf("missing fixture edge %s --%s--> %s", source, kind, target)
}
func fixtureJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestFixtureRoutesMatchIndependentRuntimeCatalogue(t *testing.T) {
	scan := fixtureScan(t)
	type routeContract struct {
		Method  string `json:"method"`
		URI     string `json:"uri"`
		Name    string `json:"name"`
		Handler string `json:"handler"`
	}
	var got, want []routeContract
	for _, n := range scan.Graph.Nodes {
		if n.Type != "route" || n.Data["frameworkGenerated"] == true {
			continue
		}
		var methods []string
		if err := json.Unmarshal([]byte(fixtureJSON(t, n.Data["httpMethods"])), &methods); err != nil {
			t.Fatal(err)
		}
		handler := ""
		for _, e := range scan.Graph.Edges {
			if e.Source == n.ID && e.Type == "route-to-action" {
				handler = strings.TrimPrefix(e.Target, "fn::")
			}
		}
		for _, method := range methods {
			if method != "HEAD" {
				got = append(got, routeContract{method, n.Data["uri"].(string), n.Data["name"].(string), handler})
			}
		}
	}
	raw, err := os.ReadFile(filepath.Join(fixtureRoot(t), "expected-routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	sort.Slice(got, func(i, j int) bool { return got[i].Method+got[i].URI < got[j].Method+got[j].URI })
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("source routes differ from framework-tested catalogue:\ngot %s\nwant %s", fixtureJSON(t, got), fixtureJSON(t, want))
	}
}

func TestFixtureRelationshipsPreserveDirectionAndTags(t *testing.T) {
	scan := fixtureScan(t)
	for _, tc := range []struct{ id, table, related, relation string }{
		{"model::app/models.User", "users", "app/models.Order", "hasMany"},
		{"model::app/models.Order", "orders", "app/models.User", "belongsTo"},
	} {
		node := fixtureNode(t, scan, tc.id)
		if node.Data["table"] != tc.table {
			t.Errorf("%s table=%v", tc.id, node.Data["table"])
		}
		metadata := fixtureJSON(t, node.Data["relationships"])
		if !strings.Contains(metadata, tc.related) || !strings.Contains(metadata, tc.relation) {
			t.Errorf("%s relationships=%s", tc.id, metadata)
		}
	}
	fixtureEdge(t, scan, "model::app/models.User", "model::app/models.Order", "model-relationship")
	fixtureEdge(t, scan, "model::app/models.Order", "model::app/models.User", "model-relationship")
}

func TestFixtureServiceInjectionAndLifecycleReachability(t *testing.T) {
	scan := fixtureScan(t)
	fixtureEdge(t, scan, "fn::app/handlers/orders.Store", "fn::app/services.OrderService.Place", "calls")
	fixtureEdge(t, scan, "type::app/events.OrderPlaced", "fn::app/listeners.QueueReceipt", "")
	fixtureEdge(t, scan, "fn::app/listeners.QueueReceipt", "type::app/jobs.SendReceipt", "")
	fixtureEdge(t, scan, "type::app/jobs.SendReceipt", "fn::app/jobs.SendReceipt.Handle", "")
	event := fixtureNode(t, scan, "type::app/events.OrderPlaced")
	if event.Data["orphan"] == true {
		t.Error("registered event listener marked orphan")
	}
	dispatch := false
	for _, e := range scan.Graph.Edges {
		if e.Target == event.ID && strings.Contains(e.Source, "closure@services/orders.go") {
			dispatch = true
		}
	}
	if !dispatch {
		t.Error("transaction callback lost OrderPlaced dispatch")
	}
}

func TestFixtureEffectsAndPolicyRemainOnTheirOwners(t *testing.T) {
	scan := fixtureScan(t)
	count := fixtureNode(t, scan, "fn::app/services.OrderService.Count")
	metadata := fixtureJSON(t, count.Data["cacheOps"])
	if !strings.Contains(metadata, "orders:count") || !strings.Contains(metadata, "read") || !strings.Contains(metadata, "write") {
		t.Errorf("cache effects=%s", metadata)
	}
	if fixtureJSON(t, count.Data["dbQueries"]) == "[]" {
		t.Error("Count query missing")
	}
	probe := fixtureNode(t, scan, "fn::app/services.OrderService.Probe")
	calls := fixtureJSON(t, probe.Data["httpCalls"])
	if !strings.Contains(calls, "GET") || !strings.Contains(calls, "timeout") {
		t.Errorf("HTTP effect missing: %s", calls)
	}
	fixtureEdge(t, scan, "fn::app/handlers/orders.Update", "fn::app/policies.UpdateOrder", "policy")
	for _, n := range scan.Graph.Nodes {
		if n.ID == "fn::app/services.OrderService.Count" && n.Data["transaction"] != nil {
			t.Error("transaction scope leaked to unrelated Count")
		}
	}
}

func TestFixtureViewsCommandsSchedulesAndSourceSpans(t *testing.T) {
	scan := fixtureScan(t)
	kinds := map[string]int{}
	for _, n := range scan.Graph.Nodes {
		kinds[n.Type]++
	}
	for _, kind := range []string{"view", "command", "schedule", "channel", "event", "job"} {
		if kinds[kind] == 0 {
			t.Errorf("fixture has no %s nodes", kind)
		}
	}
	for _, id := range []string{"fn::app/handlers/orders.Index", "model::app/models.Order", "type::app/events.OrderPlaced"} {
		node := fixtureNode(t, scan, id)
		file, _ := node.Data["file"].(string)
		if file == "" || filepath.IsAbs(file) || scan.Sources[file] == "" {
			t.Errorf("%s lost project-relative captured source: %q", id, file)
		}
	}
	for name := range scan.Sources {
		if strings.HasSuffix(name, "_test.go") {
			t.Errorf("test source included in app graph: %s", name)
		}
	}
}
