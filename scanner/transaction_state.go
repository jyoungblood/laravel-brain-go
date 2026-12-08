package scanner

import "go/ast"

// AST declaration identity separates lexical shadows. Names are used only by
// synthetic callback parameters, which have no parsed declaration object.
type transactionVariable struct {
	object   *ast.Object
	fallback string
}

func transactionKey(id *ast.Ident) transactionVariable {
	if id.Obj != nil {
		return transactionVariable{object: id.Obj}
	}
	return transactionVariable{fallback: id.Name}
}

func joinTransactionValues[T comparable](paths []map[transactionVariable]T) map[transactionVariable]T {
	out := map[transactionVariable]T{}
	if len(paths) == 0 {
		return out
	}
	for key, value := range paths[0] {
		same := true
		for _, path := range paths[1:] {
			if path[key] != value {
				same = false
				break
			}
		}
		if same {
			out[key] = value
		}
	}
	return out
}
func (s *nativeTransactionState) join(paths ...*nativeTransactionState) {
	if len(paths) == 0 {
		return
	}
	contexts, databases := []map[transactionVariable]*nativeTransaction{}, []map[transactionVariable]*nativeTransaction{}
	iterators := []map[transactionVariable]*nativeTransactionIterator{}
	environments := []*scope{}
	closed := map[string]bool{}
	deferredClose := map[string]bool{}
	compensation := paths[0].compensation
	for _, state := range paths {
		contexts = append(contexts, state.contexts)
		databases = append(databases, state.databases)
		iterators = append(iterators, state.iterators)
		environments = append(environments, state.env)
		for key, value := range state.deferredClose {
			deferredClose[key] = deferredClose[key] || value
		}
		for key, value := range state.closed {
			closed[key] = closed[key] || value
		}
		if compensation != state.compensation {
			compensation = nil
		}
	}
	s.contexts = joinTransactionValues(contexts)
	s.databases = joinTransactionValues(databases)
	s.iterators = joinTransactionValues(iterators)
	s.closed, s.compensation, s.deferredClose = closed, compensation, deferredClose
	joinScopes(s.env, environments...)
}

func transactionFallsThrough(statement ast.Stmt) bool {
	switch statement := statement.(type) {
	case *ast.ReturnStmt:
		return false
	case *ast.BlockStmt:
		for _, child := range statement.List {
			if !transactionFallsThrough(child) {
				return false
			}
		}
	case *ast.IfStmt:
		return transactionFallsThrough(statement.Body) || transactionFallsThrough(statement.Else)
	}
	return true
}

// A switch may match no case; a select continues only through a chosen case.
// Locally declared names stay inside the statement while outer writes join.
func (w *nativeTransactionWalker) transactionCases(cases []ast.Stmt, target, base *nativeTransactionState, mayMiss bool) {
	paths := []*nativeTransactionState{}
	hasDefault := false
	for _, clause := range cases {
		var body []ast.Stmt
		switch c := clause.(type) {
		case *ast.CaseClause:
			body = c.Body
			hasDefault = hasDefault || len(c.List) == 0
		case *ast.CommClause:
			body = c.Body
			hasDefault = hasDefault || c.Comm == nil
		}
		branch := base.branch()
		w.statement(clause, branch)
		if transactionFallsThrough(&ast.BlockStmt{List: body}) {
			paths = append(paths, branch)
		}
	}
	if mayMiss && !hasDefault {
		paths = append(paths, base)
	}
	for _, state := range paths {
		state.env = state.env.parent
	}
	target.join(paths...)
}

// Direct and stored closures execute synchronously when called. Their captured
// variable writes affect the caller; merely constructing a closure does not.
func (w *nativeTransactionWalker) invokeClosure(call *ast.CallExpr, s *nativeTransactionState) bool {
	expression := call.Fun
	for depth := 0; depth < 32; depth++ {
		if identifier, ok := unwrap(expression).(*ast.Ident); ok {
			value, exists := s.env.get(identifier.Name)
			if !exists || value.uncertain || value.expr == nil {
				return false
			}
			expression = value.expr
			continue
		}
		function, ok := unwrap(expression).(*ast.FuncLit)
		if !ok {
			return false
		}
		for _, argument := range call.Args {
			w.expr(argument, s)
		}
		child := *s
		child.env = newScope(s.env)
		child.deferredClose = map[string]bool{}
		index := 0
		if function.Type.Params != nil {
			for _, field := range function.Type.Params.List {
				for _, name := range field.Names {
					var argument ast.Expr
					if index < len(call.Args) {
						argument = call.Args[index]
					}
					key := transactionKey(name)
					child.contexts[key] = w.context(argument, s)
					child.databases[key] = w.database(argument, s)
					child.iterators[key] = w.databaseIterator(argument, s)
					child.env.vars[name.Name] = binding{file: w.file, typ: w.a.typeName(w.file, field.Type), typeExpr: field.Type, expr: argument}
					index++
				}
			}
		}
		next := *w
		next.depth++
		next.source = (&runner{a: w.a, file: w.file}).closureID(function)
		next.closureBody(function.Body, &child)
		joinScopes(s.env, child.env.parent)
		// A control-flow join can replace the maps while retaining their keys.
		s.contexts, s.databases, s.iterators = child.contexts, child.databases, child.iterators
		s.closed, s.compensation = child.closed, child.compensation
		return true
	}
	return false
}

// Parentheses preserve a value. Pointer/address operators do not.
func transactionOperand(expression ast.Expr) ast.Expr {
	for {
		if parens, ok := expression.(*ast.ParenExpr); ok {
			expression = parens.X
		} else {
			return expression
		}
	}
}

// Returns stop continuation inside a closure, but every return contributes the
// captured state observed by its caller. Cleanup runs at this invocation's exit.
func (w *nativeTransactionWalker) closureBody(body *ast.BlockStmt, s *nativeTransactionState) {
	exits := []*nativeTransactionState{}
	w.returns = &exits
	depth := scopeDepth(s.env)
	w.block(body, s)
	if transactionFallsThrough(body) {
		exits = append(exits, s.branch())
	}
	for _, exit := range exits {
		for scopeDepth(exit.env) > depth {
			exit.env = exit.env.parent
		}
		for id := range exit.deferredClose {
			exit.closed[id] = true
		}
	}
	s.join(exits...)
}
func scopeDepth(environment *scope) int {
	depth := 0
	for ; environment != nil; environment = environment.parent {
		depth++
	}
	return depth
}
