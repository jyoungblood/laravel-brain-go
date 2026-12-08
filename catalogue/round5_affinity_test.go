package catalogue

import (
	"context"
	brain "github.com/jyoungblood/laravel-brain-go"
	"strings"
	"testing"
)

func TestRound5ForeignKeyCoverageMatchesSQLiteAffinity(t *testing.T) {
	for _, parentType := range []string{"INTEGER", "TEXT", "BLOB", "REAL", "NUMERIC"} {
		for _, childType := range []string{"INTEGER", "TEXT", "BLOB", "REAL", "NUMERIC"} {
			t.Run(parentType+"_"+childType, func(t *testing.T) {
				db, file := testDB(t)
				execute(t, db, `PRAGMA foreign_keys=ON`, `CREATE TABLE parent(code `+parentType+` PRIMARY KEY)`, `CREATE TABLE child(code `+childType+` REFERENCES parent(code))`, `CREATE INDEX child_lookup ON child(code)`)
				plans, err := db.Query(`EXPLAIN QUERY PLAN DELETE FROM parent WHERE code=1`)
				if err != nil {
					t.Fatal(err)
				}
				indexed := false
				for plans.Next() {
					var a, b, c int
					var detail string
					if err := plans.Scan(&a, &b, &c, &detail); err != nil {
						t.Fatal(err)
					}
					indexed = indexed || strings.Contains(detail, "SEARCH child")
				}
				if err := plans.Err(); err != nil {
					t.Fatal(err)
				}
				plans.Close()
				catalogue, err := Inspect(context.Background(), "sqlite", file)
				if err != nil {
					t.Fatal(err)
				}
				scan := brain.BuildScan(brain.Graph{Nodes: []brain.Node{{ID: "child", Type: "model", Data: map[string]any{"table": "child"}}}}, nil, nil)
				Apply(scan, catalogue)
				if got := scan.Graph.IssueSummary()["securityCount"].(int) == 0; got != indexed {
					t.Fatalf("catalogue coverage=%v, actual FK planner indexed=%v", got, indexed)
				}
			})
		}
	}
}

func TestRound5SQLiteAnyAffinityRespectsStrictTables(t *testing.T) {
	for _, strict := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "strict"}[strict], func(t *testing.T) {
			db, file := testDB(t)
			suffix := ""
			if strict {
				suffix = " STRICT"
			}
			execute(t, db, `PRAGMA foreign_keys=ON`, `CREATE TABLE parent(code INTEGER PRIMARY KEY)`, `CREATE TABLE child(code ANY REFERENCES parent(code))`+suffix, `CREATE INDEX ci ON child(code)`, `INSERT INTO parent VALUES(1)`, `INSERT INTO child VALUES('01')`)
			if _, err := db.Exec(`DELETE FROM parent WHERE code=1`); err == nil {
				t.Fatal("foreign key not enforced")
			}
			plans, err := db.Query(`EXPLAIN QUERY PLAN DELETE FROM parent WHERE code=1`)
			if err != nil {
				t.Fatal(err)
			}
			indexed := false
			for plans.Next() {
				var a, b, c int
				var detail string
				if err := plans.Scan(&a, &b, &c, &detail); err != nil {
					t.Fatal(err)
				}
				indexed = indexed || strings.Contains(detail, "SEARCH child")
			}
			if err := plans.Err(); err != nil {
				t.Fatal(err)
			}
			plans.Close()
			if indexed == strict {
				t.Fatalf("unexpected native plan indexed=%v, strict=%v", indexed, strict)
			}
			catalogue, err := Inspect(context.Background(), "sqlite", file)
			if err != nil {
				t.Fatal(err)
			}
			schema := catalogue.Tables["child"].Schema
			if schema.Strict != strict {
				t.Fatal("strict table metadata lost")
			}
			covered, known := catalogue.foreignKeyCoverage(schema.ForeignKeys[0], schema)
			if !known || covered != indexed {
				t.Fatalf("coverage=%v known=%v, actual index=%v", covered, known, indexed)
			}
		})
	}
}
