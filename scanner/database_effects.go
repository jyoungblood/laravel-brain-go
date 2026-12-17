package scanner

import (
	"go/ast"
	"strings"
)

// These sets follow the pinned native APIs. In particular model.Builder.Select
// and db.Query.Select construct expressions, whereas db.Select executes SQL.
var modelExecutionMethods = wordSet(`Find FindMany FromRoute FromRouteBy FindMorph FindAll Get First Sole Count CountDistinct Exists Sum Avg Min Max Value Pluck Paginate SimplePaginate CursorPaginate Create CreateMany CreateRelated CreateManyRelated Save Update Increment Decrement Delete Refresh Fresh Destroy FirstOrCreate UpdateOrCreate Upsert InsertMany Load LoadMany LoadQuery LoadManyQuery LoadWhere LoadManyWhere LoadMissing LoadManyMissing LoadCount LoadExists LoadSum LoadAvg LoadMin LoadMax Attach AttachTo AttachWith AttachMissing AttachMissingTo AttachMissingWith UpdateJoinRow Detach DetachFrom Sync SyncWith Toggle`)
var modelIteratorMethods = wordSet(`Chunk ChunkByID ChunkByIDDesc LazyByID LazyByIDDesc Cursor`)
var dbQueryExecutionMethods = wordSet(`Get GetInto First FirstInto Find FindInto Sole SoleInto Value Pluck Exists Count CountDistinct Sum Avg Min Max Paginate PaginateFunc SimplePaginate SimplePaginateFunc CursorPaginate CursorPaginateFunc Insert InsertOrIgnore InsertGetID Upsert UpsertSet InsertUsing Update Increment Decrement Delete Truncate UpdateOrInsert InsertReturning InsertReturningInto UpdateReturning UpdateReturningInto DeleteReturning DeleteReturningInto`)
var dbIteratorMethods = wordSet(`Chunk ChunkFunc ChunkByID ChunkByIDFunc ChunkByIDDesc ChunkByIDDescFunc LazyByID LazyByIDDesc Cursor`)
var dbConnectionExecutionMethods = wordSet(`Exec ExecContext Unprepared Select SelectInto SelectOne SelectOneInto SelectSets QueryContext QueryRowContext PrepareContext DumpSchema CreateDatabase`)
var schemaExecutionMethods = wordSet(`Create Alter Rename Drop DropIfExists HasTable HasColumn HasColumns HasView EnsureVectorExtension WithoutForeignKeyConstraints DropAllTables Tables Views Types Columns Indexes HasIndex HasUnique ForeignKeys`)
var sqlExecutionMethods = wordSet(`Exec ExecContext Query QueryContext QueryRow QueryRowContext Prepare PrepareContext`)

func wordSet(words string) map[string]bool {
	out := map[string]bool{}
	for _, word := range strings.Fields(words) {
		out[word] = true
	}
	return out
}

