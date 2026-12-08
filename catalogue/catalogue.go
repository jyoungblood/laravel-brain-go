// Package catalogue performs opt-in, read-only database metadata inspection.
// It never boots the application, reads .env, runs migrations, or changes schema.
package catalogue

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	brain "github.com/jyoungblood/laravel-brain-go"
	_ "modernc.org/sqlite"
)

type Catalogue struct {
	Driver string           `json:"driver"`
	Tables map[string]Table `json:"tables"`
}
type Table struct {
	Schema Schema `json:"schema"`
	Stats  Stats  `json:"stats"`
}
type Schema struct {
	Table       string       `json:"table"`
	Strict      bool         `json:"strict,omitempty"`
	Columns     []Column     `json:"columns"`
	Indexes     []Index      `json:"indexes"`
	ForeignKeys []ForeignKey `json:"foreignKeys"`
}
type Column struct {
	Name          string  `json:"name"`
	Type          string  `json:"type"`
	Nullable      bool    `json:"nullable"`
	Default       *string `json:"default"`
	AutoIncrement bool    `json:"autoIncrement"`
}
type Index struct {
	Name       string    `json:"name"`
	Columns    []*string `json:"columns"`
	Collations []string  `json:"collations,omitempty"`
	Unique     bool      `json:"unique"`
	Primary    bool      `json:"primary"`
	Partial    bool      `json:"partial,omitempty"`
}
type ForeignKey struct {
	Name           string   `json:"name"`
	Columns        []string `json:"columns"`
	ForeignTable   string   `json:"foreignTable"`
	ForeignColumns []string `json:"foreignColumns"`
	OnDelete       *string  `json:"onDelete"`
	OnUpdate       *string  `json:"onUpdate"`
}
type Stats struct {
	Rows          *int64 `json:"rows"`
	TableBytes    *int64 `json:"tableBytes"`
	IndexBytes    *int64 `json:"indexBytes"`
	TotalBytes    *int64 `json:"totalBytes"`
	RowsEstimated bool   `json:"rowsEstimated"`
}

// Inspect opens an explicitly selected database. SQLite accepts an existing file
// path; MySQL uses its native driver DSN; PostgreSQL uses a URL or native DSN.
func Inspect(ctx context.Context, driver, dsn string) (Catalogue, error) {
	name := driver
	switch driver {
	case "sqlite":
		abs, err := filepath.Abs(dsn)
		if err != nil {
			return Catalogue{}, err
		}
		info, err := os.Stat(abs)
		if err != nil || !info.Mode().IsRegular() {
			return Catalogue{}, fmt.Errorf("SQLite catalogue requires an existing regular database file")
		}
		u := url.URL{Scheme: "file", Path: abs}
		q := url.Values{"mode": {"ro"}, "_pragma": {"query_only(1)"}}
		u.RawQuery = q.Encode()
		dsn = u.String()
	case "mysql":
	case "postgres":
		name = "pgx"
	default:
		return Catalogue{}, fmt.Errorf("supported catalogue drivers: sqlite, mysql, postgres")
	}
	db, err := sql.Open(name, dsn)
	if err != nil {
		return Catalogue{}, fmt.Errorf("open %s catalogue: %w", driver, err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	return InspectDB(ctx, db, driver)
}

// InspectDB collects a consistent snapshot in a read-only transaction. The caller
// retains ownership of db. It is also useful with an already restricted DB user.
func InspectDB(ctx context.Context, db *sql.DB, driver string) (Catalogue, error) {
	query := ""
	switch driver {
	case "sqlite":
		query = "SELECT name FROM main.sqlite_master WHERE type='table' AND name NOT GLOB 'sqlite_*' ORDER BY name"
	case "mysql":
		query = "SELECT TABLE_NAME AS name FROM information_schema.TABLES WHERE TABLE_SCHEMA=DATABASE() AND TABLE_TYPE='BASE TABLE' ORDER BY TABLE_NAME"
	case "postgres":
		query = "SELECT tablename::text AS name FROM pg_tables WHERE schemaname=current_schema() ORDER BY tablename"
	default:
		return Catalogue{}, fmt.Errorf("unsupported database driver %q", driver)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Catalogue{}, err
	}
	defer tx.Rollback()
	tables, err := rows(ctx, tx, query)
	if err != nil {
		return Catalogue{}, err
	}
	out := Catalogue{Driver: driver, Tables: map[string]Table{}}
	for _, table := range tables {
		name := text(table["name"])
		var value Table
		switch driver {
		case "sqlite":
			value, err = inspectSQLite(ctx, tx, name)
		case "mysql":
			value, err = inspectMySQL(ctx, tx, name)
		case "postgres":
			value, err = inspectPostgres(ctx, tx, name)
		}
		if err != nil {
			return Catalogue{}, fmt.Errorf("inspect table %q: %w", name, err)
		}
		out.Tables[name] = value
	}
	if err = tx.Commit(); err != nil {
		return Catalogue{}, err
	}
	return out, nil
}
func emptyTable(name string) Table {
	return Table{Schema: Schema{Table: name, Columns: []Column{}, Indexes: []Index{}, ForeignKeys: []ForeignKey{}}, Stats: Stats{RowsEstimated: true}}
}
func rows(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]map[string]any, error) {
	result, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer result.Close()
	columns, err := result.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for result.Next() {
		values := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		if err = result.Scan(dest...); err != nil {
			return nil, err
		}
		row := map[string]any{}
		for i, column := range columns {
			row[strings.ToLower(column)] = values[i]
		}
		out = append(out, row)
	}
	return out, result.Err()
}
func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return fmt.Sprint(x)
	}
}
func pointer(v any) *string {
	if v == nil {
		return nil
	}
	s := text(v)
	return &s
}
func integer(v any) int64 { n, _ := strconv.ParseInt(text(v), 10, 64); return n }
func intPointer(v any) *int64 {
	if v == nil {
		return nil
	}
	n := integer(v)
	return &n
}

