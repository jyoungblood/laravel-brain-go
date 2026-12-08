package scanner

import (
	"fmt"
	"go/ast"
)

// Parser declaration identity distinguishes function-local types from package
// declarations and from same-spelled locals in another lexical block. Record
// every identity before resolving fields so forward references stay stable.
func (a *analyzer) inventoryTypeDeclarations() {
	a.typeDeclarations = map[*ast.TypeSpec]string{}
	topLevel := map[*ast.TypeSpec]bool{}
	for _, file := range a.files {
		for _, declaration := range file.tree.Decls {
			if group, ok := declaration.(*ast.GenDecl); ok {
				for _, spec := range group.Specs {
					if typ, ok := spec.(*ast.TypeSpec); ok {
						topLevel[typ] = true
					}
				}
			}
		}
		ast.Inspect(file.tree, func(node ast.Node) bool {
			declaration, ok := node.(*ast.TypeSpec)
			if !ok {
				return true
			}
			name := file.pkg + "." + declaration.Name.Name
			if !topLevel[declaration] {
				position := a.fset.PositionFor(declaration.Pos(), false)
				name += fmt.Sprintf("@%s:%d:%d", file.rel, position.Line, position.Column)
			}
			a.typeDeclarations[declaration] = name
			return true
		})
	}
	for _, file := range a.files {
		ast.Inspect(file.tree, func(node ast.Node) bool {
			declaration, ok := node.(*ast.TypeSpec)
			if !ok {
				return true
			}
			name := a.typeDeclarations[declaration]
			kind := "service"
			switch declaration.Type.(type) {
			case *ast.InterfaceType:
				kind = "interface"
			case *ast.StructType:
				if topLevel[declaration] {
					kind = a.typeKind(file.rel)
				}
			}
			value := &symbol{name: name, id: "type::" + name, kind: kind, file: file, decl: declaration, typ: declaration, fields: map[string]string{}}
			if structure, ok := declaration.Type.(*ast.StructType); ok {
				for _, field := range structure.Fields.List {
					for _, name := range field.Names {
						value.fields[name.Name] = a.typeName(file, field.Type)
					}
				}
			}
			a.symbols[name] = value
			return true
		})
	}
}
