package scanner

import (
	"fmt"
	"go/ast"
)

// collect records a nested control-flow branch while preserving analysis state.
func (r *runner) collect(run func()) []any {
	parent := r.flow
	r.flow = []any{}
	run()
	result := r.flow
	r.flow = parent
	return result
}
func flowHasN1(steps []any) bool {
	for _, v := range steps {
		if s, ok := v.(map[string]any); ok {
			if s["n1"] == true {
				return true
			}
			for _, key := range []string{"body", "then", "else"} {
				if nested, ok := s[key].([]any); ok && flowHasN1(nested) {
					return true
				}
			}
		}
	}
	return false
}
func (r *runner) step(kind string, n ast.Node) {
	step := mapData("type", kind, "label", shortStatement(n), "line", r.a.line(n))
	start, end := r.a.fset.Position(n.Pos()).Offset, r.a.fset.Position(n.End()).Offset
	if node := r.a.nodes[r.id]; node != nil {
		for _, key := range []string{"cacheOps", "httpCalls", "dbQueries"} {
			items, _ := node.Data[key].([]any)
			for _, v := range items {
				m, ok := v.(map[string]any)
				if !ok {
					continue
				}
				begin, _ := m["startOffset"].(int)
				finish, _ := m["endOffset"].(int)
				if begin < start || finish > end {
					continue
				}
				switch key {
				case "cacheOps":
					step["cache"] = m
					if kind != "return" {
						step["type"] = "cache"
					}
				case "httpCalls":
					existing, _ := step["http"].([]any)
					step["http"] = append(existing, m)
				case "dbQueries":
					if m["inLoop"] == true {
						step["n1"] = true
					}
				}
			}
		}
	}
	bodies := []any{}
	ast.Inspect(n, func(child ast.Node) bool {
		fn, ok := child.(*ast.FuncLit)
		if !ok {
			return true
		}
		id := "fn::" + r.file.pkg + ".closure@" + r.file.rel + ":" + fmt.Sprint(r.a.line(fn)) + ":" + fmt.Sprint(r.a.fset.Position(fn.Pos()).Column)
		if node := r.a.nodes[id]; node != nil {
			if body, ok := node.Data["flowSteps"].([]any); ok {
				bodies = append(bodies, body...)
			}
		}
		return false
	})
	if len(bodies) > 0 {
		step["body"] = bodies
		step["type"] = "loop"
		if flowHasN1(bodies) {
			step["n1"] = true
		}
	}
	r.flow = append(r.flow, step)
}
func shortStatement(n ast.Node) string {
	switch t := n.(type) {
	case *ast.ExprStmt:
		return exprText(shortExpr(t.X))
	case *ast.AssignStmt:
		c := *t
		c.Rhs = make([]ast.Expr, len(t.Rhs))
		for i, e := range t.Rhs {
			c.Rhs[i] = shortExpr(e)
		}
		return exprText(&c)
	case *ast.ReturnStmt:
		c := *t
		c.Results = make([]ast.Expr, len(t.Results))
		for i, e := range t.Results {
			c.Results[i] = shortExpr(e)
		}
		return exprText(&c)
	default:
		return exprText(n)
	}
}

// Copy only expression paths that can hold closures; never mutate source ASTs.
func shortExpr(e ast.Expr) ast.Expr {
	switch t := e.(type) {
	case *ast.FuncLit:
		return &ast.FuncLit{Type: t.Type, Body: &ast.BlockStmt{}}
	case *ast.CallExpr:
		c := *t
		c.Fun = shortExpr(t.Fun)
		c.Args = make([]ast.Expr, len(t.Args))
		for i, a := range t.Args {
			c.Args[i] = shortExpr(a)
		}
		return &c
	case *ast.SelectorExpr:
		c := *t
		c.X = shortExpr(t.X)
		return &c
	case *ast.BinaryExpr:
		c := *t
		c.X = shortExpr(t.X)
		c.Y = shortExpr(t.Y)
		return &c
	case *ast.UnaryExpr:
		c := *t
		c.X = shortExpr(t.X)
		return &c
	case *ast.ParenExpr:
		c := *t
		c.X = shortExpr(t.X)
		return &c
	case *ast.KeyValueExpr:
		c := *t
		c.Value = shortExpr(t.Value)
		return &c
	case *ast.CompositeLit:
		c := *t
		c.Elts = make([]ast.Expr, len(t.Elts))
		for i, a := range t.Elts {
			c.Elts[i] = shortExpr(a)
		}
		return &c
	default:
		return e
	}
}
