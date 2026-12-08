package scanner

import (
	"go/ast"
	"go/token"
	"reflect"
	"strings"
)

// httpBuilder records only settings proven by typed source declarations. It is
// copied along immutable Laravel client chains; unrelated same-named methods do
// not become request factories.
type httpBuilder struct {
	known                     bool
	client                    string
	base, baseKind, configKey string
	timeout, retry, sleep     any
}

func (a *analyzer) httpBuilder(f *sourceFile, e ast.Expr, env *scope, seen map[string]bool, depth int) httpBuilder {
	if e == nil || depth > 12 {
		return httpBuilder{}
	}
	e = unwrap(e)
	switch value := e.(type) {
	case *ast.Ident:
		if b, ok := env.get(value.Name); ok {
			if b.expr != nil && b.expr != e {
				return a.httpBuilder(firstFile(b.file, f), b.expr, b.evaluationScope(env), seen, depth+1)
			}
			return typedHTTPBuilder(b.typ)
		}
		if b, ok := a.globals[f.pkg+"."+value.Name]; ok && b.expr != nil {
			return a.httpBuilder(firstFile(b.file, f), b.expr, newScope(nil), seen, depth+1)
		}
	case *ast.UnaryExpr:
		return a.httpBuilder(f, value.X, env, seen, depth+1)
	case *ast.CompositeLit:
		state := typedHTTPBuilder(a.typeName(f, value.Type))
		if state.known && state.client == "stream" {
			for _, entry := range value.Elts {
				if kv, ok := entry.(*ast.KeyValueExpr); ok && exprText(kv.Key) == "Timeout" {
					if number, ok := a.nativeNumber(f, kv.Value, 0); ok {
						state.timeout = number / 1e9
					}
				}
			}
		}
		return state
	case *ast.SelectorExpr:
		if id, ok := value.X.(*ast.Ident); ok && value.Sel.Name == "DefaultClient" && f.imports[id.Name] == "net/http" {
			if _, shadow := env.get(id.Name); !shadow {
				return typedHTTPBuilder("net/http.Client")
			}
		}
		return typedHTTPBuilder(a.exprType(f, value, env))
	case *ast.CallExpr:
		if sel, ok := baseType(value.Fun).(*ast.SelectorExpr); ok {
			state := httpBuilder{}
			if id, ok := sel.X.(*ast.Ident); ok {
				if _, shadow := env.get(id.Name); !shadow && f.imports[id.Name] == "go.laravel.com/httpclient" {
					state = httpBuilder{known: true, client: "laravel"}
				}
			}
			if !state.known {
				state = a.httpBuilder(f, sel.X, env, seen, depth+1)
			}
			if state.known && httpOption(sel.Sel.Name) {
				a.applyHTTPOption(&state, f, sel.Sel.Name, value.Args, env)
				return state
			}
		}
		if state := a.httpInterfaceReturn(f, value, env); state.known {
			return state
		}
		name := a.resolve(f, value.Fun, env)
		fn := a.symbols[name]
		if fn != nil && fn.fn != nil && len(fn.results) > 0 {
			declared := typedHTTPBuilder(fn.results[0])
			if !declared.known {
				return httpBuilder{}
			}
			if seen[name] {
				return declared
			}
			nextSeen := map[string]bool{}
			for k, v := range seen {
				nextSeen[k] = v
			}
			nextSeen[name] = true
			local := a.functionScope(fn)
			arg := 0
			if fn.fn.Type.Params != nil {
				for _, field := range fn.fn.Type.Params.List {
					for _, param := range field.Names {
						if arg < len(value.Args) {
							expression, sourceFile, argumentEnv := httpArgument(f, value.Args[arg], env)
							local.vars[param.Name] = binding{expr: expression, file: sourceFile, valueEnv: captureExpressionScope(expression, argumentEnv), typ: a.exprType(f, value.Args[arg], env)}
						}
						arg++
					}
				}
			}
			states := []httpBuilder{}
			if fn.fn.Body != nil {
				a.httpReturns(fn.file, fn.fn.Body, local, nextSeen, depth+1, &states)
			}
			if len(states) == 0 {
				return declared
			}
			first := states[0]
			for _, candidate := range states[1:] {
				if !reflect.DeepEqual(candidate, first) {
					return declared
				}
			}
			if first.known {
				return first
			}
			return declared
		}
	}
	return typedHTTPBuilder(a.exprType(f, e, env))
}
func firstFile(file, fallback *sourceFile) *sourceFile {
	if file != nil {
		return file
	}
	return fallback
}
func typedHTTPBuilder(typ string) httpBuilder {
	switch typ {
	case "go.laravel.com/httpclient.Client":
		return httpBuilder{known: true, client: "laravel"}
	case "net/http.Client":
		return httpBuilder{known: true, client: "stream"}
	}
	return httpBuilder{}
}
func httpOption(method string) bool {
	switch method {
	case "New", "BaseURL", "Header", "Headers", "Accept", "AcceptJSON", "Token", "BasicAuth", "UserAgent", "Query", "QueryParam", "URLParameters", "JSON", "Form", "Body", "BodyFile", "Attach", "Timeout", "TotalTimeout", "ConnectTimeout", "Transport", "CheckRedirect", "Retry", "RetryWhen", "EnsureSuccessful", "BeforeSending", "AfterResponse":
		return true
	}
	return false
}
func (a *analyzer) applyHTTPOption(state *httpBuilder, f *sourceFile, method string, args []ast.Expr, env *scope) {
	if len(args) == 0 {
		return
	}
	switch method {
	case "BaseURL":
		state.base, state.baseKind, state.configKey = a.httpURL(f, args[0], env, 0)
	case "Timeout":
		state.timeout = nil
		if n, ok := a.nativeNumber(f, args[0], 0); ok {
			state.timeout = n / 1e9
		}
	case "Retry":
		state.retry = nil
		state.sleep = nil
		if n, ok := a.nativeNumber(f, args[0], 0); ok {
			state.retry = n
		}
		if len(args) > 1 {
			if n, ok := a.nativeNumber(f, args[1], 0); ok {
				state.sleep = n / 1e6
			}
		}
	}
}
func (a *analyzer) httpReturns(f *sourceFile, block *ast.BlockStmt, env *scope, seen map[string]bool, depth int, out *[]httpBuilder) {
	if block == nil || depth > 16 {
		return
	}
	local := newScope(env)
	for _, statement := range block.List {
		switch s := statement.(type) {
		case *ast.AssignStmt:
			before := cloneScope(local)
			for i, lhs := range s.Lhs {
				if name, ok := lhs.(*ast.Ident); ok && i < len(s.Rhs) {
					rhs := s.Rhs[i]
					local.vars[name.Name] = binding{expr: rhs, file: f, valueEnv: captureExpressionScope(rhs, before), typ: a.exprType(f, rhs, before)}
				}
			}
		case *ast.ReturnStmt:
			if len(s.Results) > 0 {
				*out = append(*out, a.httpBuilder(f, s.Results[0], local, seen, depth+1))
			}
		case *ast.IfStmt:
			// Writes in conditional scopes may affect a later return; their
			// runtime branch is unknown, so do not publish a single policy.
			if httpBranchWrites(s) {
				*out = append(*out, httpBuilder{})
			}
			a.httpReturns(f, s.Body, local, seen, depth+1, out)
			switch other := s.Else.(type) {
			case *ast.BlockStmt:
				a.httpReturns(f, other, local, seen, depth+1, out)
			case *ast.IfStmt:
				a.httpReturns(f, &ast.BlockStmt{List: []ast.Stmt{other}}, local, seen, depth+1, out)
			}
		case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			*out = append(*out, httpBuilder{})
		case *ast.BlockStmt:
			a.httpReturns(f, s, local, seen, depth+1, out)
		}
	}
}
func (a *analyzer) httpURL(f *sourceFile, e ast.Expr, env *scope, depth int) (string, string, string) {
	if depth > 10 {
		return "", "dynamic", ""
	}
	if text, ok := a.stringValue(f, e, env); ok {
		return text, "literal", ""
	}
	switch value := unwrap(e).(type) {
	case *ast.BinaryExpr:
		left, lk, _ := a.httpURL(f, value.X, env, depth+1)
		right, rk, _ := a.httpURL(f, value.Y, env, depth+1)
		if lk == "dynamic" {
			left = "…"
		}
		if rk == "dynamic" {
			right = "…"
		}
		return left + right, "constructed", ""
	case *ast.Ident:
		if b, ok := env.get(value.Name); ok && b.expr != nil && b.expr != e {
			return a.httpURL(firstFile(b.file, f), b.expr, b.evaluationScope(env), depth+1)
		}
	case *ast.CallExpr:
		if sel, ok := value.Fun.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && f.imports[id.Name] == "os" && (sel.Sel.Name == "Getenv" || sel.Sel.Name == "LookupEnv") && len(value.Args) > 0 {
				key, _ := a.stringValue(f, value.Args[0], env)
				return "", "config", key
			}
			if a.exprType(f, sel.X, env) == "go.laravel.com/config.Env" && (sel.Sel.Name == "String" || sel.Sel.Name == "Require") && len(value.Args) > 0 {
				key, _ := a.stringValue(f, value.Args[0], env)
				return "", "config", key
			}
			if id, ok := sel.X.(*ast.Ident); ok && f.imports[id.Name] == "fmt" && sel.Sel.Name == "Sprintf" && len(value.Args) > 0 {
				format, ok := a.stringValue(f, value.Args[0], env)
				if ok {
					return formatURL(format), "constructed", ""
				}
			}
		}
	}
	return "", "dynamic", ""
}
func formatURL(format string) string {
	var out strings.Builder
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			out.WriteByte(format[i])
			continue
		}
		if i+1 < len(format) && format[i+1] == '%' {
			out.WriteByte('%')
			i++
			continue
		}
		out.WriteString("…")
		for i++; i < len(format); i++ {
			c := format[i]
			if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
				break
			}
		}
	}
	return out.String()
}
func joinHTTPURL(base, raw string) string {
	if base == "" || strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	basePath, baseQuery, _ := strings.Cut(base, "?")
	rawPath, query, _ := strings.Cut(raw, "?")
	joined := strings.TrimRight(basePath, "/") + "/" + strings.TrimLeft(rawPath, "/")
	if query := strings.Trim(baseQuery+"&"+query, "&"); query != "" {
		joined += "?" + query
	}
	return joined
}

