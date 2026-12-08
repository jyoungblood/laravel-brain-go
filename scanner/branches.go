package scanner

import (
	"go/ast"
	"reflect"
	"sort"
	"strings"
)

// Each branch owns its lexical environments. Joining never promotes a branch-local
// declaration into its parent, and includes the untouched environment for loops
// and conditionals that may execute zero times.
func cloneScope(s *scope) *scope {
	if s == nil {
		return nil
	}
	out := newScope(cloneScope(s.parent))
	for name, b := range s.vars {
		out.vars[name] = b
	}
	return out
}
func joinScopes(target *scope, branches ...*scope) {
	if target == nil || len(branches) == 0 {
		return
	}
	for name := range target.vars {
		values := make([]binding, 0, len(branches))
		for _, branch := range branches {
			values = append(values, branch.vars[name])
		}
		target.vars[name] = joinBindings(values)
	}
	parents := make([]*scope, len(branches))
	for i, b := range branches {
		parents[i] = b.parent
	}
	joinScopes(target.parent, parents...)
}
func joinBindings(values []binding) binding {
	first := values[0]
	same := true
	for _, b := range values[1:] {
		if !reflect.DeepEqual(first, b) {
			same = false
			break
		}
	}
	if same {
		return first
	}
	out := binding{file: first.file, typ: first.typ, uncertain: true}
	symbols := map[string]bool{}
	types := map[string]bool{}
	exprs := map[ast.Expr]bool{}
	for _, b := range values {
		if b.typ != out.typ {
			out.typ = ""
		}
		if b.symbol != "" {
			symbols[b.symbol] = true
		}
		for _, v := range b.candidates {
			symbols[v] = true
		}
		if b.typ != "" {
			types[b.typ] = true
		}
		for _, v := range b.types {
			types[v] = true
		}
		if b.expr != nil {
			exprs[b.expr] = true
		}
		for _, v := range b.alternatives {
			exprs[v] = true
		}
	}
	for v := range symbols {
		out.candidates = append(out.candidates, v)
	}
	sort.Strings(out.candidates)
	for v := range types {
		out.types = append(out.types, v)
	}
	sort.Strings(out.types)
	for v := range exprs {
		out.alternatives = append(out.alternatives, v)
	}
	sort.Slice(out.alternatives, func(i, j int) bool { return out.alternatives[i].Pos() < out.alternatives[j].Pos() })
	return out
}
func (r *runner) possibleBindings(source string, e ast.Expr, env *scope) bool {
	var b binding
	var found bool
	var member string
	switch v := baseType(e).(type) {
	case *ast.Ident:
		b, found = env.get(v.Name)
	case *ast.SelectorExpr:
		if id, ok := v.X.(*ast.Ident); ok {
			b, found = env.get(id.Name)
			member = v.Sel.Name
		}
	}
	if !found || !b.uncertain {
		return false
	}
	names := b.candidates
	if member != "" {
		names = nil
		for _, typ := range append(append([]string{}, b.types...), b.candidates...) {
			names = append(names, typ+"."+member)
		}
	}
	targets := []string{}
	for _, name := range names {
		id := name
		label := "closure"
		if s := r.a.symbols[name]; s != nil && s.fn != nil {
			id = s.id
			label = s.fnName()
		} else if r.a.nodes[name] == nil && !(strings.HasPrefix(name, "fn::") && strings.Contains(name, ".closure@")) {
			continue
		}
		// A captured variable can later receive a function literal whose node
		// has not been inventoried yet. Scan validates/filter endpoints after
		// every body is analyzed, so retain that known declaration's candidate.
		r.a.edge(source, id, "possible "+label, "possible-call")
		targets = append(targets, id)
	}
	r.a.diag("conditional-binding", r.file.rel, r.a.line(e), "Control flow leaves multiple possible values for "+exprText(e))
	r.appendData("possibleCalls", mapData("expression", exprText(e), "targets", targets, "line", r.a.line(e)))
	return true
}

func (r *runner) branchCases(cases []ast.Stmt, env *scope) {
	r.branchCasesBound(cases, env, false, nil)
}

func (r *runner) branchCasesBound(cases []ast.Stmt, env *scope, exhaustive bool, bind func(ast.Stmt, *scope)) {
	branches := []*scope{}
	hasDefault := false
	before := r.conditional
	r.conditional = true
	for _, c := range cases {
		switch v := c.(type) {
		case *ast.CaseClause:
			hasDefault = hasDefault || len(v.List) == 0
		case *ast.CommClause:
			hasDefault = hasDefault || v.Comm == nil
		}
		branch := cloneScope(env)
		if bind != nil {
			bind(c, branch)
		}
		r.stmt(c, branch)
		branches = append(branches, branch)
	}
	r.conditional = before
	if !hasDefault && !exhaustive {
		branches = append(branches, cloneScope(env))
	}
	joinScopes(env, branches...)
}
