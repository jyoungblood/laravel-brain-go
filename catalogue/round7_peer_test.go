package catalogue

import (
	"context"
	"strings"
	"testing"
)

func TestRound7RepeatedForeignKeyUsesCompatibleComparison(t *testing.T) {
	for _, item := range []struct{ name, parent, index, values string }{
		{"binary-second", "p TEXT COLLATE NOCASE,q TEXT,UNIQUE(p,q)", "a COLLATE BINARY", "'01','01'"},
		{"nocase-second", "p TEXT,q TEXT COLLATE NOCASE,UNIQUE(p,q)", "a COLLATE NOCASE", "'01','01'"},
		{"text-after-numeric", "p INTEGER,q TEXT,UNIQUE(p,q)", "a COLLATE BINARY", "1,'01'"},
	} {
		t.Run(item.name, func(t *testing.T) {
			db, _ := testDB(t)
			execute(t, db, `PRAGMA foreign_keys=ON`, `CREATE TABLE parent(`+item.parent+`)`, `CREATE TABLE child(a TEXT,FOREIGN KEY(a,a) REFERENCES parent(p,q))`, `CREATE INDEX child_lookup ON child(`+item.index+`)`, `INSERT INTO parent VALUES(`+item.values+`)`, `INSERT INTO child VALUES('01')`)
			if _, err := db.Exec(`DELETE FROM parent`); err == nil {
				t.Fatal("native FK was not enforced")
			}
			plans, err := db.Query(`EXPLAIN QUERY PLAN DELETE FROM parent`)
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
				t.Log(detail)
				indexed = indexed || strings.Contains(detail, "SEARCH child") && strings.Contains(detail, "(a=?)")
			}
			if err := plans.Err(); err != nil {
				t.Fatal(err)
			}
			plans.Close()
			if !indexed {
				t.Fatal("native single child-column lookup is not indexed")
			}
			catalogue, err := InspectDB(context.Background(), db, "sqlite")
			if err != nil {
				t.Fatal(err)
			}
			schema := catalogue.Tables["child"].Schema
			covered, known := catalogue.foreignKeyCoverage(schema.ForeignKeys[0], schema)
			if !covered || !known {
				t.Fatalf("actual indexed FK marked covered=%v known=%v", covered, known)
			}
		})
	}
}
