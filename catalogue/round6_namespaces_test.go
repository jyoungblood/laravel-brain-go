package catalogue

import (
	"context"
	"testing"
)

func TestRound6SQLiteInspectionKeepsMainSchemaWithTemporaryShadows(t *testing.T) {
	db, _ := testDB(t)
	execute(t, db,
		`CREATE TABLE parent(id INTEGER PRIMARY KEY)`,
		`CREATE TABLE child(id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parent)`,
		`CREATE INDEX child_parent ON child(parent_id)`,
		`INSERT INTO parent VALUES(1)`,
		`INSERT INTO child VALUES(1,1),(2,1)`,
		`CREATE TEMP TABLE parent(other TEXT PRIMARY KEY)`,
		`CREATE TEMP TABLE child(shadow TEXT)`,
		`CREATE INDEX temp.child_parent ON child(shadow)`,
		`INSERT INTO temp.child VALUES('temporary')`)
	got, err := InspectDB(context.Background(), db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	child := got.Tables["child"]
	if len(child.Schema.Columns) != 2 || child.Schema.Columns[0].Name != "id" || child.Schema.Columns[1].Name != "parent_id" {
		t.Errorf("temporary table replaced main columns: %+v", child.Schema.Columns)
	}
	if child.Stats.Rows == nil || *child.Stats.Rows != 2 {
		t.Errorf("main rows=%v, want2", child.Stats.Rows)
	}
	if len(child.Schema.ForeignKeys) != 1 || len(child.Schema.ForeignKeys[0].ForeignColumns) != 1 || child.Schema.ForeignKeys[0].ForeignColumns[0] != "id" {
		t.Errorf("main FK lost or resolved against temp parent: %+v", child.Schema.ForeignKeys)
	}
	found := false
	for _, index := range child.Schema.Indexes {
		if index.Name == "child_parent" && len(index.Columns) == 1 && index.Columns[0] != nil && *index.Columns[0] == "parent_id" {
			found = true
		}
	}
	if !found {
		t.Errorf("main index shadowed: %+v", child.Schema.Indexes)
	}
}

func TestRound6SQLiteInspectionAllowsPragmaNamedApplicationTables(t *testing.T) {
	db, _ := testDB(t)
	execute(t, db,
		`CREATE TABLE pragma_table_list(id INTEGER PRIMARY KEY)`,
		`CREATE TABLE pragma_table_xinfo(id INTEGER PRIMARY KEY)`,
		`CREATE TABLE pragma_index_list(id INTEGER PRIMARY KEY)`,
		`CREATE TABLE pragma_index_xinfo(id INTEGER PRIMARY KEY)`,
		`CREATE TABLE pragma_foreign_key_list(id INTEGER PRIMARY KEY)`,
		`CREATE TABLE child(parent INTEGER REFERENCES pragma_table_xinfo)`,
		`CREATE INDEX child_parent ON child(parent)`)
	got, err := InspectDB(context.Background(), db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tables) != 6 {
		t.Fatalf("missing legal tables: %v", got.Tables)
	}
	if got.Tables["pragma_table_xinfo"].Schema.Columns[0].Name != "id" {
		t.Fatal("wrong introspection")
	}
}
