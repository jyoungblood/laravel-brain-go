package scanner

import (
	"fmt"
	"go/ast"
	"go/token"
	"io/fs"
	"path"
	"reflect"
	"sort"
	"strings"
)

// Filesystem values are resolved by Go declaration identity, never by matching
// a variable's spelling across unrelated files or lexical scopes.
type viewValue struct {
	root      templateRoot
	known     bool
	registrar bool
	text      string
	textKnown bool
}
type viewGlobal struct {
	constant   bool
	file       *sourceFile
	expression ast.Expr
	embedded   *templateRoot
}
type viewFunction struct {
	file        *sourceFile
	declaration *ast.FuncDecl
}
type viewFilesystems struct {
	a           *analyzer
	aliases     map[string]string
	globals     map[string]viewGlobal
	objects     map[*ast.Object]string
	functions   map[string]viewFunction
	mutated     map[string]bool
	resolving   map[string]bool
	namespace   string
	application bool
	configured  bool
	roots       []templateRoot
}
type viewLocals map[*ast.Object]viewValue

func newViewFilesystems(a *analyzer) *viewFilesystems {
	v := &viewFilesystems{a: a, globals: map[string]viewGlobal{}, objects: map[*ast.Object]string{}, functions: map[string]viewFunction{}, mutated: map[string]bool{}, resolving: map[string]bool{}}
	v.aliases = map[string]string{}
	for _, file := range a.files {
		for _, declaration := range file.tree.Decls {
			if gen, ok := declaration.(*ast.GenDecl); ok {
				for _, spec := range gen.Specs {
					if typ, ok := spec.(*ast.TypeSpec); ok && typ.Assign.IsValid() {
						// Defined types and pointers are not embed.FS, even when their
						// underlying declaration mentions it. Exact aliases are legal.
						if directViewType(typ.Type) {
							v.aliases[file.pkg+"."+typ.Name.Name] = a.typeName(file, typ.Type)
						}
					}
				}
			}
		}
	}
	for _, file := range a.files {
		for _, declaration := range file.tree.Decls {
			if fn, ok := declaration.(*ast.FuncDecl); ok && fn.Recv == nil {
				v.functions[file.pkg+"."+fn.Name.Name] = viewFunction{file, fn}
			}
			gen, ok := declaration.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range value.Names {
					if name.Name == "_" {
						continue
					}
					key := file.pkg + "." + name.Name
					entry := viewGlobal{file: file, constant: gen.Tok == token.CONST}
					if i < len(value.Values) {
						entry.expression = value.Values[i]
					} else if i == 0 && len(value.Values) == 1 {
						entry.expression = value.Values[0]
					}
					if gen.Tok == token.VAR && directViewType(value.Type) && v.typeName(file, value.Type) == "embed.FS" {
						patterns := []string{}
						for _, comments := range []*ast.CommentGroup{gen.Doc, value.Doc} {
							if comments == nil {
								continue
							}
							for _, comment := range comments.List {
								if text, ok := strings.CutPrefix(comment.Text, "//go:embed "); ok {
									for _, pattern := range embedPatterns(text) {
										prefix := ""
										if strings.HasPrefix(pattern, "all:") {
											prefix = "all:"
										}
										patterns = append(patterns, prefix+path.Join(path.Dir(file.rel), strings.TrimPrefix(pattern, "all:")))
									}
								}
							}
						}
						if len(patterns) > 0 {
							entry.embedded = &templateRoot{directory: path.Dir(file.rel), embeds: patterns}
						}
					}
					v.globals[key] = entry
					if name.Obj != nil {
						v.objects[name.Obj] = key
					}
				}
			}
		}
	}
	// Reassigning a package value makes its initializer insufficient evidence.
	for _, file := range a.files {
		ast.Inspect(file.tree, func(node ast.Node) bool {
			if assignment, ok := node.(*ast.AssignStmt); ok {
				for _, lhs := range assignment.Lhs {
					if key := v.globalName(file, lhs); key != "" {
						v.mutated[key] = true
					}
				}
			}
			return true
		})
	}
	return v
}
func directViewType(expression ast.Expr) bool {
	switch expression := expression.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		return true
	case *ast.ParenExpr:
		return directViewType(expression.X)
	}
	return false
}
func (v *viewFilesystems) typeName(file *sourceFile, expression ast.Expr) string {
	name := v.a.typeName(file, expression)
	seen := map[string]bool{}
	for v.aliases[name] != "" && !seen[name] {
		seen[name] = true
		name = v.aliases[name]
	}
	return name
}
func (v *viewFilesystems) globalName(file *sourceFile, e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		if e.Obj != nil {
			return v.objects[e.Obj]
		}
		key := file.pkg + "." + e.Name
		if _, ok := v.globals[key]; ok {
			return key
		}
	case *ast.SelectorExpr:
		if pkg, ok := e.X.(*ast.Ident); ok && pkg.Obj == nil && file.imports[pkg.Name] != "" {
			key := file.imports[pkg.Name] + "." + e.Sel.Name
			if _, ok := v.globals[key]; ok {
				return key
			}
		}
	}
	return ""
}
func (v *viewFilesystems) global(key string, depth int) viewValue {
	entry, ok := v.globals[key]
	if !ok || depth > 32 || v.resolving[key] || v.mutated[key] {
		return viewValue{}
	}
	if entry.embedded != nil {
		return viewValue{root: *entry.embedded, known: true}
	}
	v.resolving[key] = true
	defer delete(v.resolving, key)
	value := v.expression(entry.file, entry.expression, nil, depth+1)
	// Package string variables are runtime configuration, not constant names.
	if value.textKnown && !entry.constant {
		return viewValue{}
	}
	return value
}
func (v *viewFilesystems) expression(file *sourceFile, e ast.Expr, locals viewLocals, depth int) viewValue {
	if e == nil || depth > 32 {
		return viewValue{}
	}
	if id, ok := e.(*ast.Ident); ok && id.Obj != nil {
		if value, exists := locals[id.Obj]; exists {
			return value
		}
	}
	if key := v.globalName(file, e); key != "" {
		return v.global(key, depth+1)
	}
	if text, ok := literalString(e); ok {
		return viewValue{text: text, textKnown: true}
	}
	switch e := e.(type) {
	case *ast.CompositeLit:
		if v.application && v.typeName(file, e.Type) == "go.laravel.com.Options" {
			for _, element := range e.Elts {
				field, ok := element.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				name, ok := field.Key.(*ast.Ident)
				if !ok || name.Name != "Views" {
					continue
				}
				v.configured = true
				value := v.expression(file, field.Value, locals, depth+1)
				if value.known {
					v.roots = append(v.roots, value.root)
				} else {
					v.a.diag("dynamic-view-registration", file.rel, v.a.line(field), "Application view filesystem cannot be determined statically")
				}
			}
		}
	case *ast.UnaryExpr:
		return v.expression(file, e.X, locals, depth+1)
	case *ast.ParenExpr:
		return v.expression(file, e.X, locals, depth+1)
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			left, right := v.expression(file, e.X, locals, depth+1), v.expression(file, e.Y, locals, depth+1)
			return viewValue{text: left.text + right.text, textKnown: left.textKnown && right.textKnown}
		}
	case *ast.CallExpr:
		// Options commonly appear directly inside laravel.New or another builder.
		if v.application {
			for _, argument := range e.Args {
				v.expression(file, argument, locals, depth+1)
			}
		}
		if selector, ok := e.Fun.(*ast.SelectorExpr); ok {
			if pkg, ok := selector.X.(*ast.Ident); ok && pkg.Obj == nil && file.imports[pkg.Name] == "io/fs" && selector.Sel.Name == "Sub" && len(e.Args) == 2 {
				source := v.expression(file, e.Args[0], locals, depth+1)
				directory := v.expression(file, e.Args[1], locals, depth+1)
				if source.known && directory.textKnown && fs.ValidPath(directory.text) {
					source.root.directory = path.Join(source.root.directory, directory.text)
					return source
				}
				return viewValue{}
			}
		}
		key := ""
		switch function := baseType(e.Fun).(type) {
		case *ast.Ident:
			if function.Obj == nil || function.Obj.Kind == ast.Fun {
				key = file.pkg + "." + function.Name
			}
		case *ast.SelectorExpr:
			if pkg, ok := function.X.(*ast.Ident); ok && pkg.Obj == nil {
				key = file.imports[pkg.Name] + "." + function.Sel.Name
			}
		}
		if function, ok := v.functions[key]; ok && !v.resolving[key] {
			v.resolving[key] = true
			defer delete(v.resolving, key)
			bound := viewLocals{}
			index := 0
			if function.declaration.Type.Params != nil {
				for _, field := range function.declaration.Type.Params.List {
					for _, name := range field.Names {
						value := viewValue{}
						if index < len(e.Args) {
							value = v.expression(file, e.Args[index], locals, depth+1)
						}
						bound[name.Obj] = value
						index++
					}
				}
			}
			returns := []viewValue{}
			v.block(function.file, function.declaration.Body, bound, depth+1, false, &returns)
			if len(returns) > 0 {
				result := returns[0]
				for _, candidate := range returns[1:] {
					if !reflect.DeepEqual(candidate, result) {
						return viewValue{}
					}
				}
				return result
			}
		}
	}
	return viewValue{}
}
func cloneViewLocals(locals viewLocals) viewLocals {
	copy := viewLocals{}
	for key, value := range locals {
		copy[key] = value
	}
	return copy
}
func joinViewLocals(locals, left, right viewLocals) {
	for key := range locals {
		if reflect.DeepEqual(left[key], right[key]) {
			locals[key] = left[key]
		} else {
			locals[key] = viewValue{}
		}
	}
}
func (v *viewFilesystems) block(file *sourceFile, block *ast.BlockStmt, locals viewLocals, depth int, conditional bool, returns *[]viewValue) {
	if block == nil || depth > 32 {
		return
	}
	for _, statement := range block.List {
		switch statement := statement.(type) {
		case *ast.AssignStmt:
			values := make([]viewValue, len(statement.Lhs))
			for i := range values {
				if i < len(statement.Rhs) {
					values[i] = v.expression(file, statement.Rhs[i], locals, depth+1)
				}
			}
			for i, lhs := range statement.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && id.Obj != nil {
					if statement.Tok != token.ASSIGN && statement.Tok != token.DEFINE {
						left := locals[id.Obj]
						values[i] = viewValue{text: left.text + values[i].text, textKnown: statement.Tok == token.ADD_ASSIGN && left.textKnown && values[i].textKnown}
					}
					locals[id.Obj] = values[i]
				}
			}
		case *ast.DeclStmt:
			if gen, ok := statement.Decl.(*ast.GenDecl); ok {
				for _, spec := range gen.Specs {
					if declaration, ok := spec.(*ast.ValueSpec); ok {
						for i, name := range declaration.Names {
							value := viewValue{}
							if i < len(declaration.Values) {
								value = v.expression(file, declaration.Values[i], locals, depth+1)
							}
							locals[name.Obj] = value
						}
					}
				}
			}
		case *ast.BlockStmt:
			v.block(file, statement, locals, depth+1, conditional, returns)
		case *ast.ExprStmt:
			call, ok := statement.X.(*ast.CallExpr)
			if !ok {
				continue
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "Views" || len(call.Args) != 2 {
				if !conditional {
					v.expression(file, call, locals, depth+1)
				}
				continue
			}
			receiver := v.expression(file, selector.X, locals, depth+1)
			if !receiver.registrar {
				continue
			}
			namespace := v.expression(file, call.Args[0], locals, depth+1)
			if !namespace.textKnown || namespace.text != v.namespace {
				continue
			}
			files := v.expression(file, call.Args[1], locals, depth+1)
			if files.known && !conditional {
				v.roots = append(v.roots, files.root)
			} else {
				v.a.diag("dynamic-view-registration", file.rel, v.a.line(call), "View filesystem or registration control flow cannot be determined statically")
			}
		case *ast.ReturnStmt:
			if len(statement.Results) > 0 {
				// An error exit is not a second successful filesystem value.
				if id, ok := statement.Results[0].(*ast.Ident); ok && id.Name == "nil" && len(statement.Results) > 1 {
					if err, ok := statement.Results[1].(*ast.Ident); !ok || err.Name != "nil" {
						return
					}
				}
				*returns = append(*returns, v.expression(file, statement.Results[0], locals, depth+1))
			}
			return
		case *ast.IfStmt:
			if statement.Init != nil {
				v.block(file, &ast.BlockStmt{List: []ast.Stmt{statement.Init}}, locals, depth+1, conditional, returns)
			}
			left, right := cloneViewLocals(locals), cloneViewLocals(locals)
			v.block(file, statement.Body, left, depth+1, true, returns)
			if statement.Else != nil {
				v.block(file, &ast.BlockStmt{List: []ast.Stmt{statement.Else}}, right, depth+1, true, returns)
			}
			joinViewLocals(locals, left, right)
		case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			// Arbitrarily repeated/control-selected assignments cannot establish a value.
			ast.Inspect(statement, func(node ast.Node) bool {
				if assignment, ok := node.(*ast.AssignStmt); ok {
					for _, lhs := range assignment.Lhs {
						if id, ok := lhs.(*ast.Ident); ok {
							locals[id.Obj] = viewValue{}
						}
					}
				}
				return true
			})
		}
	}
}