// PostgreSQL uses a negative estimate when a table has never been analyzed.
// Preserve that absence instead of presenting it as an estimated empty table.
func rowEstimate(v any) *int64 {
	n := intPointer(v)
	if n != nil && *n < 0 {
		return nil
	}
	return n
}
func quoted(s, driver string) string {
	q := "\""
	if driver == "mysql" {
		q = "`"
	}
	return q + strings.ReplaceAll(s, q, q+q) + q
}
func addIndex(schema *Schema, row map[string]any) {
	name := text(row["name"])
	for i := range schema.Indexes {
		if schema.Indexes[i].Name == name {
			schema.Indexes[i].Columns = append(schema.Indexes[i].Columns, pointer(row["column_name"]))
			return
		}
	}
	schema.Indexes = append(schema.Indexes, Index{Name: name, Columns: []*string{pointer(row["column_name"])}, Unique: truth(row["is_unique"]), Primary: truth(row["is_primary"]), Partial: truth(row["is_partial"])})
}
func truth(v any) bool {
	s := strings.ToLower(text(v))
	return s == "1" || s == "true" || s == "t" || s == "yes"
}
func addFK(schema *Schema, name, column, foreignTable, foreignColumn string, onDelete, onUpdate *string) {
	for i := range schema.ForeignKeys {
		if schema.ForeignKeys[i].Name == name {
			schema.ForeignKeys[i].Columns = append(schema.ForeignKeys[i].Columns, column)
			schema.ForeignKeys[i].ForeignColumns = append(schema.ForeignKeys[i].ForeignColumns, foreignColumn)
			return
		}
	}
	schema.ForeignKeys = append(schema.ForeignKeys, ForeignKey{Name: name, Columns: []string{column}, ForeignTable: foreignTable, ForeignColumns: []string{foreignColumn}, OnDelete: onDelete, OnUpdate: onUpdate})
}

