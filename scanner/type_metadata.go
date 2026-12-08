package scanner

import (
	"go/ast"
	"go/token"
	"strings"
)

func (a *analyzer) decorateTypeMetadata() {
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.typ == nil {
			continue
		}
		n := a.nodes[s.id]
		switch s.typ.Type.(type) {
		case *ast.StructType:
			n.Data["surface"] = "struct"
		case *ast.InterfaceType:
			n.Data["surface"] = "interface"
		default:
			n.Data["surface"] = "defined"
		}
		if s.typ.Assign.IsValid() {
			n.Data["surface"] = "alias"
		}
		if st, ok := s.typ.Type.(*ast.StructType); ok {
			embedded := []string{}
			for _, field := range st.Fields.List {
				if len(field.Names) == 0 {
					target := a.typeName(s.file, field.Type)
					embedded = append(embedded, target)
					if t := a.symbols[target]; t != nil {
						a.edge(s.id, t.id, "embeds", "embeds")
					}
				}
			}
			n.Data["embedded"] = embedded
		}
	}
	for _, f := range a.files {
		for _, decl := range f.tree.Decls {
			g, ok := decl.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			typ := ""
			for _, sp := range g.Specs {
				v, ok := sp.(*ast.ValueSpec)
				if !ok {
					continue
				}
				if v.Type != nil {
					typ = a.typeName(f, v.Type)
				} else if len(v.Values) > 0 {
					if call, ok := v.Values[0].(*ast.CallExpr); ok {
						typ = a.typeName(f, call.Fun)
					}
				}
				s := a.symbols[typ]
				if s == nil || s.typ == nil {
					continue
				}
				switch s.typ.Type.(type) {
				case *ast.Ident:
				default:
					continue
				}
				n := a.nodes[s.id]
				n.Type = "enum"
				n.Data["surface"] = "defined"
				cases, _ := n.Data["cases"].([]any)
				for i, name := range v.Names {
					var value any
					if i < len(v.Values) {
						if str, ok := literalString(v.Values[i]); ok {
							value = str
						} else if num, ok := a.nativeNumber(f, v.Values[i], 0); ok {
							value = num
						} else {
							value = exprText(v.Values[i])
						}
					}
					cases = append(cases, mapData("name", name.Name, "value", value))
				}
				n.Data["cases"] = cases
			}
		}
	}
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.typ == nil {
			continue
		}
		if _, isInterface := a.interfaceMethods(s); isInterface {
			continue
		}
		interfaces := []string{}
		for _, other := range a.symbolNames() {
			iface := a.symbols[other]
			if iface.typ == nil {
				continue
			}
			if _, ok := a.interfaceMethods(iface); !ok {
				continue
			}
			if a.nativeImplements(s, iface) {
				interfaces = append(interfaces, iface.name)
				a.edge(s.id, iface.id, "implements", "implements")
			}
		}
		a.nodes[s.id].Data["implements"] = interfaces
	}
}

func (a *analyzer) decorateMorphs() {
	registered := map[string]bool{}
	for _, f := range a.files {
		ast.Inspect(f.tree, func(node ast.Node) bool {
			lit, ok := node.(*ast.CompositeLit)
			if !ok || a.typeName(f, lit.Type) != "go.laravel.com.Options" {
				return true
			}
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok || key.Name != "Morphs" {
					continue
				}
				list, ok := kv.Value.(*ast.CompositeLit)
				if !ok {
					a.diag("dynamic-morphs", f.rel, a.line(kv), "Polymorphic model registration is computed")
					continue
				}
				for _, value := range list.Elts {
					name := a.exprType(f, value, newScope(nil))
					if name != "" {
						registered[name] = true
					}
				}
			}
			return true
		})
	}
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.kind != "model" || s.typ == nil {
			continue
		}
		n := a.nodes[s.id]
		erd, ok := n.Data["erd"].(map[string]any)
		if !ok {
			continue
		}
		alias := snake(s.typ.Name.Name)
		if v, ok := a.constantMethod(s.name, "MorphName"); ok {
			alias = v
		} else if member, found := a.promotedSelector(s.name, "MorphName", s.file.pkg); found && member.method != nil {
			alias = ""
			a.diag("dynamic-morph-alias", s.file.rel, a.line(member.method.fn), "MorphName is computed; the persisted discriminator is unknown")
		}
		erd["morphAlias"] = alias
		erd["morphRegistered"] = registered[name]
		erd["morphAliasMissing"] = false
		st, ok := s.typ.Type.(*ast.StructType)
		if !ok {
			continue
		}
		for _, field := range st.Fields.List {
			if !strings.HasPrefix(tags(field).Get("model"), "morph_to,") && tags(field).Get("model") != "morph_to" {
				continue
			}
			iface := a.symbols[a.typeName(s.file, field.Type)]
			if iface == nil || iface.typ == nil {
				continue
			}
			if _, ok := a.interfaceMethods(iface); !ok {
				continue
			}
			for _, candidateName := range a.symbolNames() {
				candidate := a.symbols[candidateName]
				if candidate.kind != "model" || candidate.typ == nil {
					continue
				}
				if !a.nativeImplements(candidate, iface) {
					continue
				}
				if registered[candidate.name] {
					a.edge(s.id, candidate.id, "morphTo", "model-relationship")
				} else {
					a.diag("unregistered-morph", s.file.rel, a.line(field), candidate.name+" implements "+iface.name+" but is not declared in Options.Morphs")
				}
			}
		}
	}
}
