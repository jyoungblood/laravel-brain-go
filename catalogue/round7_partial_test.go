package catalogue

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func TestRound7PartialForeignKeyIndexCoverageRemainsExplicitlyUnknown(t *testing.T) {
	for _, item := range []struct {
		name, index               string
		usesIndex, known, covered bool
	}{
		{"nonnull", `CREATE INDEX ci ON child(code) WHERE code IS NOT NULL`, true, false, false},
		{"unrelated-predicate", `CREATE INDEX ci ON child(code) WHERE extra=1`, false, false, false},
		{"wrong-leading-column", `CREATE INDEX ci ON child(extra,code) WHERE code IS NOT NULL`, false, true, false},
		{"wrong-collation", `CREATE INDEX ci ON child(code COLLATE NOCASE) WHERE code IS NOT NULL`, false, true, false},
		{"full", `CREATE INDEX ci ON child(code)`, true, true, true},
	} {
		t.Run(item.name, func(t *testing.T) {
			db, _ := testDB(t)
			execute(t, db, `PRAGMA foreign_keys=ON`, `CREATE TABLE parent(code TEXT PRIMARY KEY)`, `CREATE TABLE child(code TEXT REFERENCES parent(code),extra INTEGER)`, item.index, `INSERT INTO parent VALUES('value')`, `INSERT INTO child VALUES('value',1)`)
			if _, err := db.Exec(`DELETE FROM parent`); err == nil {
				t.Fatal("FK not enforced")
			}
			plan, err := db.Query(`EXPLAIN QUERY PLAN DELETE FROM parent`)
			if err != nil {
				t.Fatal(err)
			}
			indexed := false
			for plan.Next() {
				var a, b, c int
				var detail string
				if err := plan.Scan(&a, &b, &c, &detail); err != nil {
					t.Fatal(err)
				}
				t.Log(detail)
				indexed = indexed || strings.Contains(detail, "SEARCH child")
			}
			if err := plan.Err(); err != nil {
				t.Fatal(err)
			}
			plan.Close()
			if indexed != item.usesIndex {
				t.Fatalf("native index use=%v want=%v", indexed, item.usesIndex)
			}
			c, err := InspectDB(context.Background(), db, "sqlite")
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			var restored Catalogue
			if err := json.Unmarshal(raw, &restored); err != nil {
				t.Fatal(err)
			}
			for _, c := range []Catalogue{c, restored} {
				schema := c.Tables["child"].Schema
				got, known := c.foreignKeyCoverage(schema.ForeignKeys[0], schema)
				if got != item.covered || known != item.known {
					t.Errorf("coverage=%v known=%v want %v,%v", got, known, item.covered, item.known)
				}
				scan := brain.BuildScan(brain.Graph{Nodes: []brain.Node{{ID: "child", Type: "model", Data: map[string]any{"table": "child"}}}}, nil, nil)
				Apply(scan, c)
				security, _ := scan.Graph.Node("child").Data["security"].(map[string]any)
				raw, _ := json.Marshal(security)
				if !item.known && !strings.Contains(string(raw), "FK_INDEX_COVERAGE_UNKNOWN") {
					t.Errorf("asserted definite absence: %s", raw)
				}
			}
		})
	}
}

func TestRound7RepeatedIndexColumnCollationsMustAllSupportLookup(t *testing.T) {
	db, _ := testDB(t)
	execute(t, db, `PRAGMA foreign_keys=ON`, `CREATE TABLE parent(a TEXT,b TEXT,UNIQUE(a,b))`, `CREATE TABLE child(a TEXT,b TEXT,FOREIGN KEY(a,b) REFERENCES parent(a,b))`, `CREATE INDEX ci ON child(a COLLATE BINARY,a COLLATE NOCASE,b)`)
	plan, err := db.Query(`EXPLAIN QUERY PLAN DELETE FROM parent`)
	if err != nil {
		t.Fatal(err)
	}
	full := false
	for plan.Next() {
		var a, b, c int
		var detail string
		if err := plan.Scan(&a, &b, &c, &detail); err != nil {
			t.Fatal(err)
		}
		t.Log(detail)
		full = full || strings.Contains(detail, "b=?")
	}
	if err := plan.Err(); err != nil {
		t.Fatal(err)
	}
	plan.Close()
	if full {
		t.Fatal("unexpected full native lookup")
	}
	c, err := InspectDB(context.Background(), db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	child := c.Tables["child"].Schema
	covered, known := c.foreignKeyCoverage(child.ForeignKeys[0], child)
	if covered || !known {
		t.Fatalf("coverage=%v known=%v", covered, known)
	}
}
