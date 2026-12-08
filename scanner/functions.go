package scanner

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strings"
)

type runner struct {
	addressedCallables     map[*ast.Object]bool
	depth                  int
	routeStack             map[string]bool
	a                      *analyzer
	file                   *sourceFile
	id                     string
	seen                   map[token.Pos]bool
	seenRoutes             map[token.Pos]bool
	registeredRoutes       map[token.Pos]*routeRegistration
	httpFieldValues        map[ast.Expr]httpBuilder
	loop                   int
	conditional            bool
	transaction            string
	complexity, statements int
	flow                   []any
}

func (a *analyzer) analyzeFunctions() {
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.fn == nil || s.fn.Body == nil {
			continue
		}
		r := &runner{a: a, file: s.file, id: s.id, seen: map[token.Pos]bool{}, seenRoutes: map[token.Pos]bool{}, complexity: 1, flow: []any{}}
		env := a.functionScope(s)
		for name, b := range env.vars {
			if b.typ == "go.laravel.com/routing.Router" {
				rc, ok := a.routeRoots[s.name]
				if !ok {
					if a.routeHelpers[s.name] {
						continue
					}
					rc = routeContext{middleware: []string{}}
					if s.fn.Name.Name == "API" {
						rc.prefix = a.apiPrefix
						rc.middleware = []string{"api"}
					}
					if s.fn.Name.Name == "Web" {
						rc.middleware = []string{"web"}
					}
				}
				b.router = &rc
				env.vars[name] = b
			}
		}
		r.block(s.fn.Body, env)
		n := a.nodes[s.id]
		n.Data["flowSteps"] = r.flow
		n.Data["metrics"] = mapData("lineCount", a.endLine(s.fn)-a.line(s.fn)+1, "cyclomaticComplexity", r.complexity, "statementCount", r.statements, "paramCount", fieldCount(s.fn.Type.Params))
		n.Data["complexityTier"] = complexityTier(r.complexity)
	}
	// Global registrations (listeners, package options, jobs) are declarations too.
	for _, f := range a.files {
		r := &runner{a: a, file: f, seen: map[token.Pos]bool{}, seenRoutes: map[token.Pos]bool{}, flow: []any{}}
		env := newScope(nil)
		for _, d := range f.tree.Decls {
			if g, ok := d.(*ast.GenDecl); ok {
				for _, sp := range g.Specs {
					if v, ok := sp.(*ast.ValueSpec); ok {
						for _, e := range v.Values {
							r.expr(e, env)
						}
					}
				}
			}
		}
	}
}
func complexityTier(n int) string {
	switch {
	case n <= 5:
		return "Low"
	case n <= 10:
		return "Moderate"
	case n <= 20:
		return "High"
	default:
		return "Critical"
	}
}
func (r *runner) bindParams(env *scope, fields *ast.FieldList) {
	if fields == nil {
		return
	}
	for _, f := range fields.List {
		for _, n := range f.Names {
			env.vars[n.Name] = binding{typ: r.a.typeName(r.file, f.Type), typeExpr: f.Type, file: r.file}
		}
	}
}
func (r *runner) block(b *ast.BlockStmt, env *scope) {
	if b == nil {
		return
	}
	env = newScope(env)
	for _, s := range b.List {
		r.stmt(s, env)
	}
}
func (r *runner) stmt(stmt ast.Stmt, env *scope) {
	if stmt == nil {
		return
	}
	r.statements++
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		r.block(s, env)
	case *ast.AssignStmt:
		for _, e := range s.Rhs {
			r.expr(e, env)
		}
		before := cloneScope(env)
		pending := map[string]binding{}
		for i, e := range s.Lhs {
			id := captureVariable(e)
			if id == nil {
				if _, field := e.(*ast.SelectorExpr); field && i < len(s.Rhs) {
					if r.httpFieldValues == nil {
						r.httpFieldValues = map[ast.Expr]httpBuilder{}
					}
					// A client constructor reads its arguments at assignment time.
					// Retain those facts rather than reevaluating its AST at a later call.
					r.httpFieldValues[s.Rhs[i]] = r.a.httpBuilder(r.file, s.Rhs[i], before, map[string]bool{}, 0)
				}
				r.expr(e, before)
				continue
			}
			b := binding{file: r.file}
			if i < len(s.Rhs) {
				rhs := s.Rhs[i]
				b.expr = rhs
				b.valueEnv = captureExpressionScope(rhs, before)
				if id, ok := rhs.(*ast.Ident); ok {
					if prior, exists := before.get(id.Name); exists {
						b = prior
					}
				}
				b.stringValue, b.stringKnown = r.a.stringValue(r.file, rhs, before)
				b.typ = r.a.exprType(r.file, rhs, before)
				b.symbol = r.a.resolve(r.file, rhs, before)
				if fn, ok := unparenExpression(rhs).(*ast.FuncLit); ok {
					b.symbol = r.closureID(fn)
				}
				if rc, ok := r.a.routerContext(r.file, rhs, before); ok {
					b.router = &rc
					b.typ = "go.laravel.com/routing.Router"
				}
				b = r.callableValue(rhs, b, before)
				b.registered = r.registeredRoute(rhs, before)
				if b.registered != nil {
					b.router = nil
					b.typ = "go.laravel.com/routing.Route"
				}
			} else if len(s.Rhs) == 1 {
				b = r.a.tupleBinding(r.file, s.Rhs[0], i, before)
			}
			if s.Tok != token.ASSIGN && s.Tok != token.DEFINE {
				// Compound assignments read the old left operand before writing it.
				left, known := r.a.stringValue(r.file, id, before)
				b.stringKnown = s.Tok == token.ADD_ASSIGN && known && b.stringKnown
				b.stringValue = left + b.stringValue
				b.expr = nil
				b.uncertain = !b.stringKnown
			}
			if r.addressedCallables[id.Obj] {
				b = unknownCallable(b)
			}
			pending[id.Name] = b
		}
		for name, value := range pending {
			env.set(name, value, s.Tok == token.DEFINE)
		}
		r.step("assign", s)
	case *ast.DeclStmt:
		if d, ok := s.Decl.(*ast.GenDecl); ok {
			for _, sp := range d.Specs {
				if declaration, ok := sp.(*ast.TypeSpec); ok {
					name := r.a.typeDeclarations[declaration]
					env.vars[declaration.Name.Name] = binding{file: r.file, typ: name, symbol: name, typeExpr: declaration.Name}
				}
				if v, ok := sp.(*ast.ValueSpec); ok {
					for _, e := range v.Values {
						r.expr(e, env)
					}
					before := cloneScope(env)
					pending := map[string]binding{}
					for i, n := range v.Names {
						b := binding{file: r.file, typ: r.a.typeName(r.file, v.Type), typeExpr: v.Type}
						if i < len(v.Values) {
							b.expr = v.Values[i]
							b.valueEnv = captureExpressionScope(b.expr, before)
							b.stringValue, b.stringKnown = r.a.stringValue(r.file, b.expr, before)
							b.symbol = r.a.resolve(r.file, b.expr, before)
							b = r.callableValue(b.expr, b, before)
							b.registered = r.registeredRoute(b.expr, before)
							if b.typ == "" {
								b.typ = r.a.exprType(r.file, b.expr, before)
							}
						} else if len(v.Values) == 1 {
							b = r.a.tupleBinding(r.file, v.Values[0], i, before)
						}
						pending[n.Name] = b
					}
					for name, value := range pending {
						env.vars[name] = value
					}
				}
			}
		}
	case *ast.ExprStmt:
		r.expr(s.X, env)
		r.step("call", s)
	case *ast.ReturnStmt:
		for _, e := range s.Results {
			r.expr(e, env)
		}
		r.step("return", s)
	case *ast.IfStmt:
		r.complexity++
		inner := newScope(env)
		r.stmt(s.Init, inner)
		r.expr(s.Cond, inner)
		before := r.conditional
		r.conditional = true
		thenEnv, elseEnv := cloneScope(inner), cloneScope(inner)
		thenFlow := r.collect(func() { r.block(s.Body, thenEnv) })
		elseFlow := r.collect(func() { r.stmt(s.Else, elseEnv) })
		joinScopes(inner, thenEnv, elseEnv)
		r.conditional = before
		r.flow = append(r.flow, mapData("type", "if", "label", exprText(s.Cond), "then", thenFlow, "else", elseFlow, "line", r.a.line(s)))
	case *ast.ForStmt:
		r.complexity++
		inner := newScope(env)
		r.stmt(s.Init, inner)
		r.expr(s.Cond, inner)
		r.loop++
		bodyEnv := cloneScope(inner)
		body := r.collect(func() { r.block(s.Body, bodyEnv); r.stmt(s.Post, bodyEnv) })
		joinScopes(inner, cloneScope(inner), bodyEnv)
		r.loop--
		r.flow = append(r.flow, mapData("type", "loop", "label", "for "+exprText(s.Cond), "body", body, "n1", flowHasN1(body), "line", r.a.line(s)))
	case *ast.RangeStmt:
		r.complexity++
		r.expr(s.X, env)
		r.consumeDatabaseIterator(s.X, env)
		inner := newScope(env)
		r.loop++
		bodyEnv := cloneScope(inner)
		values := r.rangeBindings(s, env)
		for index, e := range []ast.Expr{s.Key, s.Value} {
			if id, ok := e.(*ast.Ident); ok && index < len(values) {
				bodyEnv.set(id.Name, values[index], s.Tok == token.DEFINE)
			}
		}
		body := r.collect(func() { r.block(s.Body, bodyEnv) })
		joinScopes(inner, cloneScope(inner), bodyEnv)
		r.loop--
		r.flow = append(r.flow, mapData("type", "loop", "label", "range "+exprText(s.X), "body", body, "n1", flowHasN1(body), "line", r.a.line(s)))
	case *ast.SwitchStmt:
		inner := newScope(env)
		r.stmt(s.Init, inner)
		r.expr(s.Tag, inner)
		r.branchCases(s.Body.List, inner)
	case *ast.TypeSwitchStmt:
		r.typeSwitch(s, env)
	case *ast.CaseClause:
		inner := newScope(env)
		if len(s.List) > 0 {
			r.complexity++
		}
		for _, e := range s.List {
			r.expr(e, inner)
		}
		for _, st := range s.Body {
			r.stmt(st, inner)
		}
	case *ast.SelectStmt:
		r.branchCasesBound(s.Body.List, env, true, nil)
	case *ast.CommClause:
		r.complexity++
		inner := newScope(env)
		r.stmt(s.Comm, inner)
		for _, st := range s.Body {
			r.stmt(st, inner)
		}
	case *ast.GoStmt:
		r.expr(s.Call, env)
		if n := r.a.nodes[r.id]; n != nil {
			n.Data["concurrent"] = true
		}
	case *ast.DeferStmt:
		r.expr(s.Call, env)
		if n := r.a.nodes[r.id]; n != nil {
			n.Data["deferredCalls"] = true
		}
	case *ast.SendStmt:
		r.expr(s.Chan, env)
		r.expr(s.Value, env)
	case *ast.IncDecStmt:
		r.expr(s.X, env)
	case *ast.LabeledStmt:
		r.stmt(s.Stmt, env)
	}
}
func (r *runner) expr(e ast.Expr, env *scope) {
	if e == nil {
		return
	}
	switch e := e.(type) {
	case *ast.CallExpr:
		if r.seen[e.End()] {
			return
		}
		r.seen[e.End()] = true
		oldOwner, oldCall := r.a.edgeOwner, r.a.edgeCall
		r.a.edgeOwner, r.a.edgeCall = r.id, e
		defer func() { r.a.edgeOwner, r.a.edgeCall = oldOwner, oldCall }()
		if r.route(e, env) {
			return
		}
		if fn, ok := unparenExpression(e.Fun).(*ast.FuncLit); ok {
			r.callback(r.id, fn, env, "calls")
		}
		r.call(e, env)
		// Receivers can contain nested calls; arguments are evaluated left-to-right.
		if sel, ok := baseType(e.Fun).(*ast.SelectorExpr); ok {
			r.expr(sel.X, env)
		}
		pkg, method, _ := r.a.callRoot(r.file, e, env)
		for _, arg := range e.Args {
			if fn, ok := unparenExpression(arg).(*ast.FuncLit); ok {
				kind := "callback"
				tx := ""
				if !r.a.opts.DisableTransactions && pkg == "go.laravel.com/db" && method == "Transaction" {
					kind = "transaction"
					tx = "transaction::" + digest(r.id+fmt.Sprint(r.a.line(e), ":", r.a.fset.Position(e.Pos()).Column))
				}
				old := r.transaction
				if tx != "" {
					r.transaction = tx
				}
				r.callback(r.id, fn, env, kind)
				r.transaction = old
			} else {
				r.expr(arg, env)
			}
		}
	case *ast.FuncLit:
		r.callback(r.id, e, env, "declares")
	case *ast.BinaryExpr:
		if e.Op == token.LAND || e.Op == token.LOR {
			r.complexity++
		}
		r.expr(e.X, env)
		r.expr(e.Y, env)
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			r.addressCallable(e.X, env)
		}
		r.expr(e.X, env)
	case *ast.ParenExpr:
		r.expr(e.X, env)
	case *ast.SelectorExpr:
		r.expr(e.X, env)
	case *ast.IndexExpr:
		r.expr(e.X, env)
		r.expr(e.Index, env)
	case *ast.IndexListExpr:
		r.expr(e.X, env)
		for _, x := range e.Indices {
			r.expr(x, env)
		}
	case *ast.SliceExpr:
		r.expr(e.X, env)
		r.expr(e.Low, env)
		r.expr(e.High, env)
		r.expr(e.Max, env)
	case *ast.CompositeLit:
		r.mailTemplates(e, env)
		for _, x := range e.Elts {
			r.expr(x, env)
		}
	case *ast.KeyValueExpr:
		r.expr(e.Value, env)
	case *ast.TypeAssertExpr:
		r.expr(e.X, env)
	case *ast.StarExpr:
		r.expr(e.X, env)
	}
}
func (r *runner) callback(source string, e ast.Expr, env *scope, kind string) string {
	a := r.a
	if fn, ok := unparenExpression(e).(*ast.FuncLit); ok {
		id := r.closureID(fn)
		if a.nodes[id] == nil {
			data := a.sourceData(r.file, fn, id)
			data["method"] = "closure"
			data["visibility"] = "private"
			data["dbQueries"] = []any{}
			data["cacheOps"] = []any{}
			data["httpCalls"] = []any{}
			data["flowSteps"] = []any{}
			data["metrics"] = mapData("lineCount", a.endLine(fn)-a.line(fn)+1, "cyclomaticComplexity", 1, "statementCount", 0, "paramCount", fieldCount(fn.Type.Params))
			if r.transaction != "" {
				data["transaction"] = r.transaction
				data["transactions"] = []string{r.transaction}
				data["regions"] = []any{mapData("id", r.transaction, "kind", "transaction", "owner", r.id)}
			}
			a.addNode(id, "action", "closure", data)
			inner := newScope(r.closureCaptureScope(fn, env))
			r.bindParams(inner, fn.Type.Params)
			child := &runner{depth: r.depth + 1, a: a, file: r.file, id: id, seen: map[token.Pos]bool{}, seenRoutes: r.seenRoutes, loop: r.loop, conditional: r.conditional, transaction: r.transaction, complexity: 1, flow: []any{}}
			if r.depth >= 31 {
				a.diag("analysis-depth", r.file.rel, a.line(fn), "Callback analysis truncated after 32 nested closures")
			} else {
				child.block(fn.Body, inner)
			}
			data["flowSteps"] = child.flow
			data["metrics"] = mapData("lineCount", a.endLine(fn)-a.line(fn)+1, "cyclomaticComplexity", child.complexity, "statementCount", child.statements, "paramCount", fieldCount(fn.Type.Params))
		}
		a.edge(source, id, "closure", kind)
		return id
	}
	if r.possibleBindings(source, e, env) {
		return ""
	}
	name := a.resolve(r.file, e, env)
	if s := a.symbols[name]; s != nil {
		a.edge(source, s.id, s.fnName(), kind)
		return s.id
	}
	a.diag("unresolved-callback", r.file.rel, a.line(e), "Cannot resolve callback "+exprText(e))
	return ""
}
func (s *symbol) fnName() string {
	if s.fn != nil {
		return s.fn.Name.Name
	}
	if s.typ != nil {
		return s.typ.Name.Name
	}
	return s.name
}
func (r *runner) call(call *ast.CallExpr, env *scope) {
	a := r.a
	name := a.resolve(r.file, call.Fun, env)
	if r.possibleBindings(r.id, call.Fun, env) {
		name = ""
	}
	if node := a.nodes[name]; node != nil {
		a.edge(r.id, name, "closure", "calls")
	}
	if s := a.symbols[name]; s != nil && s.fn != nil {
		label := s.fn.Name.Name
		if owner := a.symbols[s.owner]; owner != nil && owner.kind == "action_class" {
			label = "runs"
		}
		a.edge(r.id, s.id, label, "calls")
		if s.fn.Type.Params != nil {
			index := 0
			for _, param := range s.fn.Type.Params.List {
				count := len(param.Names)
				if count == 0 {
					count = 1
				}
				for i := 0; i < count; i++ {
					if index < len(call.Args) && a.typeName(s.file, param.Type) == "go.laravel.com/routing.Router" {
						if rc, ok := a.routerContext(r.file, call.Args[index], env); ok {
							r.expandRouter(s, rc)
						}
					}
					index++
				}
			}
		}
	} else if sel, ok := baseType(call.Fun).(*ast.SelectorExpr); ok {
		typ := a.exprType(r.file, sel.X, env)
		if s := a.symbols[typ]; s != nil && s.typ != nil {
			if _, ok := a.interfaceMethods(s); ok {
				a.diag("interface-dispatch", r.file.rel, a.line(call), "Runtime implementation of "+typ+"."+sel.Sel.Name+" is unknown")
				possible := []string{}
				for _, candidateName := range a.symbolNames() {
					candidate := a.symbols[candidateName]
					if candidate.typ == nil {
						continue
					}
					if _, isInterface := a.interfaceMethods(candidate); isInterface {
						continue
					}
					if a.nativeImplements(candidate, s) {
						if member, found := a.promotedSelector(candidate.name, sel.Sel.Name, r.file.pkg); found && member.method != nil {
							target := member.method
							a.edge(r.id, target.id, "possible "+sel.Sel.Name, "possible-call")
							if !slices.Contains(possible, target.id) {
								possible = append(possible, target.id)
							}
						}
					}
				}
				r.appendData("possibleCalls", mapData("interface", typ, "method", sel.Sel.Name, "targets", possible, "line", a.line(call)))
			}
		}
	}
	pkg, method, chain := a.callRoot(r.file, call, env)
	r.providers(call, env)
	r.resources(call, env)
	r.effects(call, pkg, method, chain, env)
	r.lifecycle(call, pkg, method, chain, env)
	if strings.HasPrefix(name, "reflect.") {
		a.diag("reflection", r.file.rel, a.line(call), "Reflection may introduce runtime-only dependencies")
	}
}
func (r *runner) appendData(key string, v any) {
	if n := r.a.nodes[r.id]; n != nil {
		items, _ := n.Data[key].([]any)
		n.Data[key] = append(items, v)
	}
}

func (r *runner) closureID(fn *ast.FuncLit) string {
	return "fn::" + r.file.pkg + ".closure@" + r.file.rel + ":" + fmt.Sprint(r.a.line(fn)) + ":" + fmt.Sprint(r.a.fset.Position(fn.Pos()).Column)
}
