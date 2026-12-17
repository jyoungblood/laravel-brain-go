package scanner

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"

	"go.laravel.com/str"
)

type routeContext struct {
	prefix, name, domain string
	middleware           []string
	without              []string
	conditional          bool
	unresolved           bool
}
type chainCall struct {
	call *ast.CallExpr
	name string
}

// callChain walks fluent receivers from their origin to the final method.
func callChain(e ast.Expr) (ast.Expr, []chainCall) {
	var out []chainCall
	var walk func(ast.Expr) ast.Expr
	walk = func(e ast.Expr) ast.Expr {
		call, ok := e.(*ast.CallExpr)
		if !ok {
			return e
		}
		fun := baseType(call.Fun)
		if sel, ok := fun.(*ast.SelectorExpr); ok {
			root := walk(sel.X)
			out = append(out, chainCall{call, sel.Sel.Name})
			return root
		}
		out = append(out, chainCall{call, exprText(fun)})
		return fun
	}
	root := walk(e)
	return root, out
}
func (a *analyzer) callRoot(f *sourceFile, call *ast.CallExpr, env *scope) (string, string, []chainCall) {
	root, chain := callChain(call)
	method := ""
	if len(chain) > 0 {
		method = chain[len(chain)-1].name
	}
	seen := map[string]bool{}
	for depth := 0; depth < 16; depth++ {
		id, ok := root.(*ast.Ident)
		if !ok {
			break
		}
		if seen[id.Name] {
			break
		}
		seen[id.Name] = true
		if b, shadow := env.get(id.Name); shadow {
			if b.expr != nil && !b.uncertain {
				if sel, ok := baseType(b.expr).(*ast.SelectorExpr); ok {
					pkg := a.frameworkReceiver(a.exprType(f, sel.X, env))
					if receiver, ok := sel.X.(*ast.Ident); ok {
						if _, shadow := env.get(receiver.Name); !shadow && f.imports[receiver.Name] != "" {
							pkg = f.imports[receiver.Name]
						}
					}
					if pkg != "" {
						copy := *call
						copy.Fun = b.expr
						return pkg, sel.Sel.Name, []chainCall{{call: &copy, name: sel.Sel.Name}}
					}
				}
			}
			if b.expr != nil {
				next, prior := callChain(b.expr)
				if ident, ok := next.(*ast.Ident); ok && ident.Name != id.Name {
					root = next
					chain = append(prior, chain...)
					continue
				}
			}
			return a.frameworkReceiver(b.typ), method, chain
		}
		if pkg := f.imports[id.Name]; pkg != "" {
			return pkg, method, chain
		}
		if fn := a.symbols[f.pkg+"."+id.Name]; fn != nil && fn.fn != nil && len(fn.results) > 0 {
			return a.frameworkReceiver(fn.results[0]), method, chain
		}
		break
	}
	if sel, ok := baseType(call.Fun).(*ast.SelectorExpr); ok {
		if _, nested := sel.X.(*ast.CallExpr); !nested {
			return a.frameworkReceiver(a.exprType(f, sel.X, env)), method, chain
		}
	}
	return "", method, chain
}
func (a *analyzer) unaliasType(typ string) string {
	seen := map[string]bool{}
	for !seen[typ] {
		seen[typ] = true
		s := a.symbols[typ]
		if s == nil || s.typ == nil || !s.typ.Assign.IsValid() {
			break
		}
		next := a.typeName(s.file, s.typ.Type)
		if next == "" {
			break
		}
		typ = next
	}
	return typ
}
func (a *analyzer) frameworkReceiver(typ string) string {
	switch typ = a.unaliasType(typ); typ {
	case "go.laravel.com/model.Builder", "go.laravel.com/model.UniqueRule", "go.laravel.com/model.ExistsRule":
		return "go.laravel.com/model"
	case "go.laravel.com/mail.Mailer":
		return "go.laravel.com/mail"
	case "go.laravel.com/notification.Notifier":
		return "go.laravel.com/notification"
	case "go.laravel.com/auth.Ability", "go.laravel.com/auth.GuestAbility":
		return "go.laravel.com/auth"

	case "net/http.Client":
		return "net/http"
	case "database/sql.DB", "database/sql.Tx", "database/sql.Stmt":
		return "database/sql"
	case "go.laravel.com/cache.Cache", "go.laravel.com/cache.AtomicLock":
		return "go.laravel.com/cache"
	case "go.laravel.com/db.Query", "go.laravel.com/db.DB", "go.laravel.com/db.SchemaBuilder", "go.laravel.com/db.Migrator":
		return "go.laravel.com/db"
	case "go.laravel.com/httpclient.Client":
		return "go.laravel.com/httpclient"
	case "go.laravel.com/event.Dispatcher":
		return "go.laravel.com/event"
	case "go.laravel.com/queue.Queue", "go.laravel.com/queue.PendingDispatch":
		return "go.laravel.com/queue"
	}
	return typ
}
func (a *analyzer) findRegistrations() {
	a.routeHelpers = map[string]bool{}
	middleware := a.applicationMiddleware()
	for _, f := range a.files {
		ast.Inspect(f.tree, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			env := newScope(nil)
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Group" && len(call.Args) > 0 {
				if sym := a.resolve(f, call.Args[0], env); sym != "" {
					a.routeHelpers[sym] = true
				}
			}
			if sym := a.symbols[a.resolve(f, call.Fun, env)]; sym != nil && sym.fn != nil && sym.fn.Type.Params != nil {
				for _, p := range sym.fn.Type.Params.List {
					if a.typeName(sym.file, p.Type) == "go.laravel.com/routing.Router" {
						a.routeHelpers[sym.name] = true
					}
				}
			}
			return true
		})
	}

	for _, f := range a.files {
		ast.Inspect(f.tree, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			typ := a.typeName(f, lit.Type)
			if typ != "go.laravel.com.Routes" {
				return true
			}
			apiPrefix := "/api"
			apiUnresolved := false
			for _, e := range lit.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "APIPrefix" {
						if value, ok := a.stringValue(f, kv.Value, newScope(nil)); ok {
							if value != "" {
								apiPrefix = value
							}
						} else {
							apiUnresolved = true
							apiPrefix = "/{dynamic-api-prefix:" + digest(f.rel+fmt.Sprint(a.line(kv))) + "}"
							a.diag("dynamic-api-prefix", f.rel, a.line(kv), "API prefix cannot be determined statically")
						}
					}
				}
			}
			a.apiPrefix = apiPrefix
			for _, e := range lit.Elts {
				kv, ok := e.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok {
					continue
				}
				switch key.Name {
				case "Web", "API", "Bare":
					sym := a.resolve(f, kv.Value, newScope(nil))
					rc := routeContext{middleware: append([]string{}, middleware["Global"]...)}
					if key.Name == "API" {
						rc.prefix = apiPrefix
						rc.unresolved = apiUnresolved
						rc.middleware = append(rc.middleware, "api")
						rc.middleware = append(rc.middleware, middleware["API"]...)
					}
					if key.Name == "Web" {
						rc.middleware = append(rc.middleware, "web")
						rc.middleware = append(rc.middleware, middleware["Web"]...)
					}
					if sym != "" {
						a.routeRoots[sym] = rc
					}
				case "Health":
					if uri, ok := a.stringValue(f, kv.Value, newScope(nil)); ok && uri != "" {
						a.addNode("route::GET::"+uri, "route", "GET "+uri, mapData("uri", uri, "method", "GET", "httpMethods", []string{"GET"}, "implicitHead", true, "middleware", []string{}, "file", f.rel, "line", a.line(kv), "frameworkGenerated", true, "sourceLanguage", "go"))
					} else if _, known := a.stringValue(f, kv.Value, newScope(nil)); !known {
						a.diag("dynamic-health-route", f.rel, a.line(kv), "Health route cannot be determined statically")
					}
				}
			}
			return true
		})
	}
}
func mapData(pairs ...any) map[string]any {
	m := map[string]any{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[pairs[i].(string)] = pairs[i+1]
	}
	return m
}
func joinRoute(prefix, uri string) string {
	v := "/" + strings.Trim(strings.TrimRight(prefix, "/")+"/"+strings.TrimLeft(uri, "/"), "/")
	if v == "" {
		return "/"
	}
	return v
}
func (a *analyzer) routerContext(f *sourceFile, e ast.Expr, env *scope) (routeContext, bool) {
	root, chain := callChain(e)
	id, ok := root.(*ast.Ident)
	if !ok {
		return routeContext{}, false
	}
	b, ok := env.get(id.Name)
	if !ok || b.router == nil {
		return routeContext{}, false
	}
	rc := *b.router
	rc.middleware = append([]string{}, rc.middleware...)
	rc.without = append([]string{}, rc.without...)
	for _, c := range chain {
		if len(c.call.Args) == 0 {
			continue
		}
		val, known := a.stringValue(f, c.call.Args[0], env)
		if !known && (c.name == "Prefix" || c.name == "Name" || c.name == "Domain") {
			rc.unresolved = true
			val = "{dynamic-" + strings.ToLower(c.name) + ":" + digest(f.rel+fmt.Sprint(c.call.Pos())) + "}"
			a.diag("dynamic-route-configuration", f.rel, a.line(c.call), "Route "+strings.ToLower(c.name)+" cannot be determined statically")
		}
		switch c.name {
		case "Prefix":
			rc.prefix = joinRoute(rc.prefix, val)
		case "Name":
			rc.name += val
		case "Domain":
			rc.domain = val
		case "Middleware":
			for _, arg := range c.call.Args {
				rc.middleware = append(rc.middleware, a.middlewareName(f, arg, env))
			}
		case "Without":
			for _, arg := range c.call.Args {
				rc.without = append(rc.without, a.middlewareName(f, arg, env))
			}
		}
	}
	return rc, true
}
func (a *analyzer) middlewareName(f *sourceFile, e ast.Expr, env *scope) string {
	if s, ok := a.stringValue(f, e, env); ok {
		return s
	}
	if name := a.resolve(f, e, env); name != "" {
		return name
	}
	if c, ok := e.(*ast.CallExpr); ok {
		pkg, _, chain := a.callRoot(f, c, env)
		if pkg == "go.laravel.com/auth" && len(chain) > 1 && chain[0].name == "Via" {
			for _, modifier := range chain[1:] {
				switch modifier.name {
				case "Optional":
					return pkg + ".Via.Optional"
				case "Or", "OrSession":
				default:
					return exprText(e)
				}
			}
			return pkg + ".Via"
		}
		if name := a.resolve(f, c.Fun, env); name != "" {
			return name
		}
	}
	return exprText(e)
}
func (r *runner) route(call *ast.CallExpr, env *scope) bool {
	a := r.a
	root, chain := callChain(call)
	if id, ok := root.(*ast.Ident); ok {
		if binding, ok := env.get(id.Name); ok && binding.registered != nil {
			r.mutateRoute(binding.registered, chain, env)
			return true
		}
	}
	rc, ok := a.routerContext(r.file, root, env)
	if !ok {
		return false
	}
	rc.conditional = rc.conditional || r.conditional
	for i, c := range chain {
		if c.name == "Group" && len(c.call.Args) == 1 {
			receiver := root
			if sel, ok := c.call.Fun.(*ast.SelectorExpr); ok {
				receiver = sel.X
			}
			groupRC, _ := a.routerContext(r.file, receiver, env)
			groupRC.conditional = rc.conditional
			if fn, ok := c.call.Args[0].(*ast.FuncLit); ok {
				inner := newScope(env)
				r.bindParams(inner, fn.Type.Params)
				if fn.Type.Params != nil {
					for _, f := range fn.Type.Params.List {
						for _, n := range f.Names {
							b := inner.vars[n.Name]
							if b.typ == "go.laravel.com/routing.Router" {
								b.router = &groupRC
								inner.vars[n.Name] = b
							}
						}
					}
				}
				r.block(fn.Body, inner)
				return true
			}
			if s := a.symbols[a.resolve(r.file, c.call.Args[0], env)]; s != nil && s.fn != nil && s.fn.Body != nil {
				if r.expandRouter(s, groupRC) {
					return true
				}
			}
			a.diag("dynamic-route-group", r.file.rel, a.line(c.call), "Cannot resolve route group callback")
			return true
		}
		if !routeMethod(c.name) {
			continue
		}
		if r.seenRoutes[c.call.Pos()] {
			return true
		}
		r.seenRoutes[c.call.Pos()] = true
		receiver := root
		if sel, ok := c.call.Fun.(*ast.SelectorExpr); ok {
			receiver = sel.X
		}
		rc, _ = a.routerContext(r.file, receiver, env)
		rc.conditional = rc.conditional || r.conditional
		suffix := chain[i+1:]
		namePrefix := rc.name
		r.applyRouteModifiers(&rc, namePrefix, suffix, env)

		if c.name == "Resource" || c.name == "APIResource" || c.name == "Singleton" {
			r.resource(c, rc, suffix, env)
			return true
		}
		args := c.call.Args
		methods := []string{strings.ToUpper(c.name)}
		anyMethod := false
		uriIndex := 0
		handlerIndex := 1
		switch c.name {
		case "Get":
			methods = []string{"GET", "HEAD"}
		case "Any":
			anyMethod = true
			methods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}
		case "Match":
			uriIndex = 1
			handlerIndex = 2
			methods = r.httpMethods(args, env)
			if len(methods) == 0 {
				a.diag("dynamic-route-methods", r.file.rel, a.line(c.call), "Route method list cannot be determined statically")
				return true
			}
			if len(methods) == 1 && methods[0] == "ANY" {
				anyMethod = true
				methods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}
			}
		case "Fallback":
			uriIndex = -1
			handlerIndex = 0
			if strings.HasPrefix(a.laravelVersion, "v0.3.") || strings.HasPrefix(a.laravelVersion, "v0.4.") {
				methods = []string{"GET", "HEAD"}
				break
			}
			anyMethod = true
			methods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}
		case "View", "Inertia":
			methods = []string{"GET", "HEAD"}
		case "Redirect", "PermanentRedirect":
			anyMethod = true
			methods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}
		case "Handle":
			handlerIndex = 1
		}
		uri := "{fallback...}"
		known := true
		if uriIndex >= 0 {
			if len(args) <= uriIndex {
				return true
			}
			uri, known = a.stringValue(r.file, args[uriIndex], env)
		}
		if !known {
			a.diag("dynamic-route", r.file.rel, a.line(c.call), "Route path cannot be determined statically: "+exprText(args[uriIndex]))
			uri = "{dynamic:" + digest(r.file.rel+fmt.Sprint(a.line(c.call))) + "}"
		}
		if c.name == "Handle" {
			if verb, p, ok := strings.Cut(uri, " "); ok {
				methods = []string{verb}
				uri = strings.TrimSpace(p)
			} else {
				anyMethod = true
				methods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}
			}
		}
		ids := r.addRoutes(joinRoute(rc.prefix, uri), methods, rc, c.call)
		if r.registeredRoutes == nil {
			r.registeredRoutes = map[token.Pos]*routeRegistration{}
		}
		r.registeredRoutes[c.call.Pos()] = &routeRegistration{ids: ids, context: rc, namePrefix: namePrefix}
		for _, id := range ids {
			if anyMethod {
				a.nodes[id].Data["acceptsAnyMethod"] = true
			}
			if !known {
				a.nodes[id].Data["unresolved"] = true
			}
			if len(args) > handlerIndex {
				switch c.name {
				case "Redirect", "PermanentRedirect":
					dest, _ := a.stringValue(r.file, args[handlerIndex], env)
					a.nodes[id].Data["redirect"] = dest
				case "View", "Inertia":
					r.viewEdge(id, args[handlerIndex], env, c.name == "Inertia")
				default:
					r.callback(id, args[handlerIndex], env, "route-to-action")
				}
			}
		}
		return true
	}
	return false
}
func routeMethod(name string) bool {
	switch name {
	case "Get", "Post", "Put", "Patch", "Delete", "Options", "Any", "Match", "Handle", "Redirect", "PermanentRedirect", "View", "Inertia", "Fallback", "Resource", "APIResource", "Singleton":
		return true
	}
	return false
}
func (r *runner) addRoute(uri string, methods []string, rc routeContext, n ast.Node) string {
	a := r.a
	id := "route::" + strings.Join(methods, "|") + "::" + uri
	if rc.domain != "" {
		id += "::" + rc.domain
	}
	if old := a.nodes[id]; old != nil {
		a.diag("duplicate-route", r.file.rel, a.line(n), "Duplicate source declaration: "+strings.Join(methods, "|")+" "+uri)
		id += "::" + digest(r.file.rel+fmt.Sprint(a.line(n)))
	}
	data := a.sourceData(r.file, n, id)
	data["uri"] = uri
	data["method"] = strings.Join(methods, "|")
	data["httpMethods"] = methods
	data["methods"] = methods
	data["name"] = rc.name
	data["domain"] = rc.domain
	data["middleware"] = effectiveRouteMiddleware(rc)
	data["conditional"] = rc.conditional
	if rc.unresolved {
		data["unresolved"] = true
	}
	data["security"] = mapData("riskLevel", "none", "issues", []any{}, "scope", "declared controls only")
	a.addNode(id, "route", methods[0]+" "+uri, data)
	for _, mw := range effectiveRouteMiddleware(rc) {
		mid := "middleware::" + mw
		a.addNode(mid, "middleware", mw, mapData("fqcn", mw, "sourceLanguage", "go"))
		a.edge(id, mid, "middleware", "route-to-middleware")
	}
	return id
}
func (r *runner) httpMethods(args []ast.Expr, env *scope) []string {
	if len(args) == 0 {
		return nil
	}
	value := args[0]
	for depth := 0; depth < 12; depth++ {
		id, ok := value.(*ast.Ident)
		if !ok {
			break
		}
		if id.Name == "nil" {
			return []string{"ANY"}
		}
		binding, ok := env.get(id.Name)
		if !ok || binding.expr == nil || binding.uncertain || binding.expr == value {
			return nil
		}
		value = binding.expr
	}
	lit, ok := value.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	if len(lit.Elts) == 0 {
		return []string{"ANY"}
	}
	out := []string{}
	for _, expression := range lit.Elts {
		method, known := r.a.stringValue(r.file, expression, env)
		if !known {
			if sel, ok := expression.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && r.file.imports[id.Name] == "net/http" {
					switch sel.Sel.Name {
					case "MethodGet", "MethodHead", "MethodPost", "MethodPut", "MethodPatch", "MethodDelete", "MethodConnect", "MethodOptions", "MethodTrace":
						method = strings.TrimPrefix(sel.Sel.Name, "Method")
						known = true
					}
				}
			}
		}
		if !known || method == "" {
			return nil
		}
		out = append(out, strings.ToUpper(method))
	}
	return out
}
func (r *runner) resource(c chainCall, rc routeContext, suffix []chainCall, env *scope) {
	if len(c.call.Args) < 2 {
		return
	}
	name, known := r.a.stringValue(r.file, c.call.Args[0], env)
	if !known {
		r.a.diag("dynamic-resource", r.file.rel, r.a.line(c.call), "Computed resource name")
		return
	}
	lit, ok := c.call.Args[1].(*ast.CompositeLit)
	if !ok {
		r.a.diag("dynamic-resource", r.file.rel, r.a.line(c.call), "Resource handler mapping is not a literal")
		return
	}
	handlers := map[string]ast.Expr{}
	for _, e := range lit.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if k, ok := kv.Key.(*ast.Ident); ok {
				handlers[k.Name] = kv.Value
			}
		}
	}
	only, except := map[string]bool{}, map[string]bool{}
	for _, s := range suffix {
		if s.name == "Only" || s.name == "Except" {
			for _, arg := range s.call.Args {
				if v, ok := r.a.stringValue(r.file, arg, env); ok {
					if s.name == "Only" {
						only[strings.ToLower(v)] = true
					} else {
						except[strings.ToLower(v)] = true
					}
				}
			}
		}
	}
	parameter := str.Singular(strings.Trim(name, "/"))
	parameter = strings.ReplaceAll(parameter, "/", "_")
	parameter = strings.ReplaceAll(parameter, "-", "_")
	if value, ok := handlers["Parameter"]; ok {
		if p, known := r.a.stringValue(r.file, value, env); known && p != "" {
			parameter = p
		}
	}
	base := joinRoute(rc.prefix, name)
	type action struct{ name, verb, path string }
	actions := []action{{"Index", "GET", base}, {"Create", "GET", base + "/create"}, {"Store", "POST", base}, {"Show", "GET", base + "/{" + parameter + "}"}, {"Edit", "GET", base + "/{" + parameter + "}/edit"}, {"Update", "PUT", base + "/{" + parameter + "}"}, {"Destroy", "DELETE", base + "/{" + parameter + "}"}}
	for _, act := range actions {
		fn := handlers[act.name]
		if fn == nil || exprText(fn) == "nil" || except[strings.ToLower(act.name)] || (len(only) > 0 && !only[strings.ToLower(act.name)]) {
			continue
		}
		if c.name == "APIResource" && (act.name == "Create" || act.name == "Edit") {
			continue
		}
		if c.name == "Singleton" {
			if act.name == "Index" {
				continue
			}
			act.path = strings.ReplaceAll(act.path, "/{"+parameter+"}", "")
		}
		methods := []string{act.verb}
		if act.verb == "GET" {
			methods = append(methods, "HEAD")
		}
		if act.name == "Update" {
			methods = append(methods, "PATCH")
		}
		local := rc
		local.name += strings.ReplaceAll(strings.Trim(name, "/"), "/", ".") + "." + strings.ToLower(act.name)
		for _, id := range r.addRoutes(act.path, methods, local, c.call) {
			r.callback(id, fn, env, "route-to-action")
		}
	}
}