// Direct PRAGMAs cannot be shadowed by legal application tables named
// pragma_table_xinfo, etc. Explicit main qualification keeps temporary tables
// from substituting different schema facts for the inventory's main tables.
// pragma and order are internal constants; the application name is quoted.
func sqlitePragma(ctx context.Context, tx *sql.Tx, pragma, name string, order ...string) ([]map[string]any, error) {
	result, err := rows(ctx, tx, "PRAGMA main."+pragma+"("+quoted(name, "sqlite")+")")
	if err != nil {
		return nil, err
	}
	sort.SliceStable(result, func(i, j int) bool {
		for _, key := range order {
			a, b := integer(result[i][key]), integer(result[j][key])
			if a != b {
				return a < b
			}
		}
		return false
	})
	return result, nil
}

func inspectSQLite(ctx context.Context, tx *sql.Tx, name string) (Table, error) {
	out := emptyTable(name)
	tables, err := sqlitePragma(ctx, tx, "table_list", name)
	if err != nil {
		return out, err
	}
	if len(tables) != 1 {
		return out, fmt.Errorf("main table %q is absent or ambiguous", name)
	}
	out.Schema.Strict = truth(tables[0]["strict"])
	columns, err := sqlitePragma(ctx, tx, "table_xinfo", name, "cid")
	if err != nil {
		return out, err
	}
	pk := map[int64]string{}
	for _, r := range columns {
		key := integer(r["pk"])
		if key > 0 {
			pk[key] = text(r["name"])
		}
		out.Schema.Columns = append(out.Schema.Columns, Column{Name: text(r["name"]), Type: text(r["type"]), Nullable: integer(r["notnull"]) == 0, Default: pointer(r["dflt_value"])})
	}
	order := []int64{}
	for key := range pk {
		order = append(order, key)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	primary := Index{Name: "PRIMARY", Unique: true, Primary: true, Columns: []*string{}}
	for _, key := range order {
		value := pk[key]
		primary.Columns = append(primary.Columns, &value)
	}
	indexes, err := sqlitePragma(ctx, tx, "index_list", name, "seq")
	if err != nil {
		return out, err
	}
	realPK := false
	for _, r := range indexes {
		index := Index{Name: text(r["name"]), Unique: integer(r["unique"]) == 1, Primary: text(r["origin"]) == "pk", Partial: integer(r["partial"]) == 1, Columns: []*string{}}
		if index.Primary {
			realPK = true
		}
		cols, e := sqlitePragma(ctx, tx, "index_xinfo", index.Name, "seqno")
		if e != nil {
			return out, e
		}
		for _, c := range cols {
			if !truth(c["key"]) {
				continue
			}
			index.Columns = append(index.Columns, pointer(c["name"]))
			index.Collations = append(index.Collations, text(c["coll"]))
		}
		out.Schema.Indexes = append(out.Schema.Indexes, index)
	}
	if len(primary.Columns) > 0 && !realPK {
		// Without a physical PK index, SQLite uses the INTEGER rowid key.
		primary.Collations = []string{"BINARY"}
		out.Schema.Indexes = append([]Index{primary}, out.Schema.Indexes...)
	}
	if len(primary.Columns) == 1 && !realPK {
		for i := range out.Schema.Columns {
			c := &out.Schema.Columns[i]
			c.AutoIncrement = c.Name == *primary.Columns[0] && strings.EqualFold(c.Type, "INTEGER")
			if c.AutoIncrement {
				// A rowid alias always stores an integer even when NULL is inserted.
				// Other ordinary SQLite primary keys can actually contain NULL.
				c.Nullable = false
			}
		}
	}
	foreignKeys, err := sqlitePragma(ctx, tx, "foreign_key_list", name, "id", "seq")
	if err != nil {
		return out, err
	}
	for _, r := range foreignKeys {
		addFK(&out.Schema, "fk_"+text(r["id"]), text(r["from"]), text(r["table"]), text(r["to"]), pointer(r["on_delete"]), pointer(r["on_update"]))
	}
	for i := range out.Schema.ForeignKeys {
		fk := &out.Schema.ForeignKeys[i]
		if len(fk.ForeignColumns) == 0 || fk.ForeignColumns[0] != "" {
			continue
		}
		// REFERENCES parent without a column list uses its primary key, in PK
		// order (which need not equal declaration order). PRAGMA reports NULL
		// for these targets; resolve only when the actual key has matching arity.
		keys, err := sqlitePragma(ctx, tx, "table_xinfo", fk.ForeignTable, "pk")
		if err != nil {
			return out, err
		}
		primaryKeys := keys[:0]
		for _, key := range keys {
			if integer(key["pk"]) > 0 {
				primaryKeys = append(primaryKeys, key)
			}
		}
		if len(primaryKeys) == len(fk.Columns) {
			for j, key := range primaryKeys {
				fk.ForeignColumns[j] = text(key["name"])
			}
		}
	}
	var count int64
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM main."+quoted(name, "sqlite")).Scan(&count); err != nil {
		return out, err
	}
	out.Stats.Rows = &count
	out.Stats.RowsEstimated = false
	return out, nil
}
func inspectMySQL(ctx context.Context, tx *sql.Tx, name string) (Table, error) {
	out := emptyTable(name)
	columns, err := rows(ctx, tx, "SELECT COLUMN_NAME,COLUMN_TYPE,IS_NULLABLE,COLUMN_DEFAULT,EXTRA FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME=? ORDER BY ORDINAL_POSITION", name)
	if err != nil {
		return out, err
	}
	for _, r := range columns {
		out.Schema.Columns = append(out.Schema.Columns, Column{Name: text(r["column_name"]), Type: text(r["column_type"]), Nullable: text(r["is_nullable"]) == "YES", Default: pointer(r["column_default"]), AutoIncrement: strings.Contains(text(r["extra"]), "auto_increment")})
	}
	indexes, err := rows(ctx, tx, "SELECT INDEX_NAME,COLUMN_NAME,NON_UNIQUE FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME=? ORDER BY INDEX_NAME,SEQ_IN_INDEX", name)
	if err != nil {
		return out, err
	}
	for _, r := range indexes {
		addIndex(&out.Schema, map[string]any{"name": r["index_name"], "column_name": r["column_name"], "is_unique": integer(r["non_unique"]) == 0, "is_primary": text(r["index_name"]) == "PRIMARY"})
	}
	foreignKeys, err := rows(ctx, tx, "SELECT k.CONSTRAINT_NAME,k.COLUMN_NAME,k.REFERENCED_TABLE_NAME,k.REFERENCED_COLUMN_NAME,r.DELETE_RULE,r.UPDATE_RULE FROM information_schema.KEY_COLUMN_USAGE k JOIN information_schema.REFERENTIAL_CONSTRAINTS r ON r.CONSTRAINT_SCHEMA=k.CONSTRAINT_SCHEMA AND r.CONSTRAINT_NAME=k.CONSTRAINT_NAME AND r.TABLE_NAME=k.TABLE_NAME WHERE k.TABLE_SCHEMA=DATABASE() AND k.TABLE_NAME=? AND k.REFERENCED_TABLE_NAME IS NOT NULL ORDER BY k.CONSTRAINT_NAME,k.ORDINAL_POSITION", name)
	if err != nil {
		return out, err
	}
	for _, r := range foreignKeys {
		addFK(&out.Schema, text(r["constraint_name"]), text(r["column_name"]), text(r["referenced_table_name"]), text(r["referenced_column_name"]), pointer(r["delete_rule"]), pointer(r["update_rule"]))
	}
	stats, err := rows(ctx, tx, "SELECT TABLE_ROWS,DATA_LENGTH,INDEX_LENGTH FROM information_schema.TABLES WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME=?", name)
	if err != nil {
		return out, err
	}
	if len(stats) == 1 {
		r := stats[0]
		out.Stats.Rows = intPointer(r["table_rows"])
		out.Stats.TableBytes = intPointer(r["data_length"])
		out.Stats.IndexBytes = intPointer(r["index_length"])
		if out.Stats.TableBytes != nil && out.Stats.IndexBytes != nil {
			sum := *out.Stats.TableBytes + *out.Stats.IndexBytes
			out.Stats.TotalBytes = &sum
		}
	}
	return out, nil
}
func inspectPostgres(ctx context.Context, tx *sql.Tx, name string) (Table, error) {
	out := emptyTable(name)
	columns, err := rows(ctx, tx, "SELECT column_name::text,data_type::text,is_nullable::text,column_default::text,is_identity::text FROM information_schema.columns WHERE table_schema=current_schema() AND table_name=$1 ORDER BY ordinal_position", name)
	if err != nil {
		return out, err
	}
	for _, r := range columns {
		out.Schema.Columns = append(out.Schema.Columns, Column{Name: text(r["column_name"]), Type: text(r["data_type"]), Nullable: text(r["is_nullable"]) == "YES", Default: pointer(r["column_default"]), AutoIncrement: text(r["is_identity"]) == "YES" || strings.Contains(text(r["column_default"]), "nextval(")})
	}
	indexes, err := rows(ctx, tx, "SELECT ix.relname::text AS name,i.indisunique AS is_unique,i.indisprimary AS is_primary,(i.indpred IS NOT NULL) AS is_partial,a.attname::text AS column_name FROM pg_class t JOIN pg_namespace ns ON ns.oid=t.relnamespace JOIN pg_index i ON i.indrelid=t.oid JOIN pg_class ix ON ix.oid=i.indexrelid JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS k(attnum,pos) ON true LEFT JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum=k.attnum WHERE ns.nspname=current_schema() AND t.relname=$1 AND i.indisvalid AND k.pos <= i.indnkeyatts ORDER BY ix.relname,k.pos", name)
	if err != nil {
		return out, err
	}
	for _, r := range indexes {
		addIndex(&out.Schema, r)
	}
	foreignKeys, err := rows(ctx, tx, "SELECT c.conname::text AS name,a.attname::text AS column_name,ft.relname::text AS foreign_table,fa.attname::text AS foreign_column,c.confdeltype::text AS on_delete,c.confupdtype::text AS on_update FROM pg_constraint c JOIN pg_class t ON t.oid=c.conrelid JOIN pg_namespace ns ON ns.oid=t.relnamespace JOIN pg_class ft ON ft.oid=c.confrelid JOIN LATERAL unnest(c.conkey,c.confkey) WITH ORDINALITY AS k(local_key,foreign_key,pos) ON true JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum=k.local_key JOIN pg_attribute fa ON fa.attrelid=ft.oid AND fa.attnum=k.foreign_key WHERE c.contype='f' AND ns.nspname=current_schema() AND t.relname=$1 ORDER BY c.conname,k.pos", name)
	if err != nil {
		return out, err
	}
	for _, r := range foreignKeys {
		onDelete, onUpdate := pgAction(text(r["on_delete"])), pgAction(text(r["on_update"]))
		addFK(&out.Schema, text(r["name"]), text(r["column_name"]), text(r["foreign_table"]), text(r["foreign_column"]), &onDelete, &onUpdate)
	}
	stats, err := rows(ctx, tx, "SELECT c.reltuples::bigint AS rows_count,pg_table_size(c.oid) AS table_bytes,pg_indexes_size(c.oid) AS index_bytes,pg_total_relation_size(c.oid) AS total_bytes FROM pg_class c JOIN pg_namespace ns ON ns.oid=c.relnamespace WHERE ns.nspname=current_schema() AND c.relname=$1", name)
	if err != nil {
		return out, err
	}
	if len(stats) == 1 {
		r := stats[0]
		out.Stats.Rows = rowEstimate(r["rows_count"])
		out.Stats.TableBytes = intPointer(r["table_bytes"])
		out.Stats.IndexBytes = intPointer(r["index_bytes"])
		out.Stats.TotalBytes = intPointer(r["total_bytes"])
	}
	return out, nil
}
func pgAction(s string) string {
	return map[string]string{"a": "NO ACTION", "r": "RESTRICT", "c": "CASCADE", "n": "SET NULL", "d": "SET DEFAULT"}[s]
}

