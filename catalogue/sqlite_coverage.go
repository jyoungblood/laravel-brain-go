package catalogue

import "strings"

// foreignKeyCoverage distinguishes verified absence from incomplete comparison
// metadata. SQLite compares foreign keys using the parent column's collation,
// which may differ from the child's declared collation and its default index.
func (c Catalogue) foreignKeyCoverage(fk ForeignKey, schema Schema) (bool, bool) {
	covered, known := c.foreignKeyCoverageWithoutPartial(fk, schema)
	if c.Driver != "sqlite" || covered || !known {
		return covered, known
	}
	// PRAGMA identifies partial indexes but does not establish whether their
	// predicates cover this lookup. If their keys/comparisons could work,
	// report uncertainty instead of asserting that a usable index is absent.
	possible := schema
	possible.Indexes = append([]Index{}, schema.Indexes...)
	partial := false
	for i := range possible.Indexes {
		partial = partial || possible.Indexes[i].Partial
		possible.Indexes[i].Partial = false
	}
	if partial {
		if possibleCoverage, possibleKnown := c.foreignKeyCoverageWithoutPartial(fk, possible); possibleCoverage || !possibleKnown {
			return false, false
		}
	}
	return covered, known
}

func (c Catalogue) foreignKeyCoverageWithoutPartial(fk ForeignKey, schema Schema) (bool, bool) {
	if c.Driver != "sqlite" {
		return covered(fk.Columns, schema.Indexes), true
	}
	candidates := []Index{}
	for _, index := range schema.Indexes {
		if sqliteIndexPositions(fk.Columns, index, false) != nil {
			candidates = append(candidates, index)
		}
	}
	if len(candidates) == 0 {
		return false, true
	}
	parent, exists := c.table(fk.ForeignTable)
	if !exists || len(fk.Columns) != len(fk.ForeignColumns) {
		return false, false
	}
	usableComparison := make([]bool, len(fk.ForeignColumns))
	for i, name := range fk.ForeignColumns {
		parentColumn, parentKnown := sqliteColumn(parent.Schema, name)
		childColumn, childKnown := sqliteColumn(schema, fk.Columns[i])
		if !parentKnown || !childKnown {
			return false, false
		}
		// SQLite's FK comparison applies the parent affinity. Numeric
		// comparison cannot seek an index storing text/blob child values.
		usableComparison[i] = !sqliteNumericAffinity(parentColumn.Type, parent.Schema.Strict) || sqliteNumericAffinity(childColumn.Type, schema.Strict)
	}
	// A valid SQLite FK has a matching unique parent key whose collations
	// equal the parent's declared column collations. PRAGMA does not expose
	// those declarations directly. If multiple unique keys disagree, require
	// coverage for every possible comparison rather than guessing one.
	possibilities, supported := 0, 0
	for _, key := range parent.Schema.Indexes {
		positions := sqliteIndexPositions(fk.ForeignColumns, key, true)
		if !key.Unique || positions == nil {
			continue
		}
		comparison := make([]string, len(positions))
		for i, position := range positions {
			if position >= len(key.Collations) || key.Collations[position] == "" {
				return false, false
			}
			comparison[i] = sqliteIdentifier(key.Collations[position])
		}
		possibilities++
		for _, index := range candidates {
			positions := sqliteIndexPositions(fk.Columns, index, false)
			if sqliteRowIDIndex(schema, index) {
				supported++
				break
			}
			matches := true
			lastPosition := 0
			for _, position := range positions {
				lastPosition = max(lastPosition, position)
			}
			// Every leading index slot must be usable, including repeated
			// columns with a different collation. A repeated FK column may
			// supply several equality comparisons; any compatible one can
			// constrain that stored value, with the others checked afterward.
			for position := 0; position <= lastPosition; position++ {
				if position >= len(index.Collations) || index.Collations[position] == "" {
					return false, false
				}
				compatible := false
				for i, column := range fk.Columns {
					if sqliteIdentifier(*index.Columns[position]) == sqliteIdentifier(column) && usableComparison[i] && sqliteIdentifier(index.Collations[position]) == comparison[i] {
						compatible = true
					}
				}
				matches = matches && compatible
			}
			if matches {
				supported++
				break
			}
		}
	}
	if possibilities == 0 || (supported > 0 && supported < possibilities) {
		return false, false
	}
	return supported == possibilities, true
}

// sqliteIndexPositions maps each FK column to its position in the leading
// index segment. SQLite identifiers fold ASCII case, including quoted names.
func sqliteIndexPositions(columns []string, index Index, exact bool) []int {
	if len(columns) == 0 || index.Partial {
		return nil
	}
	// Repeated child constraints and repeated index columns refer to the
	// same stored value. Every index column before the full key is covered
	// must be constrained, but it need not contribute a new FK column.
	if !exact {
		wanted := map[string]bool{}
		for _, column := range columns {
			wanted[sqliteIdentifier(column)] = true
		}
		found := map[string]int{}
		for position, column := range index.Columns {
			if column == nil || !wanted[sqliteIdentifier(*column)] {
				return nil
			}
			name := sqliteIdentifier(*column)
			if _, exists := found[name]; !exists {
				found[name] = position
			}
			if len(found) == len(wanted) {
				positions := make([]int, len(columns))
				for i, column := range columns {
					positions[i] = found[sqliteIdentifier(column)]
				}
				return positions
			}
		}
		return nil
	}
	// A parent unique key must retain its exact arity and distinct slots.
	leading := len(columns)
	if len(index.Columns) != leading {
		return nil
	}

	positions := make([]int, len(columns))
	used := make([]bool, leading)
	for i, column := range columns {
		found := false
		for j, actual := range index.Columns[:leading] {
			if !used[j] && actual != nil && sqliteIdentifier(*actual) == sqliteIdentifier(column) {
				positions[i], used[j], found = j, true, true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return positions
}

func sqliteColumn(schema Schema, name string) (Column, bool) {
	for _, column := range schema.Columns {
		if sqliteIdentifier(column.Name) == sqliteIdentifier(name) {
			return column, true
		}
	}
	return Column{}, false
}

// Affinity uses SQLite's documented substring rules, in this order. STRICT
// ANY is the exception: unlike ordinary ANY, it preserves values without
// numeric coercion. INTEGER, REAL and NUMERIC share comparison compatibility.
func sqliteNumericAffinity(declared string, strict bool) bool {
	typ := strings.ToUpper(declared)
	if strings.Contains(typ, "INT") {
		return true
	}
	if strings.Contains(typ, "CHAR") || strings.Contains(typ, "CLOB") || strings.Contains(typ, "TEXT") || strings.Contains(typ, "BLOB") || typ == "" || (strict && typ == "ANY") {
		return false
	}
	return true
}

// Rowid lookup compares the integer key itself, independent of text collations.
func sqliteRowIDIndex(schema Schema, index Index) bool {
	if !index.Primary || len(index.Columns) != 1 || index.Columns[0] == nil {
		return false
	}
	column, exists := sqliteColumn(schema, *index.Columns[0])
	return exists && column.AutoIncrement
}
