package scanner

import (
	"go/ast"
	"go/token"
)

// typeInstance keeps concrete generic arguments while graph identities continue
// to name the single source declaration. It never instantiates runtime values.
type typeInstance struct {
	name string
	args []typeInstance
	// An unresolved lexical type parameter must not fall back to a same-named
	// package declaration in the older, non-generic type lookup.
	unresolved bool
	container  *instanceCollection
	callable   *instanceFunction
}

type instanceFunction struct {
	parameters, results []typeInstance
}

// Collection shape is retained separately from the element declaration used
// by older graph consumers. Iteration must distinguish keys from values.
type instanceCollection struct {
	kind       string
	key, value typeInstance
}

func (a *analyzer) instanceType(file *sourceFile, expression ast.Expr, parameters map[string]typeInstance) typeInstance {
	expression = unwrap(expression)
	// Existing selector inference follows element values through indexing. Keep
	// the substitution (including an unresolved lexical parameter) while peeling
	// a container; typeName alone would turn []T back into a package-level T.
	switch container := expression.(type) {
	case *ast.ArrayType:
		element := a.instanceType(file, container.Elt, parameters)
		value := element
		value.container = &instanceCollection{kind: "array", key: typeInstance{name: "int"}, value: element}
		return value
	case *ast.MapType:
		element := a.instanceType(file, container.Value, parameters)
		value := element
		value.container = &instanceCollection{kind: "map", key: a.instanceType(file, container.Key, parameters), value: element}
		return value
	case *ast.ChanType:
		return typeInstance{container: &instanceCollection{kind: "channel", value: a.instanceType(file, container.Value, parameters)}}
	case *ast.FuncType:
		return typeInstance{callable: &instanceFunction{parameters: a.instanceFields(file, container.Params, parameters), results: a.instanceFields(file, container.Results, parameters)}}
	}
	if id, ok := expression.(*ast.Ident); ok {
		if value, exists := parameters[id.Name]; exists {
			return value
		}
		if id.Obj != nil && id.Obj.Kind == ast.Typ {
			if _, parameter := id.Obj.Decl.(*ast.Field); parameter {
				return typeInstance{unresolved: true}
			}
		}
	}
	value := typeInstance{name: a.typeName(file, expression)}
	for _, argument := range genericArgs(expression) {
		value.args = append(value.args, a.instanceType(file, argument, parameters))
	}
	return value
}

func instanceParameters(fields *ast.FieldList, arguments []typeInstance) map[string]typeInstance {
	values := map[string]typeInstance{}
	if fields == nil {
		return values
	}
	index := 0
	for _, field := range fields.List {
		for _, name := range field.Names {
			value := typeInstance{unresolved: true}
			if index < len(arguments) {
				value = arguments[index]
			}
			values[name.Name] = value
			index++
		}
	}
	return values
}

func (a *analyzer) expandInstance(value typeInstance) typeInstance {
	for depth := 0; depth < 32; depth++ {
		symbol := a.symbols[value.name]
		if symbol == nil || symbol.typ == nil || !symbol.typ.Assign.IsValid() {
			return value
		}
		value = a.instanceType(symbol.file, symbol.typ.Type, instanceParameters(symbol.typ.TypeParams, value.args))
	}
	return typeInstance{}
}

// A defined type retains the fields of its underlying struct, but does not
// inherit the underlying type's methods. Only field lookup follows this chain.
func (a *analyzer) instanceStructure(value typeInstance) (*symbol, *ast.StructType, map[string]typeInstance) {
	for depth := 0; depth < 32; depth++ {
		symbol := a.symbols[value.name]
		if symbol == nil || symbol.typ == nil {
			break
		}
		parameters := instanceParameters(symbol.typ.TypeParams, value.args)
		if structure, ok := symbol.typ.Type.(*ast.StructType); ok {
			return symbol, structure, parameters
		}
		value = a.instanceType(symbol.file, symbol.typ.Type, parameters)
	}
	return nil, nil, nil
}

type instanceMember struct {
	method *symbol
	field  typeInstance
	owner  typeInstance
}