func (a *analyzer) httpRequest(f *sourceFile, e ast.Expr, env *scope, depth int) (string, ast.Expr, *sourceFile, *scope) {
	if depth > 10 {
		return "", nil, f, env
	}
	if id, ok := e.(*ast.Ident); ok {
		if b, ok := env.get(id.Name); ok && b.expr != nil && b.expr != e {
			return a.httpRequest(firstFile(b.file, f), b.expr, b.evaluationScope(env), depth+1)
		}
	}
	if call, ok := e.(*ast.CallExpr); ok {
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && f.imports[id.Name] == "net/http" {
				idx := 0
				if sel.Sel.Name == "NewRequestWithContext" {
					idx = 1
				} else if sel.Sel.Name != "NewRequest" {
					return "", nil, f, env
				}
				if len(call.Args) > idx+1 {
					method, _ := a.stringValue(f, call.Args[idx], env)
					return method, call.Args[idx+1], f, env
				}
			}
		}
	}
	return "", nil, f, env
}

func (a *analyzer) httpInterfaceReturn(f *sourceFile, call *ast.CallExpr, env *scope) httpBuilder {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return httpBuilder{}
	}
	typ := a.exprType(f, sel.X, env)
	symbol := a.symbols[typ]
	if symbol == nil || symbol.typ == nil {
		return httpBuilder{}
	}
	iface, ok := symbol.typ.Type.(*ast.InterfaceType)
	if !ok {
		return httpBuilder{}
	}
	for _, field := range iface.Methods.List {
		if len(field.Names) == 0 || field.Names[0].Name != sel.Sel.Name {
			continue
		}
		fn, ok := field.Type.(*ast.FuncType)
		if ok && fn.Results != nil && len(fn.Results.List) > 0 {
			return typedHTTPBuilder(a.typeName(symbol.file, fn.Results.List[0].Type))
		}
	}
	return httpBuilder{}
}

