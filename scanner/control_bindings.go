package scanner

import (
	"go/ast"
	"go/token"
)

func instanceBinding(file *sourceFile, instance typeInstance) binding {
	return binding{file: file, typ: instance.name, instance: &instance}
}

// A tuple's later results must carry their own instantiated declaration, not
// the call expression (which denotes its first result in scalar lookups).
func (a *analyzer) tupleBinding(file *sourceFile, expression ast.Expr, index int, env *scope) binding {
	for {
		parenthesized, ok := expression.(*ast.ParenExpr)
		if !ok {
			break
		}
		expression = parenthesized.X
	}
	if call, ok := expression.(*ast.CallExpr); ok {
		return instanceBinding(file, a.callResultInstance(file, call, index, env, 0))
	}
	return binding{file: file}
}

func (r *runner) rangeBindings(statement *ast.RangeStmt, env *scope) []binding {
	value := r.a.instanceExpression(r.file, statement.X, env, 0)
	if collection := r.a.collectionInstance(value); collection != nil {
		if collection.kind == "channel" || collection.kind == "sequence" {
			return []binding{instanceBinding(r.file, collection.value)}
		}
		return []binding{instanceBinding(r.file, collection.key), instanceBinding(r.file, collection.value)}
	}
	if signature := r.a.functionInstance(value); signature != nil && len(signature.parameters) == 1 && len(signature.results) == 0 {
		if yield := r.a.functionInstance(signature.parameters[0]); yield != nil && len(yield.results) == 1 && yield.results[0].name == "bool" && len(yield.parameters) <= 2 {
			values := make([]binding, 0, len(yield.parameters))
			for _, parameter := range yield.parameters {
				values = append(values, instanceBinding(r.file, parameter))
			}
			return values
		}
	}
	// Integer and string ranges have scalar iteration values. Other shapes
	// remain unknown instead of guessing a container's declaration as a value.
	if value.name == "string" {
		return []binding{instanceBinding(r.file, typeInstance{name: "int"}), instanceBinding(r.file, typeInstance{name: "rune"})}
	}
	return []binding{instanceBinding(r.file, value), {file: r.file}}
}

func (r *runner) typeSwitch(statement *ast.TypeSwitchStmt, env *scope) {
	inner := newScope(env)
	r.stmt(statement.Init, inner)
	r.stmt(statement.Assign, inner)
	name := ""
	if assignment, ok := statement.Assign.(*ast.AssignStmt); ok && assignment.Tok == token.DEFINE && len(assignment.Lhs) == 1 {
		if id, ok := assignment.Lhs[0].(*ast.Ident); ok {
			name = id.Name
		}
	}
	r.branchCasesBound(statement.Body.List, inner, false, func(clause ast.Stmt, branch *scope) {
		c, ok := clause.(*ast.CaseClause)
		if !ok || name == "" || len(c.List) != 1 {
			return
		}
		if id, ok := c.List[0].(*ast.Ident); ok && id.Name == "nil" {
			return
		}
		branch.set(name, instanceBinding(r.file, r.a.instanceType(r.file, c.List[0], nil)), false)
	})
}
