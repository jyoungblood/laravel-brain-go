package scanner

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

func (a *analyzer) identifyModels() {
	models := map[string]bool{}
	for name, s := range a.symbols {
		if s.kind == "model" {
			models[name] = true
		}
		if s.typ != nil {
			if st, ok := s.typ.Type.(*ast.StructType); ok {
				for _, f := range st.Fields.List {
					if tags(f).Get("model") != "" || (len(f.Names) == 0 && a.typeName(s.file, f.Type) == "go.laravel.com/model.Model") {
						models[name] = true
					}
				}
			}
		}
	}
	for _, f := range a.files {
		ast.Inspect(f.tree, func(n ast.Node) bool {
			if expr, ok := n.(ast.Expr); ok {
				if name := a.databaseModelFromType(f, expr, 0); name != "" {
					if target := a.symbols[name]; target != nil && target.typ != nil {
						models[name] = true
					}
				}
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			ga := genericArgs(call.Fun)
			if len(ga) == 0 {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
					if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Obj == nil && f.imports[pkg.Name] == "go.laravel.com/model" && modelExecutionMethods[sel.Sel.Name] && len(call.Args) > 1 {
						name := a.inferredArgumentType(f, call.Args[1], 0)
						if target := a.symbols[name]; target != nil && target.typ != nil {
							models[name] = true
						}
					}
				}
				return true
			}
			root := baseType(call.Fun)
			sel, ok := root.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if ok && pkg.Obj == nil && f.imports[pkg.Name] == "go.laravel.com/model" {
				for _, t := range ga {
					name := a.typeName(f, t)
					if s := a.symbols[name]; s != nil && s.typ != nil {
						models[name] = true
					}
				}
			}
			return true
		})
	}
	// Type identity changes happen before collecting executable edges.
	for name := range models {
		if s := a.symbols[name]; s != nil {
			old := s.id
			s.kind = "model"
			s.id = "model::" + name
			n := a.nodes[old]
			delete(a.nodes, old)
			n.ID = s.id
			n.Type = "model"
			a.nodes[s.id] = n
			for id, e := range a.edges {
				if e.Source == old || e.Target == old {
					delete(a.edges, id)
					if e.Source == old {
						e.Source = s.id
					}
					if e.Target == old {
						e.Target = s.id
					}
					a.edge(e.Source, e.Target, e.Label, e.Type)
				}
			}
		}
	}
}
func (a *analyzer) decorateTypes() {
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.typ == nil {
			continue
		}
		n := a.nodes[s.id]
		st, isStruct := s.typ.Type.(*ast.StructType)
		if !isStruct {
			continue
		}
		properties := []string{}
		columns := []any{}
		casts := map[string]string{}
		fillable := []string{}
		hidden := []string{}
		relations := []any{}
		dates := []string{}
		timestamps := false
		softDeletes := false
		keyType := "int64"
		incrementing := true
		primary := "id"
		for _, field := range st.Fields.List {
			tag := tags(field)
			for _, fieldName := range field.Names {
				fn := fieldName.Name
				if !ast.IsExported(fn) {
					continue
				}
				properties = append(properties, fn)
				typ := exprText(field.Type)
				relTag := tag.Get("model")
				if relTag != "" {
					parts := strings.Split(relTag, ",")
					if parts[0] == "count" || strings.Contains(parts[0], "=") {
						continue
					}
					related := a.typeName(s.file, field.Type)
					relation := map[string]any{"name": snake(fn), "type": relationKind(parts[0]), "related": related, "field": fn}
					for _, p := range parts[1:] {
						if k, v, ok := strings.Cut(p, "="); ok {
							relation[k] = v
						}
					}
					relations = append(relations, relation)
					if target := a.symbols[related]; target != nil {
						a.edge(s.id, target.id, snake(fn)+" ("+relationKind(parts[0])+")", "model-relationship")
					}
					continue
				}
				dbtag := strings.Split(tag.Get("db"), ",")
				if dbtag[0] == "-" {
					continue
				}
				col := snake(fn)
				if dbtag[0] != "" {
					col = dbtag[0]
				}
				if fn == "ID" {
					primary = col
					keyType = typ
					incrementing = strings.HasPrefix(typ, "int") || strings.HasPrefix(typ, "uint")
				}
				if fn == "CreatedAt" || fn == "UpdatedAt" {
					timestamps = true
					dates = append(dates, col)
				}
				if fn == "DeletedAt" {
					softDeletes = true
					dates = append(dates, col)
				}
				casts[col] = typ
				fillable = append(fillable, col)
				if strings.Split(tag.Get("json"), ",")[0] == "-" {
					hidden = append(hidden, col)
				}
				columns = append(columns, map[string]any{"name": col, "type": typ, "nullable": strings.HasPrefix(typ, "*"), "default": nil, "autoIncrement": fn == "ID" && incrementing})
			}
		}
		n.Data["properties"] = properties
		n.Data["fields"] = columns
		n.Data["hidden"] = hidden
		n.Data["relationships"] = relations
		if s.kind == "model" {
			table := plural(snake(s.typ.Name.Name))
			if value, ok := a.constantMethod(s.name, "TableName"); ok {
				table = value
			}
			n.Data["table"] = table
			n.Data["erd"] = map[string]any{"table": table, "primaryKey": primary, "keyType": keyType, "incrementing": incrementing, "timestamps": timestamps, "softDeletes": softDeletes, "fillable": fillable, "guarded": []string{}, "casts": casts, "dates": dates, "appends": []string{}, "accessors": []string{}, "relationships": relations}
			n.Data["schemaSource"] = "struct declarations; live database schema not inspected"
		}
		if s.kind == "event" {
			n.Data["deferred"] = false
			n.Data["broadcast"] = false
			n.Data["listenerCount"] = 0
			n.Data["orphan"] = true
			n.Data["observableBeforeCommit"] = false
		}
		if s.kind == "job" {
			a.decorateJob(s)
		}
		if s.kind == "command" {
			if v, ok := a.constantMethod(s.name, "Name"); ok {
				n.Data["signature"] = v
				n.Data["name"] = v
			}
			if v, ok := a.constantMethod(s.name, "Description"); ok {
				n.Data["description"] = v
			}
			if run := a.symbols[s.name+".Run"]; run != nil {
				a.edge(s.id, run.id, "run", "command-to-action")
			}
		}
		if s.kind == "action_class" {
			entries := []*symbol{}
			for _, m := range []string{"Handle", "Execute", "Run", "Invoke"} {
				if fn := a.symbols[s.name+"."+m]; fn != nil {
					entries = append(entries, fn)
				}
			}
			if len(entries) == 1 {
				n.Data["entryMethod"] = entries[0].fn.Name.Name
				a.edge(s.id, entries[0].id, entries[0].fn.Name.Name, "calls")
			}
		}
		if m := a.symbols[s.name+".Register"]; m != nil && m.fn.Type.Params != nil {
			for _, p := range m.fn.Type.Params.List {
				if a.typeName(m.file, p.Type) == "go.laravel.com.Registrar" && !a.opts.DisableServiceProviders {
					n.Type = "service_provider"
					n.Data["provider"] = map[string]any{"deferred": false, "bindingKeys": []string{}}
					a.edge(s.id, m.id, "Register", "provider-registration")
				}
			}
		}
		if m := a.symbols[s.name+".Error"]; m != nil && len(m.results) == 1 && m.results[0] == "string" {
			n.Type = "exception"
		}
		if len(n.Data["methods"].([]any)) > 10 || a.endLine(s.decl)-a.line(s.decl) > 300 {
			n.Data["fatClass"] = true
		}
	}
}
func relationKind(k string) string {
	parts := strings.Split(k, "_")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}