func httpArgument(f *sourceFile, e ast.Expr, env *scope) (ast.Expr, *sourceFile, *scope) {
	for depth := 0; depth < 12; depth++ {
		id, ok := e.(*ast.Ident)
		if !ok {
			break
		}
		b, ok := env.get(id.Name)
		if !ok || b.expr == nil || b.expr == e {
			break
		}
		e = b.expr
		env = b.evaluationScope(env)
		f = firstFile(b.file, f)
	}
	return e, f, env
}

// httpBranchWrites detects assignments in conditionally executed scopes without
// interpreting them as an unconditional factory configuration.
func httpBranchWrites(n ast.Node) bool {
	writes := false
	ast.Inspect(n, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}
		if _, ok := node.(*ast.AssignStmt); ok {
			writes = true
		}
		return true
	})
	return writes
}
func (r *runner) priorFieldAssignment(field string, before token.Pos) (ast.Expr, bool) {
	var latest token.Pos
	var expression ast.Expr
	for _, symbol := range r.a.symbols {
		if symbol.id != r.id || symbol.fn == nil || symbol.fn.Body == nil {
			continue
		}
		for _, statement := range symbol.fn.Body.List {
			direct, _ := statement.(*ast.AssignStmt)
			ast.Inspect(statement, func(node ast.Node) bool {
				if _, ok := node.(*ast.FuncLit); ok {
					return false
				}
				assignment, ok := node.(*ast.AssignStmt)
				if !ok || assignment.Pos() >= before {
					return true
				}
				for i, lhs := range assignment.Lhs {
					if i < len(assignment.Rhs) && exprText(lhs) == field && assignment.Pos() > latest {
						latest = assignment.Pos()
						expression = nil
						if assignment == direct {
							expression = assignment.Rhs[i]
						}
					}
				}
				return true
			})
		}
	}
	return expression, latest.IsValid()
}
func (r *runner) requestBuilder(receiver ast.Expr, env *scope, before token.Pos) httpBuilder {
	if selector, ok := receiver.(*ast.SelectorExpr); ok {
		if expression, written := r.priorFieldAssignment(exprText(selector), before); written {
			if expression == nil {
				return typedHTTPBuilder(r.a.exprType(r.file, receiver, env))
			}
			if captured, ok := r.httpFieldValues[expression]; ok && captured.known {
				return captured
			}
			return typedHTTPBuilder(r.a.exprType(r.file, receiver, env))
		}
	}
	return r.a.httpBuilder(r.file, receiver, env, map[string]bool{}, 0)
}
func (r *runner) asynchronousHTTP(call *ast.CallExpr) bool {
	async := false
	ast.Inspect(r.file.tree, func(node ast.Node) bool {
		statement, ok := node.(*ast.GoStmt)
		if !ok {
			return true
		}
		if statement.Call == call {
			async = true
		}
		if closure, ok := statement.Call.Fun.(*ast.FuncLit); ok && call.Pos() >= closure.Body.Pos() && call.End() <= closure.Body.End() {
			async = true
		}
		return true
	})
	return async
}
