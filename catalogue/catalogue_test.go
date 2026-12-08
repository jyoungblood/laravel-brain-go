package catalogue

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func testDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "fixture.sqlite")
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db, file
}
func execute(t *testing.T, db *sql.DB, queries ...string) {
	t.Helper()
	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}
func TestSQLiteCatalogueLiveSchemaStatsAndReadOnly(t *testing.T) {
	db, file := testDB(t)
	execute(t, db, `PRAGMA foreign_keys=ON`, `CREATE TABLE users(id INTEGER PRIMARY KEY, email TEXT NOT NULL UNIQUE, display TEXT DEFAULT 'guest')`, `CREATE TABLE orders(id INTEGER PRIMARY KEY AUTOINCREMENT,user_id INTEGER NOT NULL,total INTEGER DEFAULT 0, FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE)`, `CREATE INDEX order_user ON orders(user_id,total)`, `CREATE TABLE "odd""name" (id INTEGER PRIMARY KEY, value TEXT)`, `INSERT INTO users(email) VALUES ('a@example.test'),('b@example.test')`, `INSERT INTO orders(user_id,total) VALUES (1,30)`)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Inspect(context.Background(), "sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Tables) != 3 {
		t.Fatal(c.Tables)
	}
	users := c.Tables["users"]
	if *users.Stats.Rows != 2 || users.Stats.RowsEstimated || users.Stats.TableBytes != nil || users.Stats.TotalBytes != nil {
		t.Fatal(users.Stats)
	}
	if !users.Schema.Columns[0].AutoIncrement || users.Schema.Columns[0].Nullable || users.Schema.Columns[1].Nullable || *users.Schema.Columns[2].Default != "'guest'" {
		t.Fatal(users.Schema.Columns)
	}
	orders := c.Tables["orders"]
	if len(orders.Schema.ForeignKeys) != 1 || orders.Schema.ForeignKeys[0].ForeignTable != "users" || *orders.Schema.ForeignKeys[0].OnDelete != "CASCADE" || !covered([]string{"user_id"}, orders.Schema.Indexes) {
		t.Fatal(orders.Schema)
	}
	after, _ := os.ReadFile(file)
	if string(before) != string(after) {
		t.Fatal("inspection wrote to database")
	}
	if _, err := Inspect(context.Background(), "sqlite", filepath.Join(t.TempDir(), "missing.sqlite")); err == nil {
		t.Fatal("missing database created")
	}
	if _, err := Inspect(context.Background(), "unknown", file); err == nil {
		t.Fatal("unknown driver accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Inspect(ctx, "sqlite", file); err == nil {
		t.Fatal("cancelled inspection succeeded")
	}
}
func TestSQLiteCompositePartialExpressionAndWithoutRowID(t *testing.T) {
	db, file := testDB(t)
	execute(t, db, `CREATE TABLE parent(a INTEGER,b INTEGER,PRIMARY KEY(a,b)) WITHOUT ROWID`, `CREATE TABLE child(a INTEGER,b INTEGER,active INTEGER,FOREIGN KEY(a,b) REFERENCES parent(a,b))`, `CREATE INDEX partial_child ON child(a,b) WHERE active=1`, `CREATE INDEX expr_child ON child(a,(b+1))`, `CREATE TABLE descending(id INTEGER PRIMARY KEY DESC)`, `CREATE TABLE generated(id INTEGER PRIMARY KEY, a INTEGER, doubled INTEGER GENERATED ALWAYS AS (a*2) STORED)`)
	c, err := Inspect(context.Background(), "sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	parent := c.Tables["parent"]
	for _, col := range parent.Schema.Columns {
		if col.AutoIncrement {
			t.Fatal("composite WITHOUT ROWID key marked autoIncrement")
		}
	}
	child := c.Tables["child"]
	if covered([]string{"a", "b"}, child.Schema.Indexes) {
		t.Fatal("partial/expression index incorrectly covers FK")
	}
	if len(child.Schema.ForeignKeys) != 1 || len(child.Schema.ForeignKeys[0].Columns) != 2 || child.Schema.ForeignKeys[0].Columns[0] != "a" || child.Schema.ForeignKeys[0].ForeignColumns[1] != "b" {
		t.Fatal(child.Schema.ForeignKeys)
	}
	if c.Tables["descending"].Schema.Columns[0].AutoIncrement {
		t.Fatal("INTEGER PRIMARY KEY DESC is not rowid alias")
	}
	if len(c.Tables["generated"].Schema.Columns) != 3 {
		t.Fatal("generated columns missing")
	}
	execute(t, db, `CREATE INDEX full_child ON child(a,b,active)`)
	c, err = Inspect(context.Background(), "sqlite", file)
	if err != nil || !covered([]string{"a", "b"}, c.Tables["child"].Schema.Indexes) {
		t.Fatal(c, err)
	}
}
func TestCatalogueApplyReplacesOldFindingsAndKeepsSource(t *testing.T) {
	db, file := testDB(t)
	execute(t, db, `CREATE TABLE users(id INTEGER PRIMARY KEY)`, `CREATE TABLE orders(id INTEGER PRIMARY KEY,user_id INTEGER REFERENCES users(id))`)
	g := brain.Graph{Meta: map[string]any{"project": "test"}, Nodes: []brain.Node{{ID: "route", Type: "route", Label: "GET /", Data: map[string]any{}}, {ID: "order", Type: "model", Label: "Order", Data: map[string]any{"table": "orders", "file": "models/order.go"}}}, Edges: []brain.Edge{{ID: "edge", Source: "route", Target: "order", Type: "uses-model"}}}
	scan := brain.BuildScan(g, map[string]string{"models/order.go": "package models"}, nil)
	c, err := Inspect(context.Background(), "sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	Apply(scan, c)
	if scan.Capabilities["liveDatabase"] != true || scan.Graph.IssueSummary()["securityCount"] != 1 || scan.Graph.Node("order").Data["schema"] == nil {
		t.Fatal(scan)
	}
	security := scan.Graph.Node("order").Data["security"].(map[string]any)
	if security["riskLevel"] != "medium" {
		t.Fatalf("schema risk=%v", security)
	}
	var findings []map[string]any
	raw, err := json.Marshal(security["issues"])
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &findings); err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0]["type"] != "MISSING_FK_INDEX" || findings[0]["severity"] != "medium" {
		t.Fatalf("schema issue=%v", findings)
	}
	message, _ := findings[0]["message"].(string)
	if !strings.Contains(message, "user_id") || !strings.Contains(message, "users") {
		t.Fatalf("schema issue lost key or referenced table: %q", message)
	}
	for _, tab := range scan.Tabs {
		if node := tab.Node("order"); node != nil && node.Data["schema"] == nil {
			t.Fatal("tab not enriched")
		}
	}
	execute(t, db, `CREATE INDEX user_fk ON orders(user_id)`)
	c, err = Inspect(context.Background(), "sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	cleanGraph := brain.Graph{Meta: map[string]any{}, Nodes: []brain.Node{{ID: "clean", Type: "model", Label: "Order", Data: map[string]any{"table": "orders"}}}}
	cleanScan := brain.BuildScan(cleanGraph, nil, nil)
	Apply(cleanScan, c)
	if _, exists := cleanScan.Graph.Node("clean").Data["security"]; exists {
		t.Fatal("clean schema created a security payload")
	}
	Apply(scan, c)
	if sec := scan.Graph.Node("order").Data["security"].(map[string]any); sec["riskLevel"] != "none" {
		t.Fatal("stale model risk badge", sec)
	}
	if scan.Graph.IssueSummary()["securityCount"] != 0 || len(scan.Sources) != 1 {
		t.Fatal("stale finding retained or sources lost", scan.Graph.IssueSummary())
	}
	for _, tab := range scan.Tabs {
		if tab.IssueSummary()["securityCount"] != 0 {
			t.Fatal("tab retained stale finding")
		}
	}
}
func TestCoveringIndexRequiresCompleteLeadingColumns(t *testing.T) {
	p := func(s string) *string { return &s }
	cases := []struct {
		name  string
		index Index
		want  bool
	}{{"exact", Index{Columns: []*string{p("a"), p("b")}}, true}, {"superset", Index{Columns: []*string{p("a"), p("b"), p("c")}}, true}, {"permuted_equality_columns", Index{Columns: []*string{p("b"), p("a")}}, true}, {"interleaved", Index{Columns: []*string{p("b"), p("c"), p("a")}}, false}, {"duplicate", Index{Columns: []*string{p("a"), p("a")}}, false}, {"missing", Index{Columns: []*string{p("a")}}, false}, {"expression", Index{Columns: []*string{p("a"), nil}}, false}, {"partial", Index{Columns: []*string{p("a"), p("b")}, Partial: true}, false}}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := covered([]string{"a", "b"}, []Index{tt.index}); got != tt.want {
				t.Fatal(got)
			}
		})
	}
	if covered(nil, nil) {
		t.Fatal("empty FK has no coverage")
	}
	if got := quoted(`unsafe";DROP TABLE users`, "postgres"); !strings.HasPrefix(got, `"unsafe""`) {
		t.Fatal(got)
	}
}

func TestStatsJSONPreservesMeasuredAndUnavailableFields(t *testing.T) {
	p := func(n int64) *int64 { return &n }
	data, err := json.Marshal(Stats{Rows: p(1402881), TableBytes: p(30220288), IndexBytes: p(12058624), TotalBytes: p(42278912), RowsEstimated: true})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"rows":1402881,"tableBytes":30220288,"indexBytes":12058624,"totalBytes":42278912,"rowsEstimated":true}`
	if string(data) != want {
		t.Fatal(string(data))
	}
	data, _ = json.Marshal(Stats{})
	if !strings.Contains(string(data), `"indexBytes":null`) {
		t.Fatal(string(data))
	}
}
