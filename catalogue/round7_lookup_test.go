package catalogue

import (
	"context"
	"strings"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func TestRound7RepeatedForeignKeyColumnsUseActualSQLiteIndex(t *testing.T) {
	for _, item := range []struct {
		name, columns, index, plan string
		covered                    bool
	}{
		{"repeated", "a,a", "a", "(a=?)", true},
		{"repeated-index", "a,a", "a,a", "(a=? AND a=?)", true},
		{"gap", "a,a", "extra,a", "(a=?)", false},
		{"expression", "a,a", "abs(a)", "(a=?)", false},
		{"duplicate-leading-index", "a,b", "a,a,b", "(a=? AND a=? AND b=?)", true},
		{"permuted", "a,a,b", "b,a", "(b=? AND a=?)", true},
		{"interleaved", "a,a,b", "a,extra,b", "(a=? AND b=?)", false},
	} {
		t.Run(item.name, func(t *testing.T) {
			db, _ := testDB(t)
			parentColumns := "p,q"
			parentValues := ""
			for _, column := range strings.Split(item.columns, ",") {
				if parentValues != "" {
					parentValues += ","
				}
				if column == "a" {
					parentValues += "1"
				} else {
					parentValues += "2"
				}
			}
			if strings.Count(item.columns, ",") == 2 {
				parentColumns = "p,q,r"
			}
			execute(t, db, `PRAGMA foreign_keys=ON`, `CREATE TABLE parent(p INTEGER,q INTEGER,r INTEGER,UNIQUE(`+parentColumns+`))`, `CREATE TABLE child(a INTEGER,b INTEGER,extra INTEGER,FOREIGN KEY(`+item.columns+`) REFERENCES parent(`+parentColumns+`))`, `CREATE INDEX child_lookup ON child(`+item.index+`)`, `INSERT INTO parent (`+parentColumns+`) VALUES (`+parentValues+`)`, `INSERT INTO child VALUES(1,2,3)`)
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
				indexed = indexed || (strings.Contains(detail, "SEARCH child") && strings.Contains(detail, item.plan))
			}
			if err := plan.Err(); err != nil {
				t.Fatal(err)
			}
			plan.Close()
			if indexed != item.covered {
				t.Fatalf("unexpected native plan full coverage=%v want=%v", indexed, item.covered)
			}
			catalogue, err := InspectDB(context.Background(), db, "sqlite")
			if err != nil {
				t.Fatal(err)
			}
			scan := brain.BuildScan(brain.Graph{Nodes: []brain.Node{{ID: "child", Type: "model", Data: map[string]any{"table": "child"}}}}, nil, nil)
			Apply(scan, catalogue)
			if got := scan.Graph.IssueSummary()["securityCount"] == 0; got != indexed {
				t.Fatalf("catalogue coverage=%v actual full index=%v", got, indexed)
			}
		})
	}
}