// Aliases denote the same type and do not add an embedding depth. Arguments
// follow each embedding path so field and method-result substitutions stay local.
func (a *analyzer) instanceSelector(value typeInstance, name, accessPackage string) (instanceMember, bool) {
	type candidate struct {
		value typeInstance
		seen  map[string]bool
	}
	level := []candidate{{value, map[string]bool{}}}
	for depth := 0; len(level) > 0 && depth < 32; depth++ {
		var next []candidate
		var matches []instanceMember
		for _, entry := range level {
			value := a.expandInstance(entry.value)
			if entry.seen[value.name] {
				continue
			}
			symbol := a.symbols[value.name]
			if symbol == nil || symbol.typ == nil {
				continue
			}
			seen := map[string]bool{}
			for key, present := range entry.seen {
				seen[key] = present
			}
			seen[value.name] = true
			if !ast.IsExported(name) && symbol.file.pkg != accessPackage {
				continue
			}
			if method := a.symbols[value.name+"."+name]; method != nil && method.fn != nil {
				matches = append(matches, instanceMember{method: method, owner: value})
				continue
			}
			fieldOwner, structure, parameters := a.instanceStructure(value)
			if structure == nil || !ast.IsExported(name) && fieldOwner.file.pkg != accessPackage {
				continue
			}
			for _, field := range structure.Fields.List {
				fieldType := a.instanceType(fieldOwner.file, field.Type, parameters)
				if len(field.Names) > 0 {
					for _, fieldName := range field.Names {
						if fieldName.Name == name {
							matches = append(matches, instanceMember{field: fieldType})
						}
					}
					continue
				}
				// An alias's declared spelling remains its embedded field name.
				embeddedName := ""
				switch base := baseType(field.Type).(type) {
				case *ast.Ident:
					embeddedName = base.Name
				case *ast.SelectorExpr:
					embeddedName = base.Sel.Name
				}
				if embeddedName == name {
					matches = append(matches, instanceMember{field: fieldType})
				} else {
					next = append(next, candidate{fieldType, seen})
				}
			}
		}
		if len(matches) == 1 {
			return matches[0], true
		}
		if len(matches) > 1 {
			return instanceMember{}, false
		}
		level = next
	}
	return instanceMember{}, false
}

func (a *analyzer) instanceExpression(file *sourceFile, expression ast.Expr, env *scope, depth int) typeInstance {
	if depth >= 32 || expression == nil {
		return typeInstance{}
	}
	read := func(value binding) typeInstance {
		if value.uncertain {
			return typeInstance{}
		}
		if value.instance != nil {
			return *value.instance
		}
		owner := file
		if value.file != nil {
			owner = value.file
		}
		if value.typeExpr != nil {
			return a.instanceType(owner, value.typeExpr, nil)
		}
		if value.expr != nil && value.expr != expression {
			if result := a.instanceExpression(owner, value.expr, value.evaluationScope(env), depth+1); result.name != "" || result.unresolved || result.container != nil || result.callable != nil {
				return result
			}
		}
		return typeInstance{name: value.typ}
	}
	if unary, ok := expression.(*ast.UnaryExpr); ok && unary.Op == token.ARROW {
		if collection := a.collectionInstance(a.instanceExpression(file, unary.X, env, depth+1)); collection != nil && collection.kind == "channel" {
			return collection.value
		}
		return typeInstance{}
	}
	switch expression := unwrap(expression).(type) {
	case *ast.Ident:
		if value, exists := env.get(expression.Name); exists {
			return read(value)
		}
		if value, exists := a.globals[file.pkg+"."+expression.Name]; exists {
			return read(value)
		}
		if symbol := a.symbols[a.typeName(file, expression)]; symbol != nil && symbol.typ != nil {
			return typeInstance{name: symbol.name}
		}
	case *ast.CompositeLit:
		return a.instanceType(file, expression.Type, nil)
	case *ast.FuncLit:
		return a.instanceType(file, expression.Type, nil)
	case *ast.TypeAssertExpr:
		return a.instanceType(file, expression.Type, nil)
	case *ast.IndexExpr:
		value := a.instanceExpression(file, expression.X, env, depth+1)
		if collection := a.collectionInstance(value); collection != nil {
			return collection.value
		}
		return value
	case *ast.SliceExpr:
		return a.instanceExpression(file, expression.X, env, depth+1)
	case *ast.SelectorExpr:
		if identifier, ok := expression.X.(*ast.Ident); ok {
			if _, shadowed := env.get(identifier.Name); !shadowed && file.imports[identifier.Name] != "" {
				return typeInstance{name: file.imports[identifier.Name] + "." + expression.Sel.Name}
			}
		}
		value := a.instanceExpression(file, expression.X, env, depth+1)
		if member, ok := a.instanceSelector(value, expression.Sel.Name, file.pkg); ok {
			return member.field
		}
	case *ast.CallExpr:
		return a.callResultInstance(file, expression, 0, env, depth)
	}
	return typeInstance{}
}

