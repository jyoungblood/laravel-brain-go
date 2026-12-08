package scanner

import (
	"fmt"
	"go/ast"
	"go/token"
	"sort"
)

// A transaction travels through its database handle or context, never merely
// through the lexical interval between Begin and Commit. This pass follows
// those values into application calls without executing application code.
type nativeTransaction struct{ id, owner, kind string }
type nativeTransactionIterator struct {
	call    *ast.CallExpr
	context *nativeTransaction
}
type nativeTransactionState struct {
	env                 *scope
	contexts, databases map[transactionVariable]*nativeTransaction
	closed              map[string]bool
	compensation        *nativeTransaction
	iterators           map[transactionVariable]*nativeTransactionIterator
	deferredClose       map[string]bool
}
type nativeTransactionWalker struct {
	a        *analyzer
	file     *sourceFile
	source   string
	depth    int
	visiting map[string]bool
	returns  *[]*nativeTransactionState
}

func transactionState(env *scope) *nativeTransactionState {
	return &nativeTransactionState{env: env, contexts: map[transactionVariable]*nativeTransaction{}, databases: map[transactionVariable]*nativeTransaction{}, closed: map[string]bool{}, iterators: map[transactionVariable]*nativeTransactionIterator{}, deferredClose: map[string]bool{}}
}
func (s *nativeTransactionState) branch() *nativeTransactionState {
	n := transactionState(cloneScope(s.env))
	n.compensation = s.compensation
	for k, v := range s.contexts {
		n.contexts[k] = v
	}
	for k, v := range s.databases {
		n.databases[k] = v
	}
	for k, v := range s.iterators {
		n.iterators[k] = v
	}
	for k, v := range s.deferredClose {
		n.deferredClose[k] = v
	}
	for k, v := range s.closed {
		n.closed[k] = v
	}
	return n
}
func (a *analyzer) nativeTransactions() {
	// Remove the runner's provisional lexical annotations. Group membership is
	// independent and survives the context-sensitive replacement.
	for _, node := range a.nodes {
		delete(node.Data, "transaction")
		delete(node.Data, "transactions")
		if regions, ok := node.Data["regions"].([]any); ok {
			kept := []any{}
			for _, raw := range regions {
				m, ok := raw.(map[string]any)
				if !ok || m["kind"] != "transaction" && m["kind"] != "rollback" {
					kept = append(kept, raw)
				}
			}
			if len(kept) == 0 {
				delete(node.Data, "regions")
			} else {
				node.Data["regions"] = kept
			}
		}
	}
	if a.opts.DisableTransactions {
		return
	}
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.fn == nil || s.fn.Body == nil {
			continue
		}
		w := nativeTransactionWalker{a: a, file: s.file, source: s.id, visiting: map[string]bool{}}
		w.block(s.fn.Body, transactionState(a.functionScope(s)))
	}
	// Shared definitions can be reached in different source orders. Canonical
	// region ordering makes snapshots and identity stable across scans.
	for _, node := range a.nodes {
		if regions, ok := node.Data["regions"].([]any); ok {
			sort.SliceStable(regions, func(i, j int) bool { return fmt.Sprint(regions[i]) < fmt.Sprint(regions[j]) })
		}
	}
}
func (w *nativeTransactionWalker) context(expr ast.Expr, s *nativeTransactionState) *nativeTransaction {
	var tx *nativeTransaction
	switch e := transactionOperand(expr).(type) {
	case *ast.Ident:
		tx = s.contexts[transactionKey(e)]
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Context" {
			tx = w.database(sel.X, s)
		}
		pkg, method, _ := w.a.callRoot(w.file, e, s.env)
		if pkg == "context" && len(e.Args) > 0 && (method == "WithValue" || method == "WithCancel" || method == "WithTimeout" || method == "WithDeadline" || method == "WithCancelCause" || method == "WithDeadlineCause" || method == "WithTimeoutCause" || method == "WithoutCancel") {
			tx = w.context(e.Args[0], s)
		}
	}
	if tx != nil && s.closed[tx.id] {
		return nil
	}
	return tx
}
func (w *nativeTransactionWalker) database(expr ast.Expr, s *nativeTransactionState) *nativeTransaction {
	var tx *nativeTransaction
	switch e := transactionOperand(expr).(type) {
	case *ast.Ident:
		tx = s.databases[transactionKey(e)]
	case *ast.CallExpr:
		pkg, method, _ := w.a.callRoot(w.file, e, s.env)
		if pkg == "go.laravel.com/db" && method == "From" && len(e.Args) > 0 {
			tx = w.context(e.Args[0], s)
		}
	}
	if tx != nil && s.closed[tx.id] {
		return nil
	}
	return tx
}
func (w *nativeTransactionWalker) scope(call *ast.CallExpr, owner string) *nativeTransaction {
	tx := &nativeTransaction{id: "transaction::" + digest(w.source+fmt.Sprint(w.a.line(call), ":", w.a.fset.Position(call.Pos()).Column)), owner: owner, kind: "transaction"}
	if w.a.nodes[owner] == nil {
		data := w.a.sourceData(w.file, call, owner)
		data["method"] = "transaction"
		w.a.addNode(owner, "action", "transaction", data)
	}
	w.a.nodes[owner].Data["transaction"] = tx.id
	w.a.edge(w.source, owner, "transaction", "transaction")
	w.mark(owner, tx)
	return tx
}
func (w *nativeTransactionWalker) mark(id string, tx *nativeTransaction) {
	if tx == nil {
		return
	}
	w.a.addNativeRegion(id, mapData("id", tx.id, "kind", tx.kind, "owner", tx.owner))
	if id != tx.owner {
		w.a.edge(tx.owner, id, "transaction scope", "calls")
	}
}
func (w *nativeTransactionWalker) block(block *ast.BlockStmt, s *nativeTransactionState) {
	if block == nil || w.depth > 32 {
		return
	}
	for _, stmt := range block.List {
		w.statement(stmt, s)
		if !transactionFallsThrough(stmt) {
			return
		}
	}
}
func (w *nativeTransactionWalker) statement(stmt ast.Stmt, s *nativeTransactionState) {
	switch n := stmt.(type) {
	case *ast.AssignStmt:
		for _, expr := range n.Rhs {
			w.expr(expr, s)
		}
		before := s.branch()
		for i, lhs := range n.Lhs {
			id, ok := lhs.(*ast.Ident)
			if !ok {
				continue
			}
			var expr ast.Expr
			if i < len(n.Rhs) {
				expr = n.Rhs[i]
			}
			ctx, db := w.context(expr, before), w.database(expr, before)
			iterator := w.databaseIterator(expr, before)
			if call, ok := expr.(*ast.CallExpr); ok {
				pkg, method, _ := w.a.callRoot(w.file, call, before.env)
				if pkg == "go.laravel.com/db" && method == "Begin" {
					owner := w.source + "::transaction@" + fmt.Sprint(w.a.line(call), ":", w.a.fset.Position(call.Pos()).Column)
					db = w.scope(call, owner)
				}
			}
			key := transactionKey(id)
			s.contexts[key], s.databases[key], s.iterators[key] = ctx, db, iterator
			b := binding{file: w.file, expr: expr, typ: w.a.exprType(w.file, expr, before.env), symbol: w.a.resolve(w.file, expr, before.env)}
			if source, ok := expr.(*ast.Ident); ok {
				if prior, exists := before.env.get(source.Name); exists {
					b = prior
				}
			}
			if db != nil {
				b.typ = "go.laravel.com/db.DB"
			}
			s.env.set(id.Name, b, n.Tok == token.DEFINE)
		}

	case *ast.DeclStmt:
		if d, ok := n.Decl.(*ast.GenDecl); ok {
			for _, spec := range d.Specs {
				if v, ok := spec.(*ast.ValueSpec); ok {
					lhs := []ast.Expr{}
					for _, name := range v.Names {
						lhs = append(lhs, name)
					}
					w.statement(&ast.AssignStmt{Lhs: lhs, Rhs: v.Values, Tok: token.DEFINE}, s)
				}
			}
		}
	case *ast.ExprStmt:
		w.expr(n.X, s)
	case *ast.ReturnStmt:
		for _, expr := range n.Results {
			w.expr(expr, s)
		}
		if w.returns != nil {
			*w.returns = append(*w.returns, s.branch())
		}
	case *ast.BlockStmt:
		outer := s.env
		s.env = newScope(outer)
		w.block(n, s)
		s.env = outer
	case *ast.IfStmt:
		base := s.branch()
		base.env = newScope(base.env)
		w.statement(n.Init, base)
		w.expr(n.Cond, base)
		left, right := base.branch(), base.branch()
		w.statement(n.Body, left)
		w.statement(n.Else, right)
		paths := []*nativeTransactionState{}
		if transactionFallsThrough(n.Body) {
			paths = append(paths, left)
		}
		if transactionFallsThrough(n.Else) {
			paths = append(paths, right)
		}
		for _, state := range paths {
			state.env = state.env.parent
		}
		s.join(paths...)
	case *ast.ForStmt:
		base := s.branch()
		base.env = newScope(base.env)
		w.statement(n.Init, base)
		w.expr(n.Cond, base)
		body := base.branch()
		w.statement(n.Body, body)
		w.statement(n.Post, body)
		base.env, body.env = base.env.parent, body.env.parent
		s.join(base, body)
	case *ast.RangeStmt:
		w.consumeDatabaseIterator(n.X, s)
		w.expr(n.X, s)
		body := s.branch()
		w.statement(n.Body, body)
		s.join(s.branch(), body)
	case *ast.SwitchStmt:
		base := s.branch()
		base.env = newScope(base.env)
		w.statement(n.Init, base)
		w.expr(n.Tag, base)
		w.transactionCases(n.Body.List, s, base, true)
	case *ast.TypeSwitchStmt:
		base := s.branch()
		base.env = newScope(base.env)
		w.statement(n.Init, base)
		w.statement(n.Assign, base)
		w.transactionCases(n.Body.List, s, base, true)
	case *ast.SelectStmt:
		base := s.branch()
		base.env = newScope(base.env)
		w.transactionCases(n.Body.List, s, base, false)
	case *ast.CommClause:
		w.statement(n.Comm, s)
		w.statement(&ast.BlockStmt{List: n.Body}, s)
	case *ast.SendStmt:
		w.expr(n.Chan, s)
		w.expr(n.Value, s)
	case *ast.CaseClause:
		for _, expr := range n.List {
			w.expr(expr, s)
		}
		w.statement(&ast.BlockStmt{List: n.Body}, s)
	case *ast.DeferStmt:
		// A deferred rollback is cleanup, not a rollback at declaration time.
		// Its effect happens at function exit and must not close the live scope.
		if selector, ok := transactionOperand(n.Call.Fun).(*ast.SelectorExpr); ok && (selector.Sel.Name == "Rollback" || selector.Sel.Name == "Commit") {
			if tx := w.database(selector.X, s); tx != nil {
				s.deferredClose[tx.id] = true
			}
		}
	case *ast.GoStmt:
		// Concurrent calls do not establish a reliable transaction lifetime.
		if tx := w.callContext(n.Call, s); tx != nil {
			w.a.diag("concurrent-transaction", w.file.rel, w.a.line(n), "Concurrent call captures a transaction context; transaction lifetime cannot be proven")
		}
	}
}
func (w *nativeTransactionWalker) callContext(call *ast.CallExpr, s *nativeTransactionState) *nativeTransaction {
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		if tx := w.database(sel.X, s); tx != nil {
			return tx
		}
	}
	for _, arg := range call.Args {
		if tx := w.context(arg, s); tx != nil {
			return tx
		}
	}
	return nil
}
func (w *nativeTransactionWalker) expr(expr ast.Expr, s *nativeTransactionState) {
	if expr == nil {
		return
	}
	ast.Inspect(expr, func(node ast.Node) bool {
		if fn, ok := node.(*ast.FuncLit); ok {
			// An independently executed callback may establish its own manual
			// transaction. Captured outer contexts have no proven lifetime here.
			child := transactionState(newScope(s.env))
			next := *w
			next.returns = nil
			next.source = (&runner{a: w.a, file: w.file}).closureID(fn)
			next.depth++
			next.block(fn.Body, child)
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if w.invokeClosure(call, s) {
			return false
		}
		// Native query iterators invoke yield synchronously. Follow captured
		// contexts only at that proven invocation boundary, never at construction.
		if w.consumeDatabaseIterator(call.Fun, s) {
			for _, arg := range call.Args {
				w.synchronousIteratorCallback(arg, s, nil)
			}
			return false
		}
		pkg, method, chain := w.a.callRoot(w.file, call, s.env)
		if _, lazy := w.a.databaseOperation(w.file, call, pkg, method, chain, s.env); lazy {
			for _, arg := range call.Args {
				if _, closure := arg.(*ast.FuncLit); !closure {
					w.expr(arg, s)
				}
			}
			return false
		}
		if pkg == "go.laravel.com/db" && (method == "Transaction" || method == "TransactionValue" || method == "TransactionWithAttempts" || method == "TransactionValueWithAttempts") {
			for _, arg := range call.Args {
				if fn, ok := arg.(*ast.FuncLit); ok {
					owner := (&runner{a: w.a, file: w.file}).closureID(fn)
					tx := w.scope(call, owner)
					child := s.branch()
					for _, field := range fn.Type.Params.List {
						for _, name := range field.Names {
							child.contexts[transactionKey(name)] = tx
							child.env.vars[name.Name] = binding{typ: w.a.typeName(w.file, field.Type), file: w.file}
						}
					}
					next := *w
					next.returns = nil
					next.source = owner
					next.depth++
					next.block(fn.Body, child)
				} else if target := w.a.symbols[w.a.resolve(w.file, arg, s.env)]; target != nil && target.fn != nil {
					owner := w.source + "::transaction@" + fmt.Sprint(w.a.line(call), ":", w.a.fset.Position(call.Pos()).Column)
					w.boundCallback(target, w.scope(call, owner))
				}
			}
			return false
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && (method == "Commit" || method == "Rollback" || sel.Sel.Name == "Commit" || sel.Sel.Name == "Rollback") {
			if tx := w.database(sel.X, s); tx != nil {
				s.closed[tx.id] = true
				if sel.Sel.Name == "Rollback" {
					copy := *tx
					copy.kind = "rollback"
					s.compensation = &copy
				} else {
					s.compensation = nil
				}
				return false
			}
		}
		tx := w.callContext(call, s)
		if tx == nil {
			tx = s.compensation
		}
		if tx != nil {
			if target := w.a.symbols[w.a.resolve(w.file, call.Fun, s.env)]; target != nil && target.fn != nil {
				w.invoke(target, call.Args, s, tx)
			}
			if (pkg == "go.laravel.com/queue" || pkg == "go.laravel.com/event" || pkg == "go.laravel.com/broadcast") && (method == "Dispatch" || method == "DispatchSync" || method == "Event" || method == "Now") {
				for _, arg := range call.Args {
					if target := w.a.symbols[w.a.exprType(w.file, arg, s.env)]; target != nil && (target.kind == "job" || target.kind == "event") {
						w.mark(target.id, tx)
						if target.kind == "job" && method == "DispatchSync" {
							if handle := w.a.symbols[target.name+".Handle"]; handle != nil {
								w.boundCallback(handle, tx)
							}
						}
						if target.kind == "event" {
							for _, edge := range w.a.edges {
								if edge.Source == target.id && edge.Type == "event-to-listener" {
									listener := w.a.nodes[edge.Target]
									if listener != nil && listener.Data["queued"] != true && (listener.Data["deferred"] == false || w.a.nodes[target.id].Data["atDispatch"] == true) {
										name, _ := listener.Data["fqcn"].(string)
										if fn := w.a.symbols[name]; fn != nil {
											w.boundCallback(fn, tx)
										}
									}
								}
							}
						}
					}
				}
				// Chain/batch entries are already known, but ownership limits them to
				// this exact dispatch invocation rather than all jobs of the caller.
				_, _, chain := w.a.callRoot(w.file, call, s.env)
				for _, part := range chain {
					if part.name == "NewChain" || part.name == "NewBatch" {
						for _, arg := range part.call.Args {
							if target := w.a.symbols[w.a.exprType(w.file, arg, s.env)]; target != nil && target.kind == "job" {
								w.mark(target.id, tx)
							}
						}
					}
				}
			}
			if pkg == "go.laravel.com/model" {
				_, _, chain := w.a.callRoot(w.file, call, s.env)
				if executes, _ := w.a.databaseOperation(w.file, call, pkg, method, chain, s.env); executes {
					if model := w.a.symbols[w.a.databaseModelForCall(w.file, call, s.env)]; model != nil && model.kind == "model" {
						w.mark(model.id, tx)
					}
				}
			}
		}
		return true
	})
}

func (w *nativeTransactionWalker) boundCallback(target *symbol, tx *nativeTransaction) {
	if target.fn == nil {
		return
	}
	state := transactionState(w.a.functionScope(target))
	state.contexts[transactionVariable{fallback: "__brain_transaction_context__"}] = tx
	w.invoke(target, []ast.Expr{ast.NewIdent("__brain_transaction_context__")}, state, tx)
}
func (w *nativeTransactionWalker) invoke(target *symbol, args []ast.Expr, s *nativeTransactionState, tx *nativeTransaction) {
	w.mark(target.id, tx)
	if target.fn.Body == nil || w.depth >= 32 {
		return
	}
	key := target.id + "|" + tx.id + "|" + tx.kind
	if w.visiting[key] {
		return
	}
	w.visiting[key] = true
	defer delete(w.visiting, key)
	child := transactionState(w.a.functionScope(target))
	if tx.kind == "rollback" {
		child.compensation = tx
	}
	index := 0
	for _, field := range target.fn.Type.Params.List {
		for _, name := range field.Names {
			if index < len(args) {
				if bound := w.context(args[index], s); bound != nil {
					child.contexts[transactionKey(name)] = bound
				}
				if bound := w.database(args[index], s); bound != nil {
					child.databases[transactionKey(name)] = bound
				}
			}
			index++
		}
	}
	next := nativeTransactionWalker{a: w.a, file: target.file, source: target.id, depth: w.depth + 1, visiting: w.visiting}
	next.block(target.fn.Body, child)
}

// A lazy query captures its context value at construction; later assignment to
// the caller's context variable cannot change which database the iterator uses.
func (w *nativeTransactionWalker) databaseIterator(expr ast.Expr, s *nativeTransactionState) *nativeTransactionIterator {
	if id, ok := expr.(*ast.Ident); ok {
		if iterator := s.iterators[transactionKey(id)]; iterator != nil {
			return iterator
		}
	}
	call := w.a.databaseIteratorCall(expr, s.env)
	if call == nil {
		return nil
	}
	pkg, method, chain := w.a.callRoot(w.file, call, s.env)
	if _, lazy := w.a.databaseOperation(w.file, call, pkg, method, chain, s.env); !lazy {
		return nil
	}
	return &nativeTransactionIterator{call: call, context: w.callContext(call, s)}
}
func (w *nativeTransactionWalker) consumeDatabaseIterator(expr ast.Expr, s *nativeTransactionState) bool {
	iterator := w.databaseIterator(expr, s)
	if iterator == nil {
		return false
	}
	if tx := iterator.context; tx != nil && !s.closed[tx.id] {
		if model := w.a.symbols[w.a.databaseModelForCall(w.file, iterator.call, s.env)]; model != nil && model.kind == "model" {
			w.mark(model.id, tx)
		}
	}
	// ChunkFunc/ChunkByIDFunc map rows during consumption, not construction.
	for _, arg := range iterator.call.Args {
		w.synchronousIteratorCallback(arg, s, iterator.context)
	}
	return true
}
func (w *nativeTransactionWalker) synchronousIteratorCallback(expr ast.Expr, s *nativeTransactionState, callbackContext *nativeTransaction) {
	if callbackContext != nil && !s.closed[callbackContext.id] {
		if target := w.a.symbols[w.a.resolve(w.file, expr, s.env)]; target != nil && target.fn != nil {
			w.boundCallback(target, callbackContext)
			return
		}
	}
	for depth := 0; depth < 32; depth++ {
		if id, ok := expr.(*ast.Ident); ok {
			binding, exists := s.env.get(id.Name)
			if !exists || binding.uncertain || binding.expr == nil {
				return
			}
			expr = binding.expr
			continue
		}
		fn, ok := expr.(*ast.FuncLit)
		if !ok {
			return
		}
		child := s.branch()
		child.env = newScope(child.env)
		child.deferredClose = map[string]bool{}
		if fn.Type.Params != nil {
			for _, field := range fn.Type.Params.List {
				for _, name := range field.Names {
					delete(child.contexts, transactionKey(name))
					delete(child.databases, transactionKey(name))
					delete(child.iterators, transactionKey(name))
					child.env.vars[name.Name] = binding{file: w.file, typ: w.a.typeName(w.file, field.Type), typeExpr: field.Type}
					if callbackContext != nil && !s.closed[callbackContext.id] && w.a.typeName(w.file, field.Type) == "context.Context" {
						child.contexts[transactionKey(name)] = callbackContext
					}
				}
			}
		}
		next := *w
		next.source = (&runner{a: w.a, file: w.file}).closureID(fn)
		next.depth++
		next.closureBody(fn.Body, child)
		child.env = child.env.parent
		// Consumption may produce no rows. Captured writes and cleanup from
		// an invoked yield therefore join with the untouched caller state.
		s.join(s.branch(), child)
		return
	}
}