// Apply overlays verified catalogue facts and rebuilds tabs and issue summaries.
// A failed Inspect must not call Apply, so the last successful snapshot survives.
func Apply(scan *brain.Scan, c Catalogue) {
	for i := range scan.Graph.Nodes {
		n := &scan.Graph.Nodes[i]
		security, _ := n.Data["security"].(map[string]any)
		issues := []map[string]any{}
		raw, _ := json.Marshal(security["issues"])
		_ = json.Unmarshal(raw, &issues)
		kept := []map[string]any{}
		for _, issue := range issues {
			if issue["origin"] != "database-catalogue" {
				kept = append(kept, issue)
			}
		}
		if security != nil {
			security["issues"] = kept
		}
		if n.Type != "model" {
			continue
		}
		name, _ := n.Data["table"].(string)
		table, ok := c.table(name)
		if !ok {
			delete(n.Data, "schema")
			delete(n.Data, "tableStats")
			delete(n.Data, "schemaSource")
			continue
		}
		n.Data["schema"] = table.Schema
		n.Data["tableStats"] = table.Stats
		n.Data["schemaSource"] = c.Driver + " database catalogue"
		for _, fk := range table.Schema.ForeignKeys {
			indexCovered, coverageKnown := c.foreignKeyCoverage(fk, table.Schema)
			if indexCovered {
				continue
			}
			issue := map[string]any{"id": brain.Digest("fk:" + table.Schema.Table + ":" + fk.Name), "origin": "database-catalogue", "type": "MISSING_FK_INDEX", "severity": "medium", "message": "Foreign key " + fk.Name + " (" + strings.Join(fk.Columns, ", ") + ") referencing " + fk.ForeignTable + " has no index covering its leading columns", "file": n.Data["file"], "line": n.Data["line"]}
			if !coverageKnown {
				issue["type"] = "FK_INDEX_COVERAGE_UNKNOWN"
				issue["severity"] = "low"
				issue["message"] = "Foreign key " + fk.Name + " index coverage is unknown: SQLite comparison metadata or partial-index predicates do not establish whether a usable index exists"
			} else if c.Driver == "sqlite" {
				issue["message"] = "Foreign key " + fk.Name + " (" + strings.Join(fk.Columns, ", ") + ") referencing " + fk.ForeignTable + " has no leading index with compatible comparison collations and affinities"
			}
			kept = append(kept, issue)
		}
		if len(kept) > 0 {
			if security == nil {
				security = map[string]any{}
			}
			security["issues"] = kept
			n.Data["security"] = security
		}
	}
	// Preserve lifecycle capture time and scanner capabilities while recomputing views.
	rebuilt := brain.BuildScan(scan.Graph, scan.Sources, scan.Diagnostics)
	for key, value := range scan.Capabilities {
		rebuilt.Capabilities[key] = value
	}
	for key, value := range scan.Manifest {
		if _, ok := rebuilt.Manifest[key]; !ok {
			rebuilt.Manifest[key] = value
		}
	}
	rebuilt.Capabilities["liveDatabase"] = true
	rebuilt.Capabilities["databaseDriver"] = c.Driver
	*scan = *rebuilt
}

