package scanner

import (
	"go/ast"
	"net/url"
	"strings"
)

func (r *runner) effects(call *ast.CallExpr, pkg, method string, chain []chainCall, env *scope) {
	a := r.a
	r.consumeDatabaseIterator(call.Fun, env)
	if pkg == "go.laravel.com/rate" && method == "Attempt" {
		if n := a.nodes[r.id]; n != nil {
			n.Data["rateLimited"] = true
		}
	}
	if sel, ok := baseType(call.Fun).(*ast.SelectorExpr); ok && a.exprType(r.file, sel.X, env) == "go.laravel.com/web.Request" {
		switch sel.Sel.Name {
		case "Bind", "BindInto", "JSON", "JSONInto":
			r.issue("UNVALIDATED_INPUT", "medium", "Request body is decoded without validation at this call; inspect subsequent validation", call)
		}
	}
	if pkg == "go.laravel.com/model" || pkg == "go.laravel.com/db" || pkg == "database/sql" || pkg == "go.laravel.com/schema" {
		r.query(call, pkg, method, chain, env)
	}
	if pkg == "go.laravel.com/cache" && !a.opts.DisableCacheOperations {
		r.cache(call, method, chain, env)
	}
	if !a.opts.DisableHTTPCalls {
		state := httpBuilder{}
		if sel, ok := baseType(call.Fun).(*ast.SelectorExpr); ok {
			state = r.requestBuilder(sel.X, env, call.Pos())
		}
		if pkg == "go.laravel.com/httpclient" || pkg == "net/http" || state.known {
			r.http(call, pkg, method, chain, env, state)
		}
	}
	if (pkg == "go.laravel.com/inertia" && method == "Render") || (pkg == "go.laravel.com/web" && method == "View") || (pkg == "go.laravel.com/view" && method == "Render") {
		idx := 0
		if pkg == "go.laravel.com/view" {
			idx = 1
		}
		if len(call.Args) > idx {
			r.viewEdge(r.id, call.Args[idx], env, pkg == "go.laravel.com/inertia")
		}
	}
	r.authorization(call, pkg, method, env)
	if pkg == "go.laravel.com/validation" {
		if method == "Validate" || method == "Bind" || method == "Form" || method == "JSON" {
			r.appendData("validation", mapData("method", method, "line", a.line(call), "expression", exprText(call)))
		}
	}
	r.delivery(call, pkg, method, env)
	if pkg == "os/exec" && (method == "Command" || method == "CommandContext") {
		idx := 0
		if method == "CommandContext" {
			idx = 1
		}
		if len(call.Args) > idx {
			if _, known := a.stringValue(r.file, call.Args[idx], env); !known {
				r.issue("dynamic-command", "high", "Command executable is computed; verify untrusted input cannot choose it", call)
			}
		}
	}
}
func (r *runner) cache(call *ast.CallExpr, method string, chain []chainCall, env *scope) {
	kind := ""
	switch method {
	case "Get", "Has", "Many", "Remember", "Flexible":
		kind = "read"
	case "Put", "PutMany", "Add", "CompareAndSwap", "Touch", "Increment", "IncrementOrAdd":
		kind = "write"
	case "Pull", "Forget", "Flush":
		kind = "invalidate"
	case "Lock", "RestoreLock", "ForceReleaseLock":
		kind = "lock"
	}
	if kind == "" {
		return
	}
	idx := 1
	if method == "Lock" || method == "RestoreLock" {
		idx = 0
	}
	key, keyKind := "", "none"
	if len(call.Args) > idx && method != "Flush" && method != "PutMany" {
		if v, ok := r.a.stringValue(r.file, call.Args[idx], env); ok {
			key = v
			keyKind = "literal"
		} else if _, ok := call.Args[idx].(*ast.BinaryExpr); ok {
			key = constructedKey(call.Args[idx])
			keyKind = "constructed"
		} else if formatted, ok := r.formattedCacheKey(call.Args[idx], env); ok {
			key, keyKind = formatted, "constructed"
		} else {
			keyKind = "computed"
		}
	}
	if method == "PutMany" && len(call.Args) > 1 {
		if values, ok := call.Args[1].(*ast.CompositeLit); ok {
			keys := []string{}
			for _, entry := range values.Elts {
				if kv, ok := entry.(*ast.KeyValueExpr); ok {
					if name, known := r.a.stringValue(r.file, kv.Key, env); known {
						keys = append(keys, name)
					} else {
						keys = append(keys, "{"+exprText(kv.Key)+"}")
					}
				}
			}
			key = strings.Join(keys, ", ")
			keyKind = "constructed"
		}
	}
	var ttl any
	ti := -1
	switch method {
	case "Put", "Add", "IncrementOrAdd":
		ti = 3
	case "PutMany", "Remember", "Flexible", "Touch":
		ti = 2
	case "CompareAndSwap":
		ti = 4
	case "Lock":
		ti = 1
	}
	if ti >= 0 && len(call.Args) > ti {
		if n, ok := r.a.nativeNumber(r.file, call.Args[ti], 0); ok {
			ttl = n / 1e9
		}
	}
	store := ""
	for _, c := range chain {
		if c.name == "Use" && len(c.call.Args) > 0 {
			store, _ = r.a.stringValue(r.file, c.call.Args[0], env)
		}
	}
	r.appendData("cacheOps", mapData("kind", kind, "method", method, "key", key, "keyKind", keyKind, "store", store, "tags", []string{}, "ttl", ttl, "line", r.a.line(call), "startOffset", r.a.fset.Position(call.Pos()).Offset, "endOffset", r.a.fset.Position(call.End()).Offset))
}
func (r *runner) http(call *ast.CallExpr, pkg, method string, chain []chainCall, env *scope, state httpBuilder) {
	if !isHTTPMethod(method) {
		return
	}
	if !state.known {
		state = httpBuilder{known: true, client: "laravel"}
		if pkg == "net/http" {
			state.client = "stream"
		}
		for _, c := range chain {
			r.a.applyHTTPOption(&state, r.file, c.name, c.call.Args, env)
		}
	}
	idx := 0
	if state.client == "laravel" {
		idx = 1
	}
	verb := strings.ToUpper(strings.TrimSuffix(method, "JSON"))
	var urlExpr ast.Expr
	urlFile, urlEnv := r.file, env
	if method == "Send" || method == "Stream" || method == "Events" {
		if len(call.Args) > idx {
			verb, _ = r.a.stringValue(r.file, call.Args[idx], env)
			verb = strings.ToUpper(verb)
		}
		idx++
	}
	if len(call.Args) > idx {
		urlExpr = call.Args[idx]
	}
	if method == "Do" {
		verb = ""
		urlExpr = nil
		if len(call.Args) > 0 {
			verb, urlExpr, urlFile, urlEnv = r.a.httpRequest(r.file, call.Args[0], env, 0)
			if request, ok := call.Args[0].(*ast.Ident); ok {
				_, methodChanged := r.priorFieldAssignment(request.Name+".Method", call.Pos())
				_, urlChanged := r.priorFieldAssignment(request.Name+".URL", call.Pos())
				if methodChanged {
					verb = ""
				}
				if urlChanged {
					urlExpr = nil
				}
			}
		}
	}
	raw, source, configKey := "", "dynamic", ""
	if urlExpr != nil {
		raw, source, configKey = r.a.httpURL(urlFile, urlExpr, urlEnv, 0)
	}
	if state.baseKind == "config" {
		source = "config"
		configKey = state.configKey
	} else if raw != "" && state.base != "" {
		raw = joinHTTPURL(state.base, raw)
		if state.baseKind == "constructed" {
			source = "constructed"
		}
	}
	host := ""
	if u, err := url.Parse(raw); err == nil {
		host = u.Hostname()
	}
	r.appendData("httpCalls", mapData("client", state.client, "method", verb, "url", raw, "host", host, "urlSource", source, "configKey", configKey, "timeout", state.timeout, "retryTimes", state.retry, "retrySleep", state.sleep, "async", r.asynchronousHTTP(call), "line", r.a.line(call), "startOffset", r.a.fset.Position(call.Pos()).Offset, "endOffset", r.a.fset.Position(call.End()).Offset))
	if urlExpr != nil && r.requestDerived(urlExpr, urlEnv, 0) {
		r.issue("ssrf", "high", "Request-derived URL is passed to an outgoing HTTP request", call)
	}
}
func isHTTPMethod(method string) bool {
	switch method {
	case "Get", "Post", "Put", "Patch", "Delete", "Head", "Options", "Send", "Stream", "Events", "Do", "GetJSON", "PostJSON", "PutJSON", "PatchJSON", "DeleteJSON":
		return true
	}
	return false
}
func constructedKey(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.BinaryExpr:
		return constructedKey(t.X) + constructedKey(t.Y)
	case *ast.BasicLit:
		if value, ok := literalString(t); ok {
			return value
		}
	}
	return "{" + exprText(e) + "}"
}

