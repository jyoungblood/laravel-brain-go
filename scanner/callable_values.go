package scanner

import (
	"go/ast"
	"go/token"
)

// Parentheses preserve values; pointers and other unary operators do not.
func unparenExpression(expression ast.Expr) ast.Expr {
	for {
		parenthesized, ok := expression.(*ast.ParenExpr)
		if !ok {
			return expression
		}
		expression = parenthesized.X
	}
}

func (r *runner) callableValue(expression ast.Expr, value binding, env *scope) binding {
	switch expression := unparenExpression(expression).(type) {
	case *ast.FuncLit:
		value.symbol = r.closureID(expression)
	case *ast.Ident:
		if original, ok := env.get(expression.Name); ok && original.uncertain {
			value.uncertain = true
			value.symbol = ""
			value.candidates = original.candidates
			value.types = original.types
		}
	case *ast.UnaryExpr:
		if expression.Op == token.AND {
			if id := captureVariable(expression.X); id != nil {
				if original, ok := env.get(id.Name); ok && original.uncertain {
					value.uncertain = true
					value.symbol = ""
					value.candidates = original.candidates
				}
			}
		}
	}
	return value
}

func unknownCallable(value binding) binding {
	// Keep known targets as possibilities, never a definite call after indirect
	// mutation becomes possible. A copied value taken earlier remains independent.
	return joinBindings([]binding{value, {file: value.file, typ: value.typ}})
}

func (r *runner) addressCallable(expression ast.Expr, env *scope) {
	id := captureVariable(expression)
	if id == nil || id.Obj == nil {
		return
	}
	value, ok := env.get(id.Name)
	if !ok {
		return
	}
	if _, composite := unparenExpression(value.expr).(*ast.CompositeLit); composite {
		return
	}
	if typ := r.a.symbols[value.typ]; typ != nil && typ.typ != nil {
		if _, concrete := typ.typ.Type.(*ast.StructType); concrete {
			return
		}
	}
	if symbol := r.a.symbols[value.symbol]; symbol != nil && symbol.fn == nil {
		return
	}
	if value.symbol == "" && len(value.candidates) == 0 && r.a.functionInstance(r.a.instanceExpression(r.file, id, env, 0)) == nil {
		return
	}
	if r.addressedCallables == nil {
		r.addressedCallables = map[*ast.Object]bool{}
	}
	r.addressedCallables[id.Obj] = true
	env.set(id.Name, unknownCallable(value), false)
	r.a.diag("indirect-callable", r.file.rel, r.a.line(id), "Address-taken callable "+id.Name+" may be changed through an alias")
}
