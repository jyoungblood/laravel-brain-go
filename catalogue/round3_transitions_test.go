package catalogue

import (
	"context"
	brain "github.com/jyoungblood/laravel-brain-go"
	"testing"
)

func TestCatalogueRefreshKeepsExternalFindingsAcrossSchemaTransitions(t *testing.T) {
	db, file := testDB(t)
	execute(t, db, `CREATE TABLE parent(id INTEGER PRIMARY KEY)`, `CREATE TABLE child(id INTEGER PRIMARY KEY,parent_id INTEGER REFERENCES parent(id))`)
	graph := brain.Graph{Nodes: []brain.Node{{ID: "route", Type: "route", Data: map[string]any{}}, {ID: "model", Type: "model", Data: map[string]any{"table": "child", "file": "model.go", "startLine": 1, "endLine": 10}}}, Edges: []brain.Edge{{ID: "edge", Source: "route", Target: "model", Type: "calls"}}}
	if _, err := brain.ApplySecurityReport(&graph, []byte(`{"findings":[{"file":"model.go","line":2,"ruleId":"external","message":"review","severity":"high"}]}`), "external.json"); err != nil {
		t.Fatal(err)
	}
	scan := brain.BuildScan(graph, nil, nil)
	for _, step := range []struct {
		sql    string
		count  int
		schema bool
	}{{"", 2, true}, {`CREATE INDEX parent_lookup ON child(parent_id)`, 1, true}, {`DROP TABLE child`, 1, false}} {
		if step.sql != "" {
			execute(t, db, step.sql)
		}
		catalogue, err := Inspect(context.Background(), "sqlite", file)
		if err != nil {
			t.Fatal(err)
		}
		Apply(scan, catalogue)
		if got := scan.Graph.IssueSummary()["securityCount"]; got != step.count {
			t.Fatalf("after %q findings=%v want%d", step.sql, got, step.count)
		}
		if (scan.Graph.Node("model").Data["schema"] != nil) != step.schema {
			t.Fatalf("after %q stale/missing schema", step.sql)
		}
		for id, tab := range scan.Tabs {
			if tab.Node("route") != nil {
				if tab.IssueSummary()["riskLevel"] != "high" {
					t.Errorf("tab %s lost external risk", id)
				}
			}
		}
	}
}
