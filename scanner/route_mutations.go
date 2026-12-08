package scanner

import (
	"fmt"
	"go/ast"
)

// A saved *routing.Route still refers to the same registration after aliasing.
// Its name is replaced relative to the router's prefix; exclusions apply after
// all middleware additions, independently of the order of the modifier calls.
type routeRegistration struct {
	ids        []string
	context    routeContext
	namePrefix string
}

func (r *runner) registeredRoute(expr ast.Expr, env *scope) *routeRegistration {
	root, chain := callChain(expr)
	if id, ok := root.(*ast.Ident); ok {
		if b, ok := env.get(id.Name); ok && b.registered != nil {
			return b.registered
		}
	}
	for _, call := range chain {
		if registration := r.registeredRoutes[call.call.Pos()]; registration != nil {
			return registration
		}
	}
	return nil
}
func effectiveRouteMiddleware(rc routeContext) []string {
	out := []string{}
	for _, middleware := range rc.middleware {
		excluded := false
		for _, drop := range rc.without {
			excluded = excluded || middleware == drop
		}
		if !excluded {
			out = append(out, middleware)
		}
	}
	return out
}
func (r *runner) applyRouteModifiers(rc *routeContext, namePrefix string, calls []chainCall, env *scope) {
	for _, call := range calls {
		if len(call.call.Args) == 0 {
			continue
		}
		switch call.name {
		case "Name":
			if value, ok := r.a.stringValue(r.file, call.call.Args[0], env); ok {
				rc.name = namePrefix + value
			} else {
				rc.unresolved = true
				rc.name = namePrefix + "{dynamic-name:" + digest(r.file.rel+fmt.Sprint(call.call.Pos())) + "}"
				r.a.diag("dynamic-route-configuration", r.file.rel, r.a.line(call.call), "Route name cannot be determined statically")
			}
		case "Middleware":
			for _, arg := range call.call.Args {
				rc.middleware = append(rc.middleware, r.a.middlewareName(r.file, arg, env))
			}
		case "Without":
			for _, arg := range call.call.Args {
				rc.without = append(rc.without, r.a.middlewareName(r.file, arg, env))
			}
		}
	}
}
func (r *runner) mutateRoute(registration *routeRegistration, calls []chainCall, env *scope) {
	if r.conditional {
		registration.context.unresolved = true
		r.a.diag("conditional-route-mutation", r.file.rel, r.a.line(calls[0].call), "Route modifiers depend on runtime control flow")
	} else {
		r.applyRouteModifiers(&registration.context, registration.namePrefix, calls, env)
	}
	for _, id := range registration.ids {
		node := r.a.nodes[id]
		if node == nil {
			continue
		}
		node.Data["name"] = registration.context.name
		node.Data["middleware"] = effectiveRouteMiddleware(registration.context)
		if registration.context.unresolved {
			node.Data["unresolved"] = true
		}
		for key, edge := range r.a.edges {
			if edge.Source == id && edge.Type == "route-to-middleware" {
				delete(r.a.edges, key)
			}
		}
		for _, middleware := range effectiveRouteMiddleware(registration.context) {
			mid := "middleware::" + middleware
			r.a.addNode(mid, "middleware", middleware, mapData("fqcn", middleware, "sourceLanguage", "go"))
			r.a.edge(id, mid, "middleware", "route-to-middleware")
		}
	}
}