func (a *analyzer) callResultInstance(file *sourceFile, expression *ast.CallExpr, resultIndex int, env *scope, depth int) typeInstance {
	if depth >= 32 {
		return typeInstance{}
	}
	// A function type used as the callee is a conversion, not an invocation of
	// that signature. Resolve declarations before examining callable values.
	name := ""
	switch function := baseType(unwrap(expression.Fun)).(type) {
	case *ast.Ident:
		if value, exists := env.get(function.Name); exists {
			name = value.symbol
		} else {
			name = a.typeName(file, function)
		}
	case *ast.SelectorExpr:
		if pkg, ok := function.X.(*ast.Ident); ok {
			if _, shadowed := env.get(pkg.Name); !shadowed && file.imports[pkg.Name] != "" {
				name = file.imports[pkg.Name] + "." + function.Sel.Name
			}
		}
	case *ast.FuncType:
		if resultIndex == 0 {
			return a.instanceType(file, expression.Fun, nil)
		}
	}
	if symbol := a.symbols[name]; symbol != nil && symbol.typ != nil && resultIndex == 0 {
		return a.instanceType(file, expression.Fun, nil)
	}
	if signature := a.functionInstance(a.instanceExpression(file, expression.Fun, env, depth+1)); signature != nil && resultIndex < len(signature.results) {
		return signature.results[resultIndex]
	}
	if selector, ok := expression.Fun.(*ast.SelectorExpr); ok {
		value := a.instanceExpression(file, selector.X, env, depth+1)
		if member, ok := a.instanceSelector(value, selector.Sel.Name, file.pkg); ok && member.method != nil {
			method := member.method
			parameters := map[string]typeInstance{}
			if method.fn.Recv != nil {
				for index, arg := range genericArgs(unwrap(method.fn.Recv.List[0].Type)) {
					if id, ok := arg.(*ast.Ident); ok {
						parameters[id.Name] = typeInstance{unresolved: true}
						if index < len(member.owner.args) {
							parameters[id.Name] = member.owner.args[index]
						}
					}
				}
			}
			if result := resultTypeAt(method.fn.Type.Results, resultIndex); result != nil {
				return a.instanceType(method.file, result, parameters)
			}
		}
	}
	// Ordinary functions retain instantiated return types.
	if symbol := a.symbols[name]; symbol != nil {
		if symbol.fn != nil && resultTypeAt(symbol.fn.Type.Results, resultIndex) != nil {
			arguments := []typeInstance{}
			for _, arg := range genericArgs(unwrap(expression.Fun)) {
				arguments = append(arguments, a.instanceType(file, arg, nil))
			}
			return a.instanceType(symbol.file, resultTypeAt(symbol.fn.Type.Results, resultIndex), instanceParameters(symbol.fn.Type.TypeParams, arguments))
		}
	}
	if id, ok := expression.Fun.(*ast.Ident); ok && (id.Name == "new" || id.Name == "make") && len(expression.Args) >= 1 && resultIndex == 0 {
		if _, shadow := env.get(id.Name); !shadow {
			return a.instanceType(file, expression.Args[0], nil)
		}
	}
	return typeInstance{}
}

func resultTypeAt(fields *ast.FieldList, index int) ast.Expr {
	if fields == nil {
		return nil
	}
	for _, field := range fields.List {
		count := max(1, len(field.Names))
		if index < count {
			return field.Type
		}
		index -= count
	}
	return nil
}

func (a *analyzer) collectionInstance(value typeInstance) *instanceCollection {
	for depth := 0; depth < 32; depth++ {
		if value.container != nil {
			return value.container
		}
		if value.name == "iter.Seq" && len(value.args) == 1 {
			return &instanceCollection{kind: "sequence", value: value.args[0]}
		}
		if value.name == "iter.Seq2" && len(value.args) == 2 {
			return &instanceCollection{kind: "sequence2", key: value.args[0], value: value.args[1]}
		}
		symbol := a.symbols[value.name]
		if symbol == nil || symbol.typ == nil {
			break
		}
		value = a.instanceType(symbol.file, symbol.typ.Type, instanceParameters(symbol.typ.TypeParams, value.args))
	}
	return nil
}

func (a *analyzer) instanceFields(file *sourceFile, fields *ast.FieldList, parameters map[string]typeInstance) []typeInstance {
	var values []typeInstance
	if fields != nil {
		for _, field := range fields.List {
			value := a.instanceType(file, field.Type, parameters)
			for range max(1, len(field.Names)) {
				values = append(values, value)
			}
		}
	}
	return values
}

func (a *analyzer) functionInstance(value typeInstance) *instanceFunction {
	for depth := 0; depth < 32; depth++ {
		if value.callable != nil {
			return value.callable
		}
		symbol := a.symbols[value.name]
		if symbol == nil || symbol.typ == nil {
			break
		}
		value = a.instanceType(symbol.file, symbol.typ.Type, instanceParameters(symbol.typ.TypeParams, value.args))
	}
	return nil
}
