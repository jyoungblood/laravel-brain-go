package catalogue

import (
	"context"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func TestRowEstimatesDistinguishUnavailableFromEmpty(t *testing.T) {
	for _, raw := range []any{nil, int64(-1), []byte("-1")} {
		if got := rowEstimate(raw); got != nil {
			t.Errorf("unavailable estimate %v became %d", raw, *got)
		}
	}
	for _, raw := range []int64{0, 1, 1402881} {
		if got := rowEstimate(raw); got == nil || *got != raw {
			t.Errorf("known estimate %d lost: %v", raw, got)
		}
	}
}

func TestSQLiteCatalogueMatchesActualPrimaryKeyNullability(t *testing.T) {
	db, file := testDB(t)
	execute(t, db,
		`CREATE TABLE ordinary(id TEXT PRIMARY KEY)`,
		`CREATE TABLE composite(a TEXT,b TEXT,PRIMARY KEY(a,b))`,
		`CREATE TABLE descending(id INTEGER PRIMARY KEY DESC)`,
		`CREATE TABLE required(id TEXT PRIMARY KEY NOT NULL)`,
		`CREATE TABLE strict_key(id TEXT PRIMARY KEY) STRICT`,
		`CREATE TABLE without_rowid(id TEXT PRIMARY KEY) WITHOUT ROWID`,
		`CREATE TABLE alias(id INTEGER PRIMARY KEY)`)
	for _, table := range []string{"ordinary", "composite", "descending"} {
		execute(t, db, `INSERT INTO `+quoted(table, "sqlite")+` DEFAULT VALUES`)
	}
	for _, table := range []string{"required", "strict_key", "without_rowid"} {
		if _, err := db.Exec(`INSERT INTO ` + quoted(table, "sqlite") + ` DEFAULT VALUES`); err == nil {
			t.Fatalf("test oracle: %s accepted NULL", table)
		}
	}
	execute(t, db, `INSERT INTO alias DEFAULT VALUES`)
	c, err := Inspect(context.Background(), "sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	for table, nullable := range map[string]bool{"ordinary": true, "composite": true, "descending": true, "required": false, "strict_key": false, "without_rowid": false, "alias": false} {
		for _, col := range c.Tables[table].Schema.Columns {
			if col.Nullable != nullable {
				t.Errorf("%s.%s nullable=%t want%t", table, col.Name, col.Nullable, nullable)
			}
		}
	}
}

func TestSQLiteCatalogueKeepsLegalNamesAndResolvesImplicitForeignKeys(t *testing.T) {
	db, file := testDB(t)
	execute(t, db, `PRAGMA foreign_keys=ON`,
		`CREATE TABLE sqlitecache(id INTEGER PRIMARY KEY)`,
		`CREATE TABLE parent(a TEXT,b TEXT,PRIMARY KEY(b,a)) WITHOUT ROWID`,
		`CREATE TABLE child(a TEXT,b TEXT,FOREIGN KEY(a,b) REFERENCES parent)`,
		`INSERT INTO parent VALUES ('first','second')`,
		`INSERT INTO child VALUES ('second','first')`)
	if _, err := db.Exec(`INSERT INTO child VALUES ('bad','target')`); err == nil {
		t.Fatal("foreign-key oracle didn't enforce target")
	}
	c, err := Inspect(context.Background(), "sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Tables["sqlitecache"]; !ok {
		t.Error("legal user table filtered as internal")
	}
	fk := c.Tables["child"].Schema.ForeignKeys[0]
	if len(fk.ForeignColumns) != 2 || fk.ForeignColumns[0] != "b" || fk.ForeignColumns[1] != "a" {
		t.Fatalf("implicit referenced key=%v", fk.ForeignColumns)
	}
}

func TestCatalogueRemovalClearsAllLiveSchemaEvidence(t *testing.T) {
	g := brain.Graph{Nodes: []brain.Node{{ID: "model", Type: "model", Data: map[string]any{"table": "items"}}}}
	scan := brain.BuildScan(g, nil, nil)
	Apply(scan, Catalogue{Driver: "sqlite", Tables: map[string]Table{"items": emptyTable("items")}})
	Apply(scan, Catalogue{Driver: "sqlite", Tables: map[string]Table{}})
	for _, key := range []string{"schema", "tableStats", "schemaSource"} {
		if _, ok := scan.Graph.Node("model").Data[key]; ok {
			t.Errorf("removed table retains %s", key)
		}
	}
}