func (a *analyzer) constantMethod(owner, name string) (string, bool) {
	s := a.symbols[owner+"."+name]
	if s == nil || s.fn.Body == nil || len(s.fn.Body.List) != 1 {
		return "", false
	}
	r, ok := s.fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(r.Results) != 1 {
		return "", false
	}
	return a.stringValue(s.file, r.Results[0], a.functionScope(s))
}
func (a *analyzer) methodExpr(owner, name string) ast.Expr {
	s := a.symbols[owner+"."+name]
	if s == nil || s.fn.Body == nil || len(s.fn.Body.List) != 1 {
		return nil
	}
	r, ok := s.fn.Body.List[0].(*ast.ReturnStmt)
	if ok && len(r.Results) == 1 {
		return r.Results[0]
	}
	return nil
}
func number(e ast.Expr) (float64, bool) {
	switch t := e.(type) {
	case *ast.BasicLit:
		if t.Kind == token.INT || t.Kind == token.FLOAT {
			v, err := strconv.ParseFloat(t.Value, 64)
			return v, err == nil
		}
	case *ast.UnaryExpr:
		if t.Op == token.SUB {
			v, ok := number(t.X)
			return -v, ok
		}
	case *ast.BinaryExpr:
		l, ok := number(t.X)
		r, ok2 := number(t.Y)
		if ok && ok2 {
			switch t.Op {
			case token.MUL:
				return l * r, true
			case token.ADD:
				return l + r, true
			case token.QUO:
				if r != 0 {
					return l / r, true
				}
			}
		}
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok && x.Name == "time" {
			switch t.Sel.Name {
			case "Nanosecond":
				return 1e-9, true
			case "Microsecond":
				return 1e-6, true
			case "Millisecond":
				return 1e-3, true
			case "Second":
				return 1, true
			case "Minute":
				return 60, true
			case "Hour":
				return 3600, true
			}
		}
	}
	return 0, false
}
func (a *analyzer) decorateJob(s *symbol) {
	n := a.nodes[s.id]
	for _, k := range []string{"tries", "timeout", "backoff", "maxExceptions", "uniqueFor"} {
		n.Data[k] = nil
	}
	for _, k := range []string{"unique", "uniqueUntilProcessing", "encrypted", "afterCommit", "batchable"} {
		n.Data[k] = false
	}
	n.Data["queued"] = true
	n.Data["middleware"] = []string{}
	n.Data["dynamic"] = []string{}
	for method, key := range map[string]string{"Tries": "tries", "Timeout": "timeout", "Backoff": "backoff", "MaxExceptions": "maxExceptions", "UniqueFor": "uniqueFor"} {
		e := a.methodExpr(s.name, method)
		if v, ok := number(e); ok {
			n.Data[key] = v
		} else if e != nil {
			n.Data["dynamic"] = append(n.Data["dynamic"].([]string), method)
		}
	}
	for method, key := range map[string]string{"AfterCommit": "afterCommit", "Encrypted": "encrypted"} {
		if e, ok := a.methodExpr(s.name, method).(*ast.Ident); ok {
			n.Data[key] = e.Name == "true"
		}
	}
	if a.symbols[s.name+".UniqueID"] != nil {
		n.Data["unique"] = true
	}
	if v, ok := a.constantMethod(s.name, "Queue"); ok {
		n.Data["queue"] = v
	}
	if v, ok := a.constantMethod(s.name, "Connection"); ok {
		n.Data["connection"] = v
	}
	if handle := a.symbols[s.name+".Handle"]; handle != nil {
		a.edge(s.id, handle.id, "handle", "job-to-action")
	}
}

// Model writes and validation infer types from arguments. The parser's
// lexical object links distinguish locals from same-named package declarations.
func (a *analyzer) inferredArgumentType(f *sourceFile, expr ast.Expr, depth int) string {
	if depth > 32 {
		return ""
	}
	if name := a.exprType(f, expr, newScope(nil)); name != "" {
		return name
	}
	id, ok := unwrap(expr).(*ast.Ident)
	if !ok || id.Obj == nil {
		return ""
	}
	switch decl := id.Obj.Decl.(type) {
	case *ast.ValueSpec:
		if decl.Type != nil {
			return a.typeName(f, decl.Type)
		}
		for i, name := range decl.Names {
			if name.Obj == id.Obj && i < len(decl.Values) {
				return a.inferredArgumentType(f, decl.Values[i], depth+1)
			}
		}
	case *ast.AssignStmt:
		for i, name := range decl.Lhs {
			if lhs, ok := name.(*ast.Ident); ok && lhs.Obj == id.Obj && i < len(decl.Rhs) {
				return a.inferredArgumentType(f, decl.Rhs[i], depth+1)
			}
		}
	case *ast.Field:
		return a.typeName(f, decl.Type)
	}
	return ""
}