func (a *analyzer) databaseQueryReceiver(f *sourceFile, call *ast.CallExpr, chain []chainCall, env *scope) bool {
	for _, c := range chain {
		if c.name == "Table" {
			return true
		}
	}
	if sel, ok := baseType(call.Fun).(*ast.SelectorExpr); ok {
		typ := a.unaliasType(a.exprType(f, sel.X, env))
		for seen := map[string]bool{}; !seen[typ]; {
			seen[typ] = true
			if typ == "go.laravel.com/db.Query" {
				return true
			}
			s := a.symbols[typ]
			if s == nil || s.typ == nil || !s.typ.Assign.IsValid() {
				break
			}
			typ = a.typeName(s.file, s.typ.Type)
		}
	}
	return false
}
func (a *analyzer) databaseOperation(f *sourceFile, call *ast.CallExpr, pkg, method string, chain []chainCall, env *scope) (exec, lazy bool) {
	switch pkg {
	case "go.laravel.com/model":
		// model.Exists[T](column) constructs a rule; Builder.Exists(ctx) executes.
		if method == "Exists" && len(chain) == 1 {
			if selector, ok := baseType(chain[0].call.Fun).(*ast.SelectorExpr); ok {
				if id, ok := selector.X.(*ast.Ident); ok && f.imports[id.Name] == pkg {
					if _, shadowed := env.get(id.Name); !shadowed {
						return false, false
					}
				}
			}
		}
		if method == "Validate" {
			if sel, ok := baseType(call.Fun).(*ast.SelectorExpr); ok {
				typ := a.unaliasType(a.exprType(f, sel.X, env))
				if typ == "go.laravel.com/model.UniqueRule" || typ == "go.laravel.com/model.ExistsRule" {
					return true, false
				}
			}
			for _, c := range chain {
				if (c.name == "Unique" || c.name == "Exists") && len(genericArgs(c.call.Fun)) > 0 {
					return true, false
				}
			}
		}
		return modelExecutionMethods[method], modelIteratorMethods[method]
	case "go.laravel.com/schema":
		return schemaExecutionMethods[method], false
	case "go.laravel.com/db":
		schema := false
		for _, c := range chain {
			schema = schema || c.name == "Schema"
		}
		if sel, ok := baseType(call.Fun).(*ast.SelectorExpr); ok {
			typ := a.unaliasType(a.exprType(f, sel.X, env))
			schema = schema || typ == "go.laravel.com/db.SchemaBuilder"
			if typ == "go.laravel.com/db.Migrator" {
				return method == "Migrate" || method == "Fresh" || method == "Status", false
			}
		}
		if schema {
			return schemaExecutionMethods[method], false
		}
		if a.databaseQueryReceiver(f, call, chain, env) {
			return dbQueryExecutionMethods[method], dbIteratorMethods[method]
		}
		// Existing chains carry an explicit query operation even when its receiver's
		// inferred return type isn't available from an external dependency.
		if len(chain) > 1 && chain[0].name != "From" {
			if dbQueryExecutionMethods[method] || dbIteratorMethods[method] {
				return dbQueryExecutionMethods[method], dbIteratorMethods[method]
			}
		}
		return dbConnectionExecutionMethods[method], method == "Cursor"
	case "database/sql":
		return sqlExecutionMethods[method], false
	}
	return false, false
}
func (r *runner) query(call *ast.CallExpr, pkg, method string, chain []chainCall, env *scope) {
	executes, _ := r.a.databaseOperation(r.file, call, pkg, method, chain, env)
	if executes {
		r.recordQuery(call, pkg, method, chain, env, false)
	}
}
func (r *runner) recordQuery(call *ast.CallExpr, pkg, method string, chain []chainCall, env *scope, iteration bool) {
	a := r.a
	model, table := "", ""
	for _, c := range chain {
		if c.name == "Table" && len(c.call.Args) > 0 {
			table, _ = a.stringValue(r.file, c.call.Args[0], env)
		}
	}
	model = a.databaseModelForCall(r.file, call, env)
	if s := a.symbols[model]; s != nil && s.kind == "model" {
		table, _ = a.nodes[s.id].Data["table"].(string)
		a.edge(r.id, s.id, method, "uses-model")
	}
	query := mapData("type", "raw", "model", model, "table", table, "operation", method, "line", a.line(call))
	if pkg == "go.laravel.com/model" {
		query["type"] = "eloquent"
	}
	if iteration {
		query["execution"] = "on-iteration"
	}
	query["startOffset"] = a.fset.Position(call.Pos()).Offset
	query["endOffset"] = a.fset.Position(call.End()).Offset
	r.appendData("dbQueries", query)
	if r.loop > 0 {
		query["inLoop"] = true
		if n := a.nodes[r.id]; n != nil {
			n.Data["n1"] = true
			n.Data["hasN1"] = true
		}
		r.issue("query-in-loop", "medium", "Database query inside a loop may scale with the number of items", call)
	}
	for _, c := range chain {
		index := -1
		switch {
		case strings.Contains(c.name, "Raw"):
			index = 0
		case pkg == "database/sql":
			if sel, ok := baseType(call.Fun).(*ast.SelectorExpr); ok && a.exprType(r.file, sel.X, env) == "database/sql.Stmt" {
				continue
			}
			index = 0
			if strings.HasSuffix(c.name, "Context") {
				index = 1
			}
		case pkg == "go.laravel.com/db" && dbConnectionExecutionMethods[c.name]:
			index = 1
			if c.name == "SelectInto" || c.name == "SelectOneInto" || c.name == "SelectSets" {
				index = 2
			}
		}
		if index >= 0 && len(c.call.Args) > index && r.requestDerived(c.call.Args[index], env, 0) {
			r.issue("sql-injection", "high", "Request-derived value is used to construct SQL", c.call)
		}
	}
}