func (r *runner) issue(code, severity, message string, n ast.Node) {
	node := r.a.nodes[r.id]
	if node == nil {
		return
	}
	security, ok := node.Data["security"].(map[string]any)
	if !ok {
		security = mapData("riskLevel", severity, "issues", []any{})
		node.Data["security"] = security
	}
	issues, _ := security["issues"].([]any)
	security["issues"] = append(issues, mapData("id", digest(r.id+code+exprText(n)), "rule", code, "type", code, "severity", severity, "message", message, "file", r.file.rel, "line", r.a.line(n)))
	if severity == "high" || severity == "critical" {
		security["riskLevel"] = severity
	}
}
func (r *runner) requestDerived(e ast.Expr, env *scope, depth int) bool {
	if depth > 8 {
		return false
	}
	switch t := e.(type) {
	case *ast.Ident:
		if b, ok := env.get(t.Name); ok {
			if b.expr != nil && b.expr != e && r.requestDerived(b.expr, env, depth+1) {
				return true
			}
			for _, alternative := range b.alternatives {
				if alternative != e && r.requestDerived(alternative, env, depth+1) {
					return true
				}
			}
		}
	case *ast.BinaryExpr:
		return r.requestDerived(t.X, env, depth+1) || r.requestDerived(t.Y, env, depth+1)
	case *ast.CallExpr:
		if sel, ok := t.Fun.(*ast.SelectorExpr); ok {
			typ := r.a.exprType(r.file, sel.X, env)
			if typ == "go.laravel.com/web.Request" || typ == "net/http.Request" {
				switch sel.Sel.Name {
				case "Query", "Input", "FormValue", "PathValue", "Header", "Cookie":
					return true
				}
			}
		}
		for _, arg := range t.Args {
			if r.requestDerived(arg, env, depth+1) {
				return true
			}
		}
	}
	return false
}

// formattedCacheKey preserves named placeholders only for simple fmt.Sprintf
// verbs. Width/index/star directives remain computed rather than guessed.
func (r *runner) formattedCacheKey(e ast.Expr, env *scope) (string, bool) {
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) < 2 {
		return "", false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Sprintf" {
		return "", false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || r.file.imports[id.Name] != "fmt" {
		return "", false
	}
	if _, shadow := env.get(id.Name); shadow {
		return "", false
	}
	format, ok := r.a.stringValue(r.file, call.Args[0], env)
	if !ok {
		return "", false
	}
	var out strings.Builder
	arg := 1
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			out.WriteByte(format[i])
			continue
		}
		i++
		if i >= len(format) {
			return "", false
		}
		if format[i] == '%' {
			out.WriteByte('%')
			continue
		}
		if !strings.ContainsRune("svdqxf", rune(format[i])) || arg >= len(call.Args) {
			return "", false
		}
		out.WriteString("{" + exprText(call.Args[arg]) + "}")
		arg++
	}
	return out.String(), arg == len(call.Args)
}
