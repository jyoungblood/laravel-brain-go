package scanner

import (
	"go/ast"
	"go/token"
)

type captureWrite struct {
	position token.Pos
	value    ast.Expr
	delayed  bool
}

// Parentheses preserve lvalue identity. Pointer dereferences and field selectors
// do not name the same variable and must not be stripped here.
func captureVariable(expression ast.Expr) *ast.Ident {
	for {
		if parens, ok := expression.(*ast.ParenExpr); ok {
			expression = parens.X
			continue
		}
		identifier, _ := expression.(*ast.Ident)
		return identifier
	}
}

// Closures capture variables, not their values at declaration time. Index writes
// by parser declaration identity so later assignments and same-name shadows are
// distinguished without mutating the cached syntax trees.
func (a *analyzer) indexCaptureWrites() {
	if a.captureWrites != nil {
		return
	}
	a.captureWrites = map[*ast.Object][]captureWrite{}
	for _, file := range a.files {
		var stack []ast.Node
		ast.Inspect(file.tree, func(node ast.Node) bool {
			if node == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, node)
			delayed := func(object *ast.Object) bool {
				declaration, ok := object.Decl.(ast.Node)
				if !ok {
					return false
				}
				for _, ancestor := range stack {
					if loop, ok := ancestor.(*ast.ForStmt); ok && loop.Post != nil && node.Pos() >= loop.Post.Pos() && node.End() <= loop.Post.End() {
						return true
					}
					switch ancestor.(type) {
					case *ast.FuncLit, *ast.FuncDecl:
						if declaration.Pos() < ancestor.Pos() || declaration.Pos() > ancestor.End() {
							return true
						}
					}
				}
				return false
			}
			switch statement := node.(type) {
			case *ast.UnaryExpr:
				if id := captureVariable(statement.X); statement.Op == token.AND && id != nil && id.Obj != nil {
					// Once its address escapes, a captured variable can be changed
					// indirectly even when no later assignment names it directly.
					a.captureWrites[id.Obj] = append(a.captureWrites[id.Obj], captureWrite{position: statement.Pos(), delayed: true})
				}
			case *ast.AssignStmt:
				for index, lhs := range statement.Lhs {
					id := captureVariable(lhs)
					if id == nil || id.Obj == nil {
						continue
					}
					var value ast.Expr
					if index < len(statement.Rhs) && (statement.Tok == token.ASSIGN || statement.Tok == token.DEFINE) {
						value = statement.Rhs[index]
					}
					a.captureWrites[id.Obj] = append(a.captureWrites[id.Obj], captureWrite{position: statement.Pos(), value: value, delayed: delayed(id.Obj)})
				}
			case *ast.IncDecStmt:
				if id := captureVariable(statement.X); id != nil && id.Obj != nil {
					a.captureWrites[id.Obj] = append(a.captureWrites[id.Obj], captureWrite{position: statement.Pos(), delayed: delayed(id.Obj)})
				}
			}
			return true
		})
	}
}

func (r *runner) closureCaptureScope(closure *ast.FuncLit, env *scope) *scope {
	r.a.indexCaptureWrites()
	captured := cloneScope(env)
	seen := map[*ast.Object]bool{}
	ast.Inspect(closure.Body, func(node ast.Node) bool {
		id, ok := node.(*ast.Ident)
		if !ok || id.Obj == nil || id.Obj.Kind != ast.Var || seen[id.Obj] {
			return true
		}
		declaration, ok := id.Obj.Decl.(ast.Node)
		if !ok || declaration.Pos() >= closure.Pos() {
			return true
		}
		seen[id.Obj] = true
		original, ok := env.get(id.Name)
		if !ok {
			return true
		}
		values := []binding{original}
		for _, write := range r.a.captureWrites[id.Obj] {
			if write.position < closure.Pos() && !write.delayed {
				continue
			}
			candidate := binding{file: r.file, expr: write.value}
			// An indirect write changes a concrete variable's value, not the
			// type fixed by its declaration. Keep that identity for model I/O.
			if write.value == nil {
				candidate.typ = r.captureDeclaredType(id)
			}
			if write.value != nil {
				candidate.typ = r.a.exprType(r.file, write.value, env)
				candidate.symbol = r.a.resolve(r.file, write.value, env)
				if fn, ok := unparenExpression(write.value).(*ast.FuncLit); ok {
					candidate.symbol = r.closureID(fn)
				}
			}
			values = append(values, candidate)
		}
		if len(values) > 1 {
			value := joinBindings(values)
			value.uncertain = true
			captured.set(id.Name, value, false)
			r.a.diag("mutable-closure-capture", r.file.rel, r.a.line(closure), "Captured variable "+id.Name+" may change before or between closure invocations")
		}
		return true
	})
	return captured
}

func (r *runner) captureDeclaredType(id *ast.Ident) string {
	if declaration, ok := id.Obj.Decl.(*ast.ValueSpec); ok && declaration.Type != nil {
		return r.a.typeName(r.file, declaration.Type)
	}
	var initial ast.Expr
	switch declaration := id.Obj.Decl.(type) {
	case *ast.ValueSpec:
		for index, name := range declaration.Names {
			if name.Obj == id.Obj && index < len(declaration.Values) {
				initial = declaration.Values[index]
			}
		}
	case *ast.AssignStmt:
		for index, name := range declaration.Lhs {
			if variable := captureVariable(name); variable != nil && variable.Obj == id.Obj && index < len(declaration.Rhs) {
				initial = declaration.Rhs[index]
			}
		}
	}
	// Composite literals have a fixed concrete type. Arbitrary expressions may
	// carry an interface's dynamic value, so do not promote them to certainty.
	if literal, ok := unwrap(initial).(*ast.CompositeLit); ok {
		return r.a.typeName(r.file, literal.Type)
	}
	return ""
}
