package scanner

import (
	"go/ast"
	"strings"
)

// Message literals retain their template dependencies even when returned from
// a Mailable.Build method. Only the native type qualifies, not lookalike fields.
func (r *runner) mailTemplates(lit *ast.CompositeLit, env *scope) {
	if r.a.unaliasType(r.a.typeName(r.file, lit.Type)) != "go.laravel.com/mail.Message" {
		return
	}
	fields := map[string]ast.Expr{}
	for _, element := range lit.Elts {
		if pair, ok := element.(*ast.KeyValueExpr); ok {
			if key, ok := pair.Key.(*ast.Ident); ok {
				fields[key.Name] = pair.Value
			}
		}
	}
	for _, field := range []string{"View", "TextView"} {
		expr := fields[field]
		if expr == nil {
			continue
		}
		if value, known := r.a.stringValue(r.file, expr, env); known && value == "" {
			continue
		}
		// Native mail prefers an explicitly supplied text body over TextView.
		if field == "TextView" && fields["Text"] != nil {
			if value, known := r.a.stringValue(r.file, fields["Text"], env); known && value != "" {
				continue
			}
		}
		r.mailViewEdge(r.id, expr, env, field == "TextView")
	}
}

// Mail and notification APIs both take their message at argument one. In
// notification calls later arguments are recipients, not the dispatched type.
func (r *runner) delivery(call *ast.CallExpr, pkg, method string, env *scope) {
	kind, edge := "", ""
	switch pkg {
	case "go.laravel.com/mail":
		switch method {
		case "Send", "Queue", "SendEmail", "QueueEmail":
			kind, edge = "mail", "sends"
		}
	case "go.laravel.com/notification":
		switch method {
		case "Send", "Queue", "SendAll", "QueueAll":
			kind, edge = "notification", "notifies"
		}
	}
	if kind == "" || len(call.Args) < 2 {
		return
	}
	target := r.a.exprType(r.file, call.Args[1], env)
	id := ""
	if strings.HasPrefix(target, "go.laravel.com/mail.") {
		// One-off framework Message/Email values have no application declaration.
		// Retain the operation without inventing a source node for framework code.
	} else {
		id = r.dispatch(call.Args[1], env, kind, edge)
	}
	operation := mapData("kind", kind, "method", method, "queued", strings.HasPrefix(method, "Queue"), "target", id, "targetType", target, "line", r.a.line(call), "startOffset", r.a.fset.Position(call.Pos()).Offset, "endOffset", r.a.fset.Position(call.End()).Offset)
	r.appendData("deliveries", operation)
	if id != "" {
		name := "Build"
		if kind == "notification" {
			name = "Messages"
		}
		if member, ok := r.a.promotedSelector(target, name, r.file.pkg); ok && member.method != nil {
			r.a.edge(id, member.method.id, "builds message", "builds-message")
		}
	}
}