// expandRouter evaluates a named registration body with its actual prefix and
// middleware context. Definition-only helper scans must not invent root routes.
func (r *runner) expandRouter(s *symbol, rc routeContext) bool {
	if r.routeStack != nil && r.routeStack[s.name] {
		r.a.diag("recursive-route-helper", s.file.rel, r.a.line(s.fn), "Recursive route registration requires runtime evaluation")
		return false
	}
	env := r.a.functionScope(s)
	found := false
	for key, b := range env.vars {
		if b.typ == "go.laravel.com/routing.Router" {
			copy := rc
			b.router = &copy
			env.vars[key] = b
			found = true
		}
	}
	if !found {
		return false
	}
	stack := map[string]bool{}
	for k, v := range r.routeStack {
		stack[k] = v
	}
	stack[s.name] = true
	child := &runner{a: r.a, file: s.file, id: s.id, seen: map[token.Pos]bool{}, seenRoutes: map[token.Pos]bool{}, routeStack: stack, complexity: 1, flow: []any{}, conditional: r.conditional}
	child.block(s.fn.Body, env)
	r.a.edge(r.id, s.id, "registers", "calls")
	return true
}

func (r *runner) addRoutes(uri string, methods []string, rc routeContext, n ast.Node) []string {
	if uri == "/_laravel-brain" || strings.HasPrefix(uri, "/_laravel-brain/") {
		return nil
	}
	ids := []string{}
	seen := map[string]bool{}
	hasGet := false
	for _, method := range methods {
		hasGet = hasGet || strings.EqualFold(method, "GET")
	}
	for _, method := range methods {
		method = strings.ToUpper(method)
		if method == "HEAD" && hasGet || seen[method] {
			continue
		}
		seen[method] = true
		id := r.addRoute(uri, []string{method}, rc, n)
		r.a.nodes[id].Data["implicitHead"] = method == "GET"
		ids = append(ids, id)
	}
	return ids
}