func (a *analyzer) packageViewDirectories(namespace string) []templateRoot {
	resolver := newViewFilesystems(a)
	resolver.namespace = namespace
	for _, file := range a.files {
		for _, declaration := range file.tree.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				continue
			}
			locals := viewLocals{}
			registrar := false
			if function.Type.Params != nil {
				for _, parameter := range function.Type.Params.List {
					typ := resolver.typeName(file, parameter.Type)
					for _, name := range parameter.Names {
						value := viewValue{registrar: typ == "go.laravel.com.Registrar"}
						locals[name.Obj] = value
						registrar = registrar || value.registrar
					}
				}
			}
			if registrar {
				returns := []viewValue{}
				resolver.block(file, function.Body, locals, 0, false, &returns)
			}
		}
	}
	sort.Slice(resolver.roots, func(i, j int) bool { return resolver.roots[i].directory < resolver.roots[j].directory })
	return resolver.roots
}

// Retain explicitly embedded HTML and text inputs even when a directory starts with a dot.
// This is also called by the fingerprint pass, so changes cannot leave stale views.
func (a *analyzer) readEmbeddedViewSources() error {
	resolver := newViewFilesystems(a)
	roots := map[string][]templateRoot{}
	for _, global := range resolver.globals {
		if global.embedded != nil {
			root := *global.embedded
			roots[root.directory] = append(roots[root.directory], root)
		}
	}
	for directory, patterns := range roots {
		err := fs.WalkDir(a.fs.FS(), directory, func(file string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := a.ctx.Err(); err != nil {
				return err
			}
			if a.excluded(file) {
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if entry.IsDir() {
				if file != directory {
					switch entry.Name() {
					case ".git", ".hg", ".svn", ".bzr":
						return fs.SkipDir
					}
					if _, err := a.fs.Stat(path.Join(file, "go.mod")); err == nil {
						return fs.SkipDir
					}
				}
				return nil
			}
			if entry.Type()&fs.ModeSymlink != 0 || (!strings.HasSuffix(file, ".html") && !strings.HasSuffix(file, ".txt")) {
				return nil
			}
			wanted := false
			for _, root := range patterns {
				wanted = wanted || root.includes(file)
			}
			if !wanted {
				return nil
			}
			if _, exists := a.sources[file]; exists {
				return nil
			}
			raw, err := readBounded(a.fs, file, a.opts.MaxFileBytes)
			if err != nil {
				return fmt.Errorf("embedded view %s: %w", file, err)
			}
			a.sources[file] = string(raw)
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Application filesystem wiring can override the conventional views directory.
// Explicit scanner roots still take precedence when auditing a custom layout.
func (a *analyzer) applicationViewRoots() []templateRoot {
	if a.opts.ViewDirectories != nil {
		roots := []templateRoot{}
		for _, directory := range a.viewDirectories() {
			roots = append(roots, templateRoot{directory: directory})
		}
		return roots
	}
	resolver := newViewFilesystems(a)
	resolver.application = true
	for _, file := range a.files {
		for _, declaration := range file.tree.Decls {
			switch declaration := declaration.(type) {
			case *ast.FuncDecl:
				// Evaluate declarations in statement order so local filesystem aliases
				// keep their lexical identity when passed into application options.
				returns := []viewValue{}
				resolver.block(file, declaration.Body, viewLocals{}, 0, false, &returns)
			case *ast.GenDecl:
				for _, spec := range declaration.Specs {
					if value, ok := spec.(*ast.ValueSpec); ok {
						for _, expression := range value.Values {
							resolver.expression(file, expression, nil, 0)
						}
					}
				}
			}
		}
	}
	if !resolver.configured {
		return []templateRoot{{directory: "resources/views"}}
	}
	return resolver.roots
}
