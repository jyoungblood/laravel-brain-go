package scanner

import "go/ast"

func (r *runner) authorization(call *ast.CallExpr, pkg, method string, env *scope) {
	if pkg != "go.laravel.com/auth" {
		return
	}
	var ability ast.Expr
	switch method {
	case "Authorize", "Can":
		if len(call.Args) > 1 {
			ability = call.Args[1]
		}
	case "AuthorizeFor", "Allows":
		if len(call.Args) > 2 {
			ability = call.Args[2]
		}
	case "Allowed":
		if sel, ok := baseType(call.Fun).(*ast.SelectorExpr); ok {
			ability = sel.X
		}
	}
	if ability == nil {
		return
	}
	target := r.abilityTarget(ability, env, 0)
	if target == "" {
		r.a.diag("unresolved-authorization", r.file.rel, r.a.line(call), "Authorization ability cannot be determined statically")
		return
	}
	r.a.edge(r.id, target, "authorizes", "policy")
	if n := r.a.nodes[target]; n != nil {
		n.Data["policy"] = true
		r.appendData("authorization", mapData("policy", n.Data["symbol"], "operation", method, "line", r.a.line(call)))
	}
}
func (r *runner) abilityTarget(expr ast.Expr, env *scope, depth int) string {
	if depth > 32 {
		return ""
	}
	if id, ok := expr.(*ast.Ident); ok {
		if b, ok := env.get(id.Name); ok {
			if b.uncertain {
				return ""
			}
			if b.symbol != "" {
				if s := r.a.symbols[b.symbol]; s != nil {
					return s.id
				}
				if r.a.nodes[b.symbol] != nil {
					return b.symbol
				}
			}
			if b.expr != nil {
				return r.abilityTarget(b.expr, env, depth+1)
			}
		}
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		name := r.a.typeName(r.file, call.Fun)
		if (name == "go.laravel.com/auth.Ability" || name == "go.laravel.com/auth.GuestAbility") && len(call.Args) == 1 {
			return r.abilityTarget(call.Args[0], env, depth+1)
		}
		if s := r.a.symbols[r.a.resolve(r.file, call.Fun, env)]; s != nil {
			return s.id
		}
	}
	if fn, ok := expr.(*ast.FuncLit); ok {
		return r.callback(r.id, fn, env, "policy")
	}
	if s := r.a.symbols[r.a.resolve(r.file, expr, env)]; s != nil {
		return s.id
	}
	return ""
}
