package catalogue

import (
	"context"
	"encoding/json"
	brain "github.com/jyoungblood/laravel-brain-go"
	"strings"
	"testing"
)

func TestRound5ForeignKeyCoverageRespectsSQLiteComparisonCollation(t *testing.T) {
	for _, item := range []struct {
		name, parent, child string
		indexes             []string
		indexed             bool
		issue               string
	}{
		{"child_rowid_ignores_collation", `code TEXT COLLATE NOCASE PRIMARY KEY`, `code INTEGER PRIMARY KEY REFERENCES parent(code)`, nil, true, ""},
		{"default_binary", `code TEXT PRIMARY KEY`, `code TEXT REFERENCES parent(code)`, []string{`CREATE INDEX ci ON child(code)`}, true, ""},
		{"matching_explicit", `code TEXT PRIMARY KEY`, `code TEXT COLLATE NOCASE REFERENCES parent(code)`, []string{`CREATE INDEX ci ON child(code COLLATE BINARY)`}, true, ""},
		{"different", `code TEXT PRIMARY KEY`, `code TEXT COLLATE NOCASE REFERENCES parent(code)`, []string{`CREATE INDEX ci ON child(code)`}, false, "MISSING_FK_INDEX"},
		{"parent_nocase", `code TEXT COLLATE NOCASE PRIMARY KEY`, `code TEXT REFERENCES parent(code)`, []string{`CREATE INDEX ci ON child(code)`}, false, "MISSING_FK_INDEX"},
		{"parent_nocase_matching", `code TEXT COLLATE NOCASE PRIMARY KEY`, `code TEXT REFERENCES parent(code)`, []string{`CREATE INDEX ci ON child(code COLLATE NOCASE)`}, true, ""},
		{"compound_permuted", `a TEXT COLLATE NOCASE,b TEXT,PRIMARY KEY(a,b)`, `x TEXT,y TEXT,FOREIGN KEY(x,y) REFERENCES parent(a,b)`, []string{`CREATE INDEX ci ON child(y,x COLLATE NOCASE)`}, true, ""},
		{"compound_mismatch", `a TEXT COLLATE NOCASE,b TEXT,PRIMARY KEY(a,b)`, `x TEXT,y TEXT,FOREIGN KEY(x,y) REFERENCES parent(a,b)`, []string{`CREATE INDEX ci ON child(y COLLATE NOCASE,x)`}, false, "MISSING_FK_INDEX"},
		{"ambiguous_parent", `code TEXT PRIMARY KEY`, `code TEXT REFERENCES parent(code)`, []string{`CREATE UNIQUE INDEX alternative ON parent(code COLLATE NOCASE)`, `CREATE INDEX ci ON child(code)`}, true, "FK_INDEX_COVERAGE_UNKNOWN"},
		{"ambiguous_all_covered", `code TEXT PRIMARY KEY`, `code TEXT REFERENCES parent(code)`, []string{`CREATE UNIQUE INDEX alternative ON parent(code COLLATE NOCASE)`, `CREATE INDEX ci ON child(code)`, `CREATE INDEX ci2 ON child(code COLLATE NOCASE)`}, true, ""},
		{"ambiguous_none_covered", `code TEXT PRIMARY KEY`, `code TEXT REFERENCES parent(code)`, []string{`CREATE UNIQUE INDEX alternative ON parent(code COLLATE NOCASE)`, `CREATE INDEX ci ON child(code COLLATE RTRIM)`}, false, "MISSING_FK_INDEX"},
	} {
		t.Run(item.name, func(t *testing.T) {
			db, file := testDB(t)
			execute(t, db, `PRAGMA foreign_keys=ON`, `CREATE TABLE parent(`+item.parent+`)`, `CREATE TABLE child(`+item.child+`)`)
			execute(t, db, item.indexes...)
			// EXPLAIN compiles the actual FK constraint path, including parent-key
			// validity. No simulated child WHERE clause or application data is needed.
			plans, err := db.Query(`EXPLAIN QUERY PLAN DELETE FROM parent`)
			if err != nil {
				t.Fatal(err)
			}
			indexed := false
			details := []string{}
			for plans.Next() {
				var a, b, c int
				var detail string
				if err := plans.Scan(&a, &b, &c, &detail); err != nil {
					t.Fatal(err)
				}
				details = append(details, detail)
				indexed = indexed || strings.Contains(detail, "SEARCH child")
			}
			if err := plans.Err(); err != nil {
				t.Fatal(err)
			}
			plans.Close()
			if indexed != item.indexed {
				t.Fatalf("unexpected native plan: %v", details)
			}
			catalogue, err := Inspect(context.Background(), "sqlite", file)
			if err != nil {
				t.Fatal(err)
			}
			// Metadata must retain comparison evidence when persisted and reloaded.
			raw, err := json.Marshal(catalogue)
			if err != nil {
				t.Fatal(err)
			}
			var restored Catalogue
			if err := json.Unmarshal(raw, &restored); err != nil {
				t.Fatal(err)
			}
			for _, c := range []Catalogue{catalogue, restored} {
				scan := brain.BuildScan(brain.Graph{Nodes: []brain.Node{{ID: "child", Type: "model", Data: map[string]any{"table": "child"}}}}, nil, nil)
				Apply(scan, c)
				security, _ := scan.Graph.Node("child").Data["security"].(map[string]any)
				data, _ := json.Marshal(security["issues"])
				var issues []map[string]any
				if err := json.Unmarshal(data, &issues); err != nil {
					t.Fatal(err)
				}
				if item.issue == "" {
					if len(issues) != 0 {
						t.Fatalf("unexpected issues: %v", issues)
					}
					continue
				}
				if len(issues) != 1 || issues[0]["type"] != item.issue {
					t.Fatalf("want %s, got %v", item.issue, issues)
				}
				if item.issue == "FK_INDEX_COVERAGE_UNKNOWN" && !strings.Contains(issues[0]["message"].(string), "unknown") {
					t.Fatalf("uncertainty mislabeled: %v", issues)
				}
			}
		})
	}
}
