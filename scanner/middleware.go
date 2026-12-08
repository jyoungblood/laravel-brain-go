package scanner

import (
	"go/ast"
)

// applicationMiddleware reads only explicit Options.Middleware callbacks. It
// preserves native stack order and distinguishes conditional configuration.
func (a *analyzer) applicationMiddleware() map[string][]string {
	groups := map[string][]string{"Global": {}, "Web": {}, "API": {}}
	for _, file := range a.files {
		ast.Inspect(file.tree, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok || a.typeName(file, lit.Type) != "go.laravel.com.Options" {
				return true
			}
			for _, e := range lit.Elts {
				kv, ok := e.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok || key.Name != "Middleware" {
					continue
				}
				fn, ok := kv.Value.(*ast.FuncLit)
				f := file
				var params *ast.FieldList
				var body *ast.BlockStmt
				if ok {
					params = fn.Type.Params
					body = fn.Body
				} else if named := a.symbols[a.resolve(file, kv.Value, newScope(nil))]; named != nil && named.fn != nil {
					f = named.file
					params = named.fn.Type.Params
					body = named.fn.Body
				}
				if body == nil {
					a.diag("dynamic-middleware", file.rel, a.line(kv), "Middleware configuration callback is unresolved")
					continue
				}
				names := map[string]bool{}
				if params != nil {
					for _, p := range params.List {
						if a.typeName(f, p.Type) == "go.laravel.com.Middleware" {
							for _, n := range p.Names {
								names[n.Name] = true
							}
						}
					}
				}
				var walk func(ast.Node, bool)
				walk = func(node ast.Node, conditional bool) {
					if node == nil {
						return
					}
					ast.Inspect(node, func(n ast.Node) bool {
						if n == nil {
							return false
						}
						if n != node {
							switch branch := n.(type) {
							case *ast.IfStmt:
								walk(branch.Body, true)
								walk(branch.Else, true)
								a.diag("conditional-middleware", f.rel, a.line(branch), "Middleware stack depends on runtime configuration")
								return false
							case *ast.ForStmt:
								walk(branch.Body, true)
								return false
							case *ast.RangeStmt:
								walk(branch.Body, true)
								return false
							case *ast.SwitchStmt:
								walk(branch.Body, true)
								return false
							case *ast.TypeSwitchStmt:
								walk(branch.Body, true)
								return false
							case *ast.SelectStmt:
								walk(branch.Body, true)
								return false
							}
						}
						if assignment, ok := n.(*ast.AssignStmt); ok {
							for i, lhs := range assignment.Lhs {
								if i >= len(assignment.Rhs) {
									continue
								}
								target, ok := lhs.(*ast.SelectorExpr)
								if !ok {
									continue
								}
								owner, ok := target.X.(*ast.Ident)
								if !ok || !names[owner.Name] {
									continue
								}
								if _, ok := groups[target.Sel.Name]; !ok {
									continue
								}
								lit, known := assignment.Rhs[i].(*ast.CompositeLit)
								if !known {
									groups[target.Sel.Name] = []string{"conditional:unknown"}
									a.diag("dynamic-middleware", f.rel, a.line(assignment), "Middleware stack assignment cannot be determined statically")
									continue
								}
								values := []string{}
								for _, item := range lit.Elts {
									name := a.middlewareName(f, item, newScope(nil))
									if conditional {
										name = "conditional:" + name
									}
									values = append(values, name)
								}
								if conditional {
									for _, old := range groups[target.Sel.Name] {
										values = append(values, "conditional:"+old)
									}
								}
								groups[target.Sel.Name] = values
							}
						}
						call, ok := n.(*ast.CallExpr)
						if !ok {
							return true
						}
						sel, ok := call.Fun.(*ast.SelectorExpr)
						if !ok {
							return true
						}
						targets := []string{}
						if stack, ok := sel.X.(*ast.SelectorExpr); ok {
							if variable, ok := stack.X.(*ast.Ident); ok && names[variable.Name] {
								if _, known := groups[stack.Sel.Name]; known {
									targets = []string{stack.Sel.Name}
								}
							}
						} else if variable, ok := sel.X.(*ast.Ident); ok && names[variable.Name] {
							targets = []string{"Global", "Web", "API"}
						}
						values := []string{}
						for _, arg := range call.Args {
							name := a.middlewareName(f, arg, newScope(nil))
							if conditional {
								name = "conditional:" + name
							}
							values = append(values, name)
						}
						for _, target := range targets {
							switch sel.Sel.Name {
							case "Append":
								groups[target] = append(groups[target], values...)
							case "Prepend":
								groups[target] = append(values, groups[target]...)
							case "Remove":
								kept := []string{}
								for _, old := range groups[target] {
									remove := false
									for _, v := range values {
										if v == old {
											remove = true
										}
										if conditional && v == "conditional:"+old {
											old = "conditional:" + old
										}
									}
									if !remove {
										kept = append(kept, old)
									}
								}
								groups[target] = kept
							case "Replace":
								for i, old := range groups[target] {
									for _, v := range values {
										if v == old {
											groups[target][i] = v
										}
									}
								}
							}
						}
						return false
					})
				}
				walk(body, false)
			}
			return true
		})
	}
	return groups
}
