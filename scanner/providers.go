package scanner

import (
	"go/ast"
	"sort"
	"strings"
)

// Go's registrar stores typed values eagerly. These are not PHP aliases,
// constructors, or deferrable provider promises, so only explicit registrations
// and source-resolvable concrete types become binding facts.
func (r *runner) providers(call *ast.CallExpr, env *scope) {
	a := r.a
	pkg, method, _ := a.callRoot(r.file, call, env)
	if pkg != "go.laravel.com.Registrar" || (method != "Services" && method != "Packages") {
		return
	}
	caller := a.symbols[strings.TrimPrefix(r.id, "fn::")]
	if caller == nil {
		return
	}
	provider := a.symbols[caller.owner]
	if provider == nil {
		return
	}
	if method == "Packages" {
		if a.opts.DisableServiceProviders {
			return
		}
		for _, arg := range call.Args {
			child := a.symbols[a.exprType(r.file, arg, env)]
			if child == nil || a.nodes[child.id] == nil || a.nodes[child.id].Type != "service_provider" {
				a.diag("unresolved-package-registration", r.file.rel, a.line(call), "Package registration cannot be resolved from source")
				continue
			}
			a.edge(provider.id, child.id, "registers package", "registers-provider")
		}
		return
	}
	n := a.nodes[provider.id]
	bindings, _ := n.Data["bindings"].([]any)
	keys := map[string]bool{}
	if prior, ok := n.Data["provider"].(map[string]any); ok {
		if all, ok := prior["bindingKeys"].([]string); ok {
			for _, k := range all {
				keys[k] = true
			}
		}
	}
	for _, arg := range call.Args {
		typ := a.exprType(r.file, arg, env)
		s := a.symbols[typ]
		if s == nil || s.typ == nil {
			a.diag("unresolved-service-registration", r.file.rel, a.line(call), "Typed registrar service value cannot be resolved from source")
			continue
		}
		bindings = append(bindings, mapData("abstract", typ, "concrete", typ, "lifetime", "application", "kind", "typed-value"))
		keys[typ] = true
		a.edge(provider.id, s.id, "registers typed service", "provider-binding")
	}
	ordered := []string{}
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	n.Data["bindings"] = bindings
	if !a.opts.DisableServiceProviders {
		n.Data["provider"] = mapData("deferred", false, "bindingKeys", ordered, "evidence", "Laravel Go Package.Register is eager; values have concrete Go types")
	}
}
