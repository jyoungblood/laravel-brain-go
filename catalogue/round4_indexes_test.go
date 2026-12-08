package catalogue

import (
	"context"
	"strings"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func TestCompositeForeignKeyCoverageMatchesSQLiteLookup(t *testing.T) {
	for _, item := range []struct {
		name, definition string
		covered          bool
	}{
		{"ordered", "ON child(a,b,extra)", true},
		{"permuted", "ON child(b,a,extra)", true},
		{"interleaved", "ON child(b,extra,a)", false},
		{"expression", "ON child(b,(a || ''))", false},
		{"partial", "ON child(b,a) WHERE extra='active'", false},
	} {
		t.Run(item.name, func(t *testing.T) {
			db, file := testDB(t)
			execute(t, db, `PRAGMA foreign_keys=ON`,
				`CREATE TABLE parent(a TEXT,b TEXT,PRIMARY KEY(a,b)) WITHOUT ROWID`,
				`CREATE TABLE child(a TEXT,b TEXT,extra TEXT,FOREIGN KEY(a,b) REFERENCES parent(a,b))`,
				"CREATE INDEX child_lookup "+item.definition,
				`INSERT INTO parent VALUES ('a','b')`, `INSERT INTO child VALUES ('a','b','active')`)
			if _, err := db.Exec(`DELETE FROM parent WHERE a='a' AND b='b'`); err == nil {
				t.Fatal("SQLite did not enforce foreign key")
			}
			// Inspect the actual parent-deletion FK check, not an invented child query.
			rows, err := db.Query(`EXPLAIN QUERY PLAN DELETE FROM parent WHERE a=? AND b=?`, "a", "b")
			if err != nil {
				t.Fatal(err)
			}
			var plans []string
			oracleCovered := false
			for rows.Next() {
				var id, parent, unused int
				var plan string
				if err := rows.Scan(&id, &parent, &unused, &plan); err != nil {
					t.Fatal(err)
				}
				plans = append(plans, plan)
				if strings.Contains(plan, "SEARCH child") && (strings.Contains(plan, "(a=? AND b=?)") || strings.Contains(plan, "(b=? AND a=?)")) {
					oracleCovered = true
				}
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			rows.Close()
			if oracleCovered != item.covered {
				t.Fatalf("unexpected SQLite FK plan: %v", plans)
			}
			catalogue, err := Inspect(context.Background(), "sqlite", file)
			if err != nil {
				t.Fatal(err)
			}
			scan := brain.BuildScan(brain.Graph{Nodes: []brain.Node{{ID: "child", Type: "model", Data: map[string]any{"table": "child"}}}}, nil, nil)
			Apply(scan, catalogue)
			if hasFinding := scan.Graph.IssueSummary()["securityCount"] != 0; hasFinding == oracleCovered {
				t.Fatalf("catalogue disagrees with actual FK plan %v: %v", plans, scan.Graph.Node("child").Data["security"])
			}
		})
	}
}

func TestSQLiteForeignKeyIdentifiersFollowActualColumnNames(t *testing.T) {
	db, file := testDB(t)
	execute(t, db, `PRAGMA foreign_keys=ON`,
		`CREATE TABLE "Parent Records"("Account ID" TEXT PRIMARY KEY)`,
		`CREATE TABLE "Child Records"("parent id" TEXT,FOREIGN KEY("PARENT ID") REFERENCES "PARENT RECORDS"("ACCOUNT ID"))`,
		`CREATE INDEX child_parent ON "Child Records"("parent id")`,
		`INSERT INTO "Parent Records" VALUES ('exists')`,
		`INSERT INTO "Child Records" VALUES ('exists')`)
	if _, err := db.Exec(`INSERT INTO "Child Records" VALUES ('missing')`); err == nil {
		t.Fatal("SQLite did not enforce mixed-case foreign key")
	}
	catalogue, err := Inspect(context.Background(), "sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Child Records", "CHILD RECORDS"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + quoted(name, "sqlite")).Scan(&count); err != nil || count != 1 {
			t.Fatalf("SQLite name oracle %q: count=%d err=%v", name, count, err)
		}
		scan := brain.BuildScan(brain.Graph{Nodes: []brain.Node{{ID: "child", Type: "model", Data: map[string]any{"table": name}}}}, nil, nil)
		Apply(scan, catalogue)
		if scan.Graph.Node("child").Data["schema"] == nil {
			t.Errorf("SQLite resolves %q but catalogue omits schema", name)
		}
		if count := scan.Graph.IssueSummary()["securityCount"]; count != 0 {
			t.Fatalf("mixed-case identifier falsely reports missing index: %v", scan.Graph.Node("child").Data["security"])
		}
	}
}

func TestSQLiteTableMatchingPreservesDistinctUnicodeNames(t *testing.T) {
	db, file := testDB(t)
	execute(t, db, `CREATE TABLE "ÅTable"(id INTEGER)`, `CREATE TABLE "åTable"(id INTEGER)`,
		`INSERT INTO "ÅTable" VALUES (1)`, `INSERT INTO "åTable" VALUES (1),(2)`)
	catalogue, err := Inspect(context.Background(), "sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int64{"ÅTABLE": 1, "åTABLE": 2} {
		var rows int64
		if err := db.QueryRow("SELECT COUNT(*) FROM " + quoted(name, "sqlite")).Scan(&rows); err != nil || rows != want {
			t.Fatalf("SQLite name oracle %q: %d, %v", name, rows, err)
		}
		scan := brain.BuildScan(brain.Graph{Nodes: []brain.Node{{ID: "model", Type: "model", Data: map[string]any{"table": name}}}}, nil, nil)
		Apply(scan, catalogue)
		stats, ok := scan.Graph.Node("model").Data["tableStats"].(Stats)
		if !ok || stats.Rows == nil || *stats.Rows != want {
			t.Fatalf("%q matched wrong Unicode table: %+v", name, stats)
		}
	}
	// Other engines have their own identifier rules; don't apply SQLite's
	// case folding to quoted PostgreSQL identifiers or MySQL configurations.
	for _, driver := range []string{"postgres", "mysql"} {
		catalogue.Driver = driver
		if _, ok := catalogue.table("ÅTABLE"); ok {
			t.Fatalf("SQLite name folding leaked into %s", driver)
		}
	}
}
