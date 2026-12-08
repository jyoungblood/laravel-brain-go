package scanner

import (
	"go/ast"
	"strings"
	"unicode"
)

type jsonField struct {
	key, name           string
	depth               int
	tagged, conditional bool
	target              *symbol
}

// encoding/json chooses the shallowest field with a name. At equal depth a
// single tagged field wins; otherwise conflicting fields are all omitted.
// Keep declaration order for the remaining fields, matching the runtime.
func dominantJSONFields(fields []jsonField) []jsonField {
	groups := map[string][]int{}
	for i, field := range fields {
		groups[field.key] = append(groups[field.key], i)
	}
	selected := map[int]bool{}
	for _, indices := range groups {
		depth := fields[indices[0]].depth
		for _, i := range indices {
			if fields[i].depth < depth {
				depth = fields[i].depth
			}
		}
		var candidates, tagged []int
		for _, i := range indices {
			if fields[i].depth != depth {
				continue
			}
			candidates = append(candidates, i)
			if fields[i].tagged {
				tagged = append(tagged, i)
			}
		}
		if len(tagged) > 0 {
			candidates = tagged
		}
		if len(candidates) == 1 {
			selected[candidates[0]] = true
		}
	}
	var out []jsonField
	for i, field := range fields {
		if selected[i] {
			out = append(out, field)
		}
	}
	return out
}

func validJSONTag(name string) bool {
	if name == "" {
		return false
	}
	for _, c := range name {
		if !strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", c) && !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			return false
		}
	}
	return true
}

func (a *analyzer) jsonFields(s *symbol, depth int, path map[string]bool) (fields []jsonField, embeds []*symbol, unknown bool) {
	if path[s.name] {
		return nil, nil, false
	}
	path[s.name] = true
	defer delete(path, s.name)
	st, ok := s.typ.Type.(*ast.StructType)
	if !ok {
		return nil, nil, true
	}
	for _, field := range st.Fields.List {
		tag := strings.Split(tags(field).Get("json"), ",")
		if tag[0] == "-" {
			continue
		}
		name := tag[0]
		if !validJSONTag(name) {
			name = ""
		}
		target := a.symbols[a.unaliasType(a.typeName(s.file, field.Type))]
		names := field.Names
		if len(names) == 0 {
			if target != nil && target.typ != nil {
				if _, isStruct := target.typ.Type.(*ast.StructType); isStruct && name == "" {
					nested, nestedEmbeds, unresolved := a.jsonFields(target, depth+1, path)
					_, shape := a.jsonAliasType(s.file, field.Type, 0)
					if _, pointer := shape.(*ast.StarExpr); pointer {
						for i := range nested {
							nested[i].conditional = true
						}
					}
					fields = append(fields, nested...)
					embeds = append(embeds, target)
					embeds = append(embeds, nestedEmbeds...)
					unknown = unknown || unresolved
					continue
				}
			}
			switch typ := baseType(field.Type).(type) {
			case *ast.Ident:
				names = []*ast.Ident{typ}
			case *ast.SelectorExpr:
				names = []*ast.Ident{typ.Sel}
			}
			if target == nil && name == "" {
				unknown = true
			}
		}
		for _, identifier := range names {
			if !ast.IsExported(identifier.Name) {
				// An unexported embedded struct can still expose exported fields,
				// including under an explicit JSON name.
				if len(field.Names) > 0 || target == nil || target.typ == nil {
					continue
				}
				if _, ok := target.typ.Type.(*ast.StructType); !ok {
					continue
				}
			}
			key := name
			if key == "" {
				key = identifier.Name
			}
			conditional := false
			for _, option := range tag[1:] {
				conditional = conditional || option == "omitempty" || option == "omitzero"
			}
			fields = append(fields, jsonField{key: key, name: identifier.Name, depth: depth, tagged: name != "", conditional: conditional, target: target})
		}
	}
	return fields, embeds, unknown
}

// Follow only true type aliases. Named types do not inherit a marshaling method
// signature merely because their underlying representation is []byte or error.
func (a *analyzer) jsonAliasType(file *sourceFile, expr ast.Expr, depth int) (*sourceFile, ast.Expr) {
	if depth > 32 {
		return file, expr
	}
	switch expr.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if symbol := a.symbols[a.typeName(file, expr)]; symbol != nil && symbol.typ != nil && symbol.typ.Assign.IsValid() {
			return a.jsonAliasType(symbol.file, symbol.typ.Type, depth+1)
		}
	}
	return file, expr
}
func (a *analyzer) isByteErrorMarshaler(method *symbol) bool {
	if method == nil || method.fn == nil || method.fn.Type.Params.NumFields() != 0 || method.fn.Type.Results.NumFields() != 2 {
		return false
	}
	var results []ast.Expr
	for _, field := range method.fn.Type.Results.List {
		count := len(field.Names)
		if count == 0 {
			count = 1
		}
		for range count {
			results = append(results, field.Type)
		}
	}
	file, first := a.jsonAliasType(method.file, results[0], 0)
	bytes, ok := first.(*ast.ArrayType)
	if !ok || bytes.Len != nil {
		return false
	}
	bytefile, element := a.jsonAliasType(file, bytes.Elt, 0)
	name, ok := element.(*ast.Ident)
	if !ok || (name.Name != "byte" && name.Name != "uint8") || a.symbols[bytefile.pkg+"."+name.Name] != nil {
		return false
	}
	errorfile, last := a.jsonAliasType(method.file, results[1], 0)
	errname, ok := last.(*ast.Ident)
	return ok && errname.Name == "error" && a.symbols[errorfile.pkg+".error"] == nil
}
