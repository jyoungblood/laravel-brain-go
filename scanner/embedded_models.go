package scanner

import (
	"go/ast"
	"strings"
)

type modelField struct {
	name, column, typ string
	nullable, hidden  bool
}

// modelFields follows the native db.Fields rules: anonymous structs flatten,
// db:",embed" adds a prefix, and relationship/aggregate tags are not columns.
// Relationships themselves are intentionally not inherited: Laravel v0.2's
// model.relationsOf inspects only direct fields.
func (a *analyzer) modelFields(s *symbol, visiting map[string]bool) []modelField {
	if visiting[s.name] {
		a.diag("recursive-model-embedding", s.file.rel, a.line(s.decl), "Recursive embedded model fields cannot be flattened")
		return nil
	}
	visiting[s.name] = true
	defer delete(visiting, s.name)
	st, ok := s.typ.Type.(*ast.StructType)
	if !ok {
		return nil
	}
	out := []modelField{}
	for _, field := range st.Fields.List {
		tag := tags(field)
		db := strings.Split(tag.Get("db"), ",")
		if _, relationship := tag.Lookup("model"); db[0] == "-" || relationship {
			continue
		}
		anonymous := len(field.Names) == 0
		names := field.Names
		if anonymous {
			if id, ok := baseType(field.Type).(*ast.Ident); ok {
				names = []*ast.Ident{id}
			} else if sel, ok := baseType(field.Type).(*ast.SelectorExpr); ok {
				names = []*ast.Ident{sel.Sel}
			}
		}
		embedded := false
		for _, option := range db[1:] {
			if option == "embed" {
				embedded = true
			}
		}
		for _, name := range names {
			_, pointer := field.Type.(*ast.StarExpr)
			if anonymous && db[0] == "" {
				if !ast.IsExported(name.Name) && pointer {
					continue
				}
				target := a.symbols[a.typeName(s.file, field.Type)]
				if target != nil && target.typ != nil {
					if _, ok := target.typ.Type.(*ast.StructType); ok {
						out = append(out, a.modelFields(target, visiting)...)
						continue
					}
				}
			}
			if !ast.IsExported(name.Name) {
				continue
			}
			column := db[0]
			if column == "" {
				column = snake(name.Name)
			}
			if embedded {
				target := a.symbols[a.typeName(s.file, field.Type)]
				if target == nil || target.typ == nil {
					a.diag("unknown-embedded-model", s.file.rel, a.line(field), "Embedded column type is outside the selected source")
					continue
				}
				for _, inner := range a.modelFields(target, visiting) {
					inner.column = column + "_" + inner.column
					out = append(out, inner)
				}
				continue
			}
			out = append(out, modelField{name.Name, column, exprText(field.Type), pointer, strings.Split(tag.Get("json"), ",")[0] == "-"})
		}
	}
	return out
}
func (a *analyzer) decorateEmbeddedModels() {
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.kind != "model" || s.typ == nil {
			continue
		}
		n := a.nodes[s.id]
		erd, ok := n.Data["erd"].(map[string]any)
		if !ok {
			continue
		}
		fields := a.modelFields(s, map[string]bool{})
		columns := []any{}
		fillable, hidden, dates := []string{}, []string{}, []string{}
		casts := map[string]string{}
		timestamps := false
		for _, f := range fields {
			incrementing := f.name == "ID" && (strings.HasPrefix(f.typ, "int") || strings.HasPrefix(f.typ, "uint"))
			columns = append(columns, mapData("name", f.column, "type", f.typ, "nullable", f.nullable, "default", nil, "autoIncrement", incrementing))
			fillable = append(fillable, f.column)
			casts[f.column] = f.typ
			if f.hidden {
				hidden = append(hidden, f.column)
			}
			if f.name == "ID" {
				erd["primaryKey"] = f.column
				erd["keyType"] = f.typ
				erd["incrementing"] = incrementing
			}
			if f.name == "CreatedAt" || f.name == "UpdatedAt" {
				timestamps = true
				dates = append(dates, f.column)
			}
		}
		n.Data["fields"] = columns
		n.Data["hidden"] = hidden
		erd["fillable"] = fillable
		erd["casts"] = casts
		erd["dates"] = dates
		erd["timestamps"] = timestamps
	}
}
