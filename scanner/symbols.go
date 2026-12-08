package scanner

import (
	"bytes"
	"go.laravel.com/str"
	"go/ast"
	"go/format"
	"go/token"
	"path"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

type binding struct {
	global, constant bool
	stringKnown      bool
	stringValue      string
	typ, symbol      string
	candidates       []string
	types            []string
	alternatives     []ast.Expr
	uncertain        bool
	expr             ast.Expr
	valueEnv         *scope
	typeExpr         ast.Expr
	instance         *typeInstance
	file             *sourceFile
	router           *routeContext
	registered       *routeRegistration
}
type scope struct {
	parent *scope
	vars   map[string]binding
}

// Constructor expressions retain the values of the locals they read. Later
// reassignment must not rewrite an already constructed client, request or key.
func captureExpressionScope(expression ast.Expr, env *scope) *scope {
	captured := newScope(nil)
	ast.Inspect(expression, func(node ast.Node) bool {
		if _, closure := node.(*ast.FuncLit); closure {
			return false
		}
		if name, ok := node.(*ast.Ident); ok {
			if value, exists := env.get(name.Name); exists {
				captured.vars[name.Name] = value
			}
		}
		return true
	})
	return captured
}
func (b binding) evaluationScope(fallback *scope) *scope {
	if b.valueEnv != nil {
		return b.valueEnv
	}
	return fallback
}

func newScope(parent *scope) *scope { return &scope{parent: parent, vars: map[string]binding{}} }
func (s *scope) get(name string) (binding, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if v, ok := cur.vars[name]; ok {
			return v, true
		}
	}
	return binding{}, false
}
func (s *scope) set(name string, b binding, define bool) {
	if !define {
		for cur := s; cur != nil; cur = cur.parent {
			if _, ok := cur.vars[name]; ok {
				cur.vars[name] = b
				return
			}
		}
	}
	s.vars[name] = b
}
func exprText(e ast.Node) string {
	if e == nil {
		return ""
	}
	var b bytes.Buffer
	_ = format.Node(&b, token.NewFileSet(), e)
	return b.String()
}
func unwrap(e ast.Expr) ast.Expr {
	for {
		switch t := e.(type) {
		case *ast.ParenExpr:
			e = t.X
		case *ast.StarExpr:
			e = t.X
		case *ast.UnaryExpr:
			e = t.X
		default:
			return e
		}
	}
}
func baseType(e ast.Expr) ast.Expr {
	for {
		switch t := e.(type) {
		case *ast.StarExpr:
			e = t.X
		case *ast.ArrayType:
			e = t.Elt
		case *ast.IndexExpr:
			e = t.X
		case *ast.IndexListExpr:
			e = t.X
		case *ast.ParenExpr:
			e = t.X
		default:
			return e
		}
	}
}
func genericArgs(e ast.Expr) []ast.Expr {
	switch t := e.(type) {
	case *ast.IndexExpr:
		return []ast.Expr{t.Index}
	case *ast.IndexListExpr:
		return t.Indices
	}
	return nil
}
func (a *analyzer) typeName(f *sourceFile, e ast.Expr) string {
	switch t := baseType(e).(type) {
	case *ast.Ident:
		if t.Obj != nil {
			if declaration, ok := t.Obj.Decl.(*ast.TypeSpec); ok {
				if name := a.typeDeclarations[declaration]; name != "" {
					return name
				}
			}
		}
		if isBuiltin(t.Name) {
			return t.Name
		}
		return f.pkg + "." + t.Name
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok {
			if pkg := f.imports[x.Name]; pkg != "" {
				return pkg + "." + t.Sel.Name
			}
		}
	}
	return ""
}
func isBuiltin(s string) bool {
	switch s {
	case "bool", "string", "byte", "rune", "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "float32", "float64", "complex64", "complex128", "error", "any":
		return true
	}
	return false
}
func (a *analyzer) inventory() {
	a.inventoryTypeDeclarations()
	for _, f := range a.files {
		for _, d := range f.tree.Decls {
			switch d := d.(type) {
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					switch sp := sp.(type) {
					case *ast.ValueSpec:
						for i, n := range sp.Names {
							key := f.pkg + "." + n.Name
							b := binding{file: f, typ: a.typeName(f, sp.Type), typeExpr: sp.Type, global: true, constant: d.Tok == token.CONST}
							if i < len(sp.Values) {
								b.expr = sp.Values[i]
								if val, ok := literalString(b.expr); ok && b.constant {
									a.constants[key] = val
								}
							}
							a.globals[key] = b
						}
					}
				}
			case *ast.FuncDecl:
				name := f.pkg + "." + d.Name.Name
				owner := ""
				if d.Name.Name == "init" && d.Recv == nil {
					name += "@" + f.rel + ":" + strconv.Itoa(a.line(d))
				}
				if d.Recv != nil && len(d.Recv.List) > 0 {
					owner = a.typeName(f, d.Recv.List[0].Type)
					name = owner + "." + d.Name.Name
				}
				kind := "service"
				if strings.Contains("/"+f.rel, "/handlers/") {
					kind = "action"
				}
				if strings.Contains("/"+f.rel, "/listeners/") {
					kind = "listener"
				}
				sym := &symbol{name: name, id: "fn::" + name, kind: kind, file: f, decl: d, fn: d, owner: owner}
				if d.Type.Results != nil {
					for _, r := range d.Type.Results.List {
						count := len(r.Names)
						if count == 0 {
							count = 1
						}
						for i := 0; i < count; i++ {
							sym.results = append(sym.results, a.typeName(f, r.Type))
						}
					}
				}
				a.symbols[name] = sym
			}
		}
	}
	a.inferGlobals()
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		data := a.sourceData(s.file, s.decl, s.name)
		if s.fn != nil {
			data["method"] = s.fn.Name.Name
			data["visibility"] = "private"
			if ast.IsExported(s.fn.Name.Name) {
				data["visibility"] = "public"
			}
			data["dbQueries"] = []any{}
			data["cacheOps"] = []any{}
			data["httpCalls"] = []any{}
			data["flowSteps"] = []any{}
			data["metrics"] = map[string]any{"lineCount": a.endLine(s.fn) - a.line(s.fn) + 1, "cyclomaticComplexity": 1, "statementCount": 0, "paramCount": fieldCount(s.fn.Type.Params)}
			data["fatMethod"] = a.endLine(s.fn)-a.line(s.fn)+1 > 50
			if s.kind == "listener" {
				data["queued"] = false
				data["deferred"] = false
			}
		} else {
			data["methods"] = []any{}
			data["properties"] = []string{}
		}
		label := path.Base(strings.ReplaceAll(s.name, ".", "/"))
		if s.typ != nil {
			label = s.typ.Name.Name
		}
		a.addNode(s.id, s.kind, label, data)
	}
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.owner != "" {
			if owner := a.symbols[s.owner]; owner != nil {
				a.edge(owner.id, s.id, s.fn.Name.Name, "declares")
				n := a.nodes[owner.id]
				n.Data["methods"] = append(n.Data["methods"].([]any), map[string]any{"name": s.fn.Name.Name, "visibility": a.nodes[s.id].Data["visibility"], "line": a.line(s.fn), "startLine": a.line(s.fn), "endLine": a.endLine(s.fn), "id": s.id})
			}
		}
	}
}
func fieldCount(fl *ast.FieldList) int {
	if fl == nil {
		return 0
	}
	n := 0
	for _, f := range fl.List {
		if len(f.Names) == 0 {
			n++
		} else {
			n += len(f.Names)
		}
	}
	return n
}
func (a *analyzer) typeKind(rel string) string {
	parts := strings.Split(rel, "/")
	dirs := map[string]bool{}
	for _, p := range parts[:len(parts)-1] {
		dirs[p] = true
	}
	for _, category := range []struct{ dir, kind string }{{"models", "model"}, {"jobs", "job"}, {"events", "event"}, {"listeners", "listener"}, {"commands", "command"}, {"mails", "mail"}, {"mail", "mail"}, {"notifications", "notification"}, {"middleware", "middleware"}, {"requests", "validation_request"}, {"validation", "validation_request"}, {"resources", "resource"}, {"providers", "service_provider"}} {
		if dirs[category.dir] {
			if category.kind == "service_provider" && a.opts.DisableServiceProviders {
				return "service"
			}
			return category.kind
		}
	}
	if a.opts.DisableActions {
		return "service"
	}
	if a.opts.ActionDirectories == nil {
		if dirs["actions"] {
			return "action_class"
		}
	} else {
		dir := path.Dir(rel)
		for _, pattern := range a.opts.ActionDirectories {
			pattern = strings.Trim(pattern, "/")
			for current := dir; current != "." && current != "/"; current = path.Dir(current) {
				if current == pattern {
					return "action_class"
				}
				if match, _ := path.Match(pattern, current); match {
					return "action_class"
				}
			}
		}
	}
	return "service"
}
func literalString(e ast.Expr) (string, bool) {
	switch t := e.(type) {
	case *ast.BasicLit:
		if t.Kind == token.STRING {
			v, err := strconv.Unquote(t.Value)
			return v, err == nil
		}
	case *ast.BinaryExpr:
		if t.Op == token.ADD {
			l, ok := literalString(t.X)
			r, ok2 := literalString(t.Y)
			return l + r, ok && ok2
		}
	case *ast.ParenExpr:
		return literalString(t.X)
	}
	return "", false
}
func (a *analyzer) stringValue(f *sourceFile, e ast.Expr, env *scope) (string, bool) {
	return a.stringValueBounded(f, e, env, 0)
}
func (a *analyzer) stringValueBounded(f *sourceFile, e ast.Expr, env *scope, depth int) (string, bool) {
	if depth > 32 {
		return "", false
	}
	if v, ok := literalString(e); ok {
		return v, true
	}
	read := func(b binding) (string, bool) {
		if b.uncertain || b.global && !b.constant {
			return "", false
		}
		if b.stringKnown {
			return b.stringValue, true
		}
		if b.expr == nil || b.expr == e {
			return "", false
		}
		file := f
		if b.file != nil {
			file = b.file
		}
		if b.global {
			return a.stringValueBounded(file, b.expr, newScope(nil), depth+1)
		}
		return a.stringValueBounded(file, b.expr, b.evaluationScope(env), depth+1)
	}
	switch t := e.(type) {
	case *ast.Ident:
		if b, ok := env.get(t.Name); ok {
			return read(b)
		}
		if b, ok := a.globals[f.pkg+"."+t.Name]; ok {
			return read(b)
		}
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok {
			if _, shadowed := env.get(x.Name); !shadowed {
				if b, ok := a.globals[f.imports[x.Name]+"."+t.Sel.Name]; ok {
					return read(b)
				}
			}
		}
	case *ast.BinaryExpr:
		if t.Op == token.ADD {
			l, ok := a.stringValueBounded(f, t.X, env, depth+1)
			r, ok2 := a.stringValueBounded(f, t.Y, env, depth+1)
			return l + r, ok && ok2
		}
	case *ast.ParenExpr:
		return a.stringValueBounded(f, t.X, env, depth+1)
	}
	return "", false
}
func (a *analyzer) resolve(f *sourceFile, e ast.Expr, env *scope) string {
	return a.resolveBounded(f, e, env, 0)
}
func (a *analyzer) resolveBounded(f *sourceFile, e ast.Expr, env *scope, depth int) string {
	if depth > 32 {
		return ""
	}
	switch t := unwrap(e).(type) {
	case *ast.Ident:
		if b, ok := env.get(t.Name); ok {
			return b.symbol
		}
		name := a.typeName(f, t)
		if _, ok := a.symbols[name]; ok {
			return name
		}
		if b, ok := a.globals[name]; ok && b.expr != nil {
			return a.resolveBounded(f, b.expr, newScope(nil), depth+1)
		}
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok {
			if _, shadowed := env.get(x.Name); !shadowed {
				if imp := f.imports[x.Name]; imp != "" {
					return imp + "." + t.Sel.Name
				}
			}
		}
		if member, ok := a.instanceSelector(a.instanceExpression(f, t.X, env, 0), t.Sel.Name, f.pkg); ok && member.method != nil {
			return member.method.name
		}
		typ := a.exprType(f, t.X, env)
		if typ != "" {
			if member, ok := a.promotedSelector(typ, t.Sel.Name, f.pkg); ok && member.method != nil {
				return member.method.name
			}
		}
	case *ast.IndexExpr:
		return a.resolveBounded(f, t.X, env, depth+1)
	case *ast.IndexListExpr:
		return a.resolveBounded(f, t.X, env, depth+1)
	case *ast.CompositeLit:
		return a.typeName(f, t.Type)
	}
	return ""
}
func (a *analyzer) exprType(f *sourceFile, e ast.Expr, env *scope) string {
	if instance := a.instanceExpression(f, e, env, 0); instance.name != "" || instance.unresolved {
		return instance.name
	}
	switch t := unwrap(e).(type) {
	case *ast.Ident:
		if b, ok := env.get(t.Name); ok {
			return b.typ
		}
		if b, ok := a.globals[f.pkg+"."+t.Name]; ok {
			return b.typ
		}
		if s := a.symbols[a.typeName(f, t)]; s != nil && s.typ != nil {
			return s.name
		}
	case *ast.CompositeLit:
		return a.typeName(f, t.Type)
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok {
			if _, shadow := env.get(x.Name); !shadow {
				if pkg := f.imports[x.Name]; pkg != "" {
					return pkg + "." + t.Sel.Name
				}
			}
		}
		typ := a.exprType(f, t.X, env)
		if member, ok := a.promotedSelector(typ, t.Sel.Name, f.pkg); ok {
			return member.fieldType
		}
	case *ast.CallExpr:
		name := a.resolve(f, t.Fun, env)
		if s := a.symbols[name]; s != nil {
			if s.typ != nil {
				return s.name
			}
			if len(s.results) > 0 {
				return s.results[0]
			}
		}
		if id, ok := t.Fun.(*ast.Ident); ok && id.Name == "new" && len(t.Args) == 1 {
			return a.typeName(f, t.Args[0])
		}
		pkg, method, _ := a.callRoot(f, t, env)
		if pkg == "go.laravel.com/model" || (pkg == "go.laravel.com" && method == "ServicesOf") {
			if ga := genericArgs(t.Fun); len(ga) > 0 {
				return a.typeName(f, ga[0])
			}
			_ = method
		}
	case *ast.IndexExpr:
		return a.exprType(f, t.X, env)
	case *ast.TypeAssertExpr:
		return a.typeName(f, t.Type)
	}
	return ""
}
func (a *analyzer) functionScope(s *symbol) *scope {
	env := newScope(nil)
	for key, b := range a.globals {
		if strings.HasPrefix(key, s.file.pkg+".") {
			name := strings.TrimPrefix(key, s.file.pkg+".")
			if !strings.Contains(name, ".") {
				env.vars[name] = b
			}
		}
	}
	if s.fn != nil {
		for _, list := range []*ast.FieldList{s.fn.Recv, s.fn.Type.Params, s.fn.Type.Results} {
			if list != nil {
				for _, f := range list.List {
					for _, n := range f.Names {
						env.vars[n.Name] = binding{typ: a.typeName(s.file, f.Type), typeExpr: f.Type, file: s.file}
					}
				}
			}
		}
	}
	return env
}
func snake(s string) string {
	r := []rune(s)
	var out strings.Builder
	for i, c := range r {
		if unicode.IsUpper(c) {
			if i > 0 && (unicode.IsLower(r[i-1]) || unicode.IsDigit(r[i-1]) || (i+1 < len(r) && unicode.IsLower(r[i+1]))) {
				out.WriteByte('_')
			}
			out.WriteRune(unicode.ToLower(c))
		} else {
			out.WriteRune(c)
		}
	}
	return out.String()
}
func plural(s string) string { return str.Plural(s) }
func tags(field *ast.Field) reflect.StructTag {
	if field.Tag == nil {
		return ""
	}
	s, _ := strconv.Unquote(field.Tag.Value)
	return reflect.StructTag(s)
}
func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// typeSignature preserves composite shapes while canonicalizing import aliases.
// It is used for structural interface matching, where []T and T are distinct.
func (a *analyzer) typeSignature(f *sourceFile, e ast.Expr) string {
	switch t := e.(type) {
	case nil:
		return ""
	case *ast.StarExpr:
		return "*" + a.typeSignature(f, t.X)
	case *ast.ArrayType:
		if t.Len == nil {
			return "[]" + a.typeSignature(f, t.Elt)
		}
		return "[" + exprText(t.Len) + "]" + a.typeSignature(f, t.Elt)
	case *ast.MapType:
		return "map[" + a.typeSignature(f, t.Key) + "]" + a.typeSignature(f, t.Value)
	case *ast.ChanType:
		return exprText(t) + ":" + a.typeSignature(f, t.Value)
	case *ast.Ellipsis:
		return "..." + a.typeSignature(f, t.Elt)
	case *ast.IndexExpr:
		return a.typeSignature(f, t.X) + "[" + a.typeSignature(f, t.Index) + "]"
	case *ast.IndexListExpr:
		parts := []string{}
		for _, arg := range t.Indices {
			parts = append(parts, a.typeSignature(f, arg))
		}
		return a.typeSignature(f, t.X) + "[" + strings.Join(parts, ",") + "]"
	case *ast.FuncType:
		return "func(" + strings.Join(a.signatureTypes(f, t.Params), ",") + ")(" + strings.Join(a.signatureTypes(f, t.Results), ",") + ")"
	case *ast.InterfaceType:
		if len(t.Methods.List) == 0 {
			return "any"
		}
		return exprText(t)
	case *ast.ParenExpr:
		return a.typeSignature(f, t.X)
	default:
		if name := a.typeName(f, e); name != "" {
			return name
		}
		return exprText(e)
	}
}

func (a *analyzer) normalizeImports() {
	names := map[string]string{}
	for _, f := range a.files {
		names[f.pkg] = f.tree.Name.Name
	}
	names["go.laravel.com"] = "laravel"
	for _, f := range a.files {
		for _, imp := range f.tree.Imports {
			if imp.Name != nil {
				continue
			}
			p, _ := strconv.Unquote(imp.Path.Value)
			if declared := names[p]; declared != "" && declared != path.Base(p) {
				delete(f.imports, path.Base(p))
				f.imports[declared] = p
			}
		}
	}
}