// Iterator construction is inert. Range (or an explicit invocation of a saved
// iterator) is the execution boundary; aliases retain the originating builder.
func (a *analyzer) databaseIteratorCall(expr ast.Expr, env *scope) *ast.CallExpr {
	for depth := 0; depth < 32; depth++ {
		if id, ok := expr.(*ast.Ident); ok {
			b, ok := env.get(id.Name)
			if !ok || b.expr == nil || b.uncertain {
				return nil
			}
			expr = b.expr
			continue
		}
		call, _ := expr.(*ast.CallExpr)
		return call
	}
	return nil
}
func (r *runner) consumeDatabaseIterator(expr ast.Expr, env *scope) {
	if call := r.a.databaseIteratorCall(expr, env); call != nil {
		pkg, method, chain := r.a.callRoot(r.file, call, env)
		if _, lazy := r.a.databaseOperation(r.file, call, pkg, method, chain, env); lazy {
			r.recordQuery(call, pkg, method, chain, env, true)
		}
	}
}
func (a *analyzer) databaseModelFromType(f *sourceFile, expr ast.Expr, depth int) string {
	if expr == nil || depth > 32 {
		return ""
	}
	for {
		if ptr, ok := expr.(*ast.StarExpr); ok {
			expr = ptr.X
		} else {
			break
		}
	}
	name := a.typeName(f, expr)
	if name == "go.laravel.com/model.Builder" || name == "go.laravel.com/model.UniqueRule" || name == "go.laravel.com/model.ExistsRule" {
		if args := genericArgs(expr); len(args) > 0 {
			return a.typeName(f, args[0])
		}
	}
	if s := a.symbols[name]; s != nil && s.typ != nil && s.typ.Assign.IsValid() {
		model := a.databaseModelFromType(s.file, s.typ.Type, depth+1)
		if s.typ.TypeParams != nil {
			args := genericArgs(expr)
			index := 0
			for _, field := range s.typ.TypeParams.List {
				for _, param := range field.Names {
					if index < len(args) && model == s.file.pkg+"."+param.Name {
						return a.typeName(f, args[index])
					}
					index++
				}
			}
		}
		return model
	}
	return ""
}
func (a *analyzer) databaseModelForExpr(f *sourceFile, expr ast.Expr, env *scope, depth int) string {
	if expr == nil || depth > 32 {
		return ""
	}
	switch e := unwrap(expr).(type) {
	case *ast.Ident:
		if b, ok := env.get(e.Name); ok {
			file := b.file
			if file == nil {
				file = f
			}
			if model := a.databaseModelFromType(file, b.typeExpr, depth+1); model != "" {
				return model
			}
			if b.expr != nil {
				return a.databaseModelForExpr(file, b.expr, env, depth+1)
			}
		}
		if b, ok := a.globals[f.pkg+"."+e.Name]; ok {
			return a.databaseModelFromType(b.file, b.typeExpr, depth+1)
		}
	case *ast.CallExpr:
		if sel, ok := baseType(e.Fun).(*ast.SelectorExpr); ok {
			if model := a.databaseModelForExpr(f, sel.X, env, depth+1); model != "" {
				return model
			}
			if id, ok := sel.X.(*ast.Ident); ok && f.imports[id.Name] == "go.laravel.com/model" && (sel.Sel.Name == "Query" || sel.Sel.Name == "Related" || sel.Sel.Name == "Unique" || sel.Sel.Name == "Exists") {
				if args := genericArgs(e.Fun); len(args) > 0 {
					return a.typeName(f, args[0])
				}
			}
		}
		if s := a.symbols[a.resolve(f, e.Fun, env)]; s != nil && s.fn != nil && s.fn.Type.Results != nil && len(s.fn.Type.Results.List) > 0 {
			return a.databaseModelFromType(s.file, s.fn.Type.Results.List[0].Type, depth+1)
		}
	case *ast.SelectorExpr:
		typ := a.exprType(f, e.X, env)
		if owner := a.symbols[typ]; owner != nil && owner.typ != nil {
			if st, ok := owner.typ.Type.(*ast.StructType); ok {
				for _, field := range st.Fields.List {
					for _, name := range field.Names {
						if name.Name == e.Sel.Name {
							return a.databaseModelFromType(owner.file, field.Type, depth+1)
						}
					}
				}
			}
		}
	}
	return ""
}

func (a *analyzer) databaseModelForCall(f *sourceFile, call *ast.CallExpr, env *scope) string {
	pkg, _, chain := a.callRoot(f, call, env)
	method := ""
	if len(chain) > 0 {
		method = chain[len(chain)-1].name
	}
	model := ""
	if pkg == "go.laravel.com/model" {
		target := call.Fun
		if id, ok := target.(*ast.Ident); ok {
			if b, ok := env.get(id.Name); ok && b.expr != nil {
				target = b.expr
			}
		}
		if sel, ok := baseType(target).(*ast.SelectorExpr); ok {
			model = a.databaseModelForExpr(f, sel.X, env, 0)
		}
		if model == "" {
			for _, c := range chain {
				if args := genericArgs(c.call.Fun); len(args) > 0 {
					if c.name == "Query" || c.name == "Related" || len(chain) == 1 {
						model = a.typeName(f, args[0])
						break
					}
				}
			}
		}
		if model == "" && len(call.Args) > 1 && method != "FindMorph" && method != "FindAll" {
			model = a.exprType(f, call.Args[1], env)
		}
	}
	return model
}