func (c Catalogue) table(name string) (Table, bool) {
	if table, exists := c.Tables[name]; exists {
		return table, true
	}
	if c.Driver != "sqlite" {
		return Table{}, false
	}
	// SQLite folds ASCII identifier case even for quoted names. Unicode letters
	// remain distinct; strings.EqualFold would merge legal separate tables.
	key := sqliteIdentifier(name)
	for actual, table := range c.Tables {
		if sqliteIdentifier(actual) == key {
			return table, true
		}
	}
	return Table{}, false
}

func sqliteIdentifier(name string) string {
	bytes := []byte(name)
	for i, c := range bytes {
		if c >= 'A' && c <= 'Z' {
			bytes[i] = c + ('a' - 'A')
		}
	}
	return string(bytes)
}
func covered(columns []string, indexes []Index) bool {
	if len(columns) == 0 {
		return false
	}
	for _, index := range indexes {
		if index.Partial || len(index.Columns) < len(columns) {
			continue
		}
		// A foreign-key lookup constrains every key column by equality. Any
		// permutation of those columns in the leading index positions supports
		// the lookup; an unconstrained or expression column in between does not.
		remaining := map[string]int{}
		for _, name := range columns {
			remaining[name]++
		}
		ok := true
		for _, column := range index.Columns[:len(columns)] {
			if column == nil || remaining[*column] == 0 {
				ok = false
				break
			}
			remaining[*column]--
		}
		if ok {
			return true
		}
	}
	return false
}
