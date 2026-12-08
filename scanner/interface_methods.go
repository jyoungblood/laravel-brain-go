package scanner

import (
	"fmt"
	"go/ast"
	"sort"
	"strconv"
	"strings"
)

type interfaceMethod struct {
	name      string
	file      *sourceFile
	signature *ast.FuncType
}

// Interface requirements include aliases and embedded interfaces. Unknown
// external embeddings and type-set constraints stay unresolved; they must not
// turn a partial method list into a claimed implementation.
func (a *analyzer) interfaceMethods(iface *symbol) ([]interfaceMethod, bool) {
	methods := map[string]interfaceMethod{}
	active := map[string]bool{}
	var visit func(*symbol, int) bool
	visit = func(current *symbol, depth int) bool {
		if current == nil || current.typ == nil || depth >= 32 || active[current.name] || current.typ.TypeParams != nil {
			return false
		}
		active[current.name] = true
		defer delete(active, current.name)
		expression := unparenExpression(current.typ.Type)
		inter, ok := expression.(*ast.InterfaceType)
		if !ok {
			return visit(a.symbols[a.typeName(current.file, expression)], depth+1)
		}
		for _, field := range inter.Methods.List {
			if len(field.Names) == 0 {
				if !visit(a.symbols[a.typeName(current.file, field.Type)], depth+1) {
					return false
				}
				continue
			}
			signature, ok := field.Type.(*ast.FuncType)
			if !ok {
				return false
			}
			for _, name := range field.Names {
				key := name.Name
				if !ast.IsExported(key) {
					key = current.file.pkg + "." + key
				}
				method := interfaceMethod{name: name.Name, file: current.file, signature: signature}
				if previous, exists := methods[key]; exists && !a.sameMethodSignature(previous.file, previous.signature, method.file, signature) {
					return false
				}
				methods[key] = method
			}
		}
		return true
	}
	if !visit(iface, 0) {
		return nil, false
	}
	keys := make([]string, 0, len(methods))
	for key := range methods {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]interfaceMethod, 0, len(keys))
	for _, key := range keys {
		out = append(out, methods[key])
	}
	return out, true
}

func (a *analyzer) sameMethodSignature(firstFile *sourceFile, first *ast.FuncType, secondFile *sourceFile, second *ast.FuncType) bool {
	left, leftKnown := a.methodTypeIdentity(firstFile, first, 0)
	right, rightKnown := a.methodTypeIdentity(secondFile, second, 0)
	return leftKnown && rightKnown && left == right
}

func (a *analyzer) nativeImplements(typ, iface *symbol) bool {
	requirements, known := a.interfaceMethods(iface)
	if !known || typ == nil || typ.typ == nil {
		return false
	}
	for _, required := range requirements {
		member, ok := a.promotedSelector(typ.name, required.name, required.file.pkg)
		if !ok || member.method == nil || !a.sameMethodSignature(required.file, required.signature, member.method.file, member.method.fn.Type) {
			return false
		}
	}
	return true
}

// Method identity follows Go aliases (including byte/rune/any) without
// flattening defined types or changing the spelling shown in source metadata.
// Recursive aliases and generic aliases without substitutions stay unknown.
func (a *analyzer) methodTypeIdentity(file *sourceFile, expression ast.Expr, depth int) (string, bool) {
	if depth >= 32 {
		return "", false
	}
	expression = unparenExpression(expression)
	child := func(expression ast.Expr) (string, bool) { return a.methodTypeIdentity(file, expression, depth+1) }
	fields := func(list *ast.FieldList) (string, bool) {
		parts := []string{}
		if list != nil {
			for _, field := range list.List {
				value, known := child(field.Type)
				if !known {
					return "", false
				}
				for range max(1, len(field.Names)) {
					parts = append(parts, value)
				}
			}
		}
		return strings.Join(parts, ","), true
	}
	switch value := expression.(type) {
	case *ast.StarExpr:
		name, known := child(value.X)
		return "*" + name, known
	case *ast.ArrayType:
		name, known := child(value.Elt)
		return "[" + exprText(value.Len) + "]" + name, known
	case *ast.MapType:
		key, keyKnown := child(value.Key)
		element, elementKnown := child(value.Value)
		return "map[" + key + "]" + element, keyKnown && elementKnown
	case *ast.ChanType:
		element, known := child(value.Value)
		return fmt.Sprintf("chan%d[%s]", value.Dir, element), known
	case *ast.Ellipsis:
		element, known := child(value.Elt)
		return "..." + element, known
	case *ast.FuncType:
		params, paramsKnown := fields(value.Params)
		results, resultsKnown := fields(value.Results)
		return "func(" + params + ")(" + results + ")", paramsKnown && resultsKnown
	case *ast.StructType:
		parts := []string{}
		for _, field := range value.Fields.List {
			typ, known := child(field.Type)
			if !known {
				return "", false
			}
			tag := ""
			if field.Tag != nil {
				var err error
				tag, err = strconv.Unquote(field.Tag.Value)
				if err != nil {
					return "", false
				}
			}
			names := field.Names
			if len(names) == 0 {
				name := ""
				switch embedded := baseType(field.Type).(type) {
				case *ast.Ident:
					name = embedded.Name
				case *ast.SelectorExpr:
					name = embedded.Sel.Name
				}
				if name == "" {
					return "", false
				}
				names = []*ast.Ident{ast.NewIdent(name)}
			}
			for _, name := range names {
				identity := name.Name
				if !ast.IsExported(identity) {
					identity = file.pkg + "." + identity
				}
				parts = append(parts, fmt.Sprintf("%t:%s:%s:%q", len(field.Names) == 0, identity, typ, tag))
			}
		}
		return "struct{" + strings.Join(parts, ";") + "}", true
	case *ast.InterfaceType:
		if len(value.Methods.List) == 0 {
			return "any", true
		}
		anonymous := &symbol{name: fmt.Sprintf("anonymous::%s::%d", file.rel, value.Pos()), file: file, typ: &ast.TypeSpec{Type: value}}
		requirements, known := a.interfaceMethods(anonymous)
		if !known {
			return "", false
		}
		parts := []string{}
		for _, required := range requirements {
			signature, known := a.methodTypeIdentity(required.file, required.signature, depth+1)
			if !known {
				return "", false
			}
			name := required.name
			if !ast.IsExported(name) {
				name = required.file.pkg + "." + name
			}
			parts = append(parts, name+":"+signature)
		}
		return "interface{" + strings.Join(parts, ";") + "}", true
	case *ast.IndexExpr:
		base, baseKnown := child(value.X)
		argument, argumentKnown := child(value.Index)
		return base + "[" + argument + "]", baseKnown && argumentKnown
	case *ast.IndexListExpr:
		base, known := child(value.X)
		arguments := []string{}
		for _, argument := range value.Indices {
			name, ok := child(argument)
			known = known && ok
			arguments = append(arguments, name)
		}
		return base + "[" + strings.Join(arguments, ",") + "]", known
	}
	name := a.typeName(file, expression)
	if symbol := a.symbols[name]; symbol != nil && symbol.typ != nil && symbol.typ.Assign.IsValid() {
		if symbol.typ.TypeParams != nil {
			return "", false
		}
		return a.methodTypeIdentity(symbol.file, symbol.typ.Type, depth+1)
	}
	switch name {
	case "byte":
		return "uint8", true
	case "rune":
		return "int32", true
	}
	if name != "" {
		return name, true
	}
	// Unsupported anonymous composites must not match by source spelling:
	// identical unqualified names can refer to different declarations.
	return "", false
}
