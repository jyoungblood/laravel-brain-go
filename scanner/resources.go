package scanner

import (
	"go/ast"
)

func (r *runner) resources(call *ast.CallExpr, env *scope) {
	pkg, method, _ := r.a.callRoot(r.file, call, env)
	if pkg != "go.laravel.com/web" || (method != "JSON" && method != "Created") || len(call.Args) == 0 {
		return
	}
	a := r.a
	value := call.Args[0]
	name := a.exprType(r.file, value, env)
	if s := a.symbols[name]; s != nil && s.typ != nil {
		a.serializeType(s, map[string]bool{})
		a.edge(r.id, s.id, "serializes", "uses-resource")
		return
	}
	id := "resource::response::" + r.id
	data := a.sourceData(r.file, call, id)
	data["payloadKeys"] = []any{}
	data["serialization"] = mapData("format", "json", "sourceOnly", true, "payloadUnknown", true)
	n := a.addNode(id, "resource", "JSON response", data)
	a.edge(r.id, id, "returns", "uses-resource")
	if lit, ok := value.(*ast.CompositeLit); ok {
		if _, ok := lit.Type.(*ast.MapType); ok {
			rows := a.payloadRows(r.file, lit, env)
			prior, _ := n.Data["payloadKeys"].([]any)
			n.Data["payloadKeys"] = append(prior, rows...)
			n.Data["serialization"] = mapData("format", "json", "sourceOnly", true, "payloadUnknown", false)
			for _, elt := range lit.Elts {
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					a.resourceValue(id, r.file, kv.Value, env, map[string]bool{})
				}
			}
		}
	}
}
func (a *analyzer) payloadRows(f *sourceFile, lit *ast.CompositeLit, env *scope) []any {
	rows := []any{}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, known := a.stringValue(f, kv.Key, env)
		if !known {
			key = exprText(kv.Key)
		}
		rows = append(rows, mapData("key", key, "value", exprText(kv.Value), "computed", !known))
	}
	return rows
}
func (a *analyzer) resourceValue(from string, f *sourceFile, e ast.Expr, env *scope, seen map[string]bool) {
	name := a.exprType(f, e, env)
	if target := a.symbols[name]; target != nil && target.typ != nil {
		a.serializeType(target, seen)
		if from != target.id {
			a.edge(from, target.id, "composes", "resource-to-resource")
		}
	}
	if lit, ok := e.(*ast.CompositeLit); ok {
		for _, elt := range lit.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				a.resourceValue(from, f, kv.Value, env, seen)
			}
		}
	}
}
func (a *analyzer) serializeType(s *symbol, seen map[string]bool) {
	if seen[s.name] {
		return
	}
	seen[s.name] = true
	defer delete(seen, s.name)
	n := a.nodes[s.id]
	if s.kind == "service" {
		s.kind = "resource"
		n.Type = "resource"
	}
	if n.Type != "resource" && n.Type != "model" {
		return
	}
	rows := []any{}
	serialization := mapData("format", "json", "sourceOnly", true, "payloadUnknown", false)
	member, _ := a.promotedSelector(s.name, "MarshalJSON", s.file.pkg)
	if method := member.method; a.isByteErrorMarshaler(method) && method.fn.Body != nil {
		serialization["custom"] = true
		serialization["payloadUnknown"] = true
		a.edge(s.id, method.id, "MarshalJSON", "serializes-with")
		returns := []*ast.ReturnStmt{}
		ast.Inspect(method.fn.Body, func(node ast.Node) bool {
			if _, nested := node.(*ast.FuncLit); nested {
				return false
			}
			if ret, ok := node.(*ast.ReturnStmt); ok {
				returns = append(returns, ret)
			}
			return true
		})
		knownReturns := 0
		for _, ret := range returns {
			if len(ret.Results) != 1 {
				continue
			}
			call, ok := ret.Results[0].(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				continue
			}
			pkg, verb, _ := a.callRoot(method.file, call, a.functionScope(method))
			if pkg == "encoding/json" && verb == "Marshal" {
				if lit, ok := call.Args[0].(*ast.CompositeLit); ok {
					if _, ok := lit.Type.(*ast.MapType); ok {
						rows = append(rows, a.payloadRows(method.file, lit, a.functionScope(method))...)
						knownReturns++
						for _, elt := range lit.Elts {
							if kv, ok := elt.(*ast.KeyValueExpr); ok {
								a.resourceValue(s.id, method.file, kv.Value, a.functionScope(method), seen)
							}
						}
					}
				}
			}
		}
		serialization["payloadUnknown"] = len(returns) == 0 || knownReturns != len(returns)
		// A type node is shared by value, pointer, collection and nested uses.
		// Pointer-only methods depend on addressability at each encoding site;
		// retain possible default keys but never claim one exhaustive shape.
		if _, pointer := method.fn.Recv.List[0].Type.(*ast.StarExpr); pointer {
			serialization["receiverDependent"] = true
			serialization["payloadUnknown"] = true
			defaults, _ := a.standardJSONPayload(s, seen)
			rows = append(defaults, rows...)
			for _, row := range rows {
				row.(map[string]any)["conditional"] = true
			}
		}
		n.Data["payloadKeys"] = rows
		n.Data["serialization"] = serialization
		return
	}
	// encoding/json falls back to encoding.TextMarshaler before reflecting
	// struct fields. Its bytes become a JSON string, never object keys.
	textMember, _ := a.promotedSelector(s.name, "MarshalText", s.file.pkg)
	if method := textMember.method; a.isByteErrorMarshaler(method) {
		serialization["custom"] = true
		serialization["customMethod"] = "MarshalText"
		serialization["shape"] = "string"
		serialization["payloadUnknown"] = true
		a.edge(s.id, method.id, "MarshalText", "serializes-with")
		if _, pointer := method.fn.Recv.List[0].Type.(*ast.StarExpr); pointer {
			serialization["receiverDependent"] = true
			serialization["shape"] = "receiver-dependent"
			rows, _ = a.standardJSONPayload(s, seen)
			for _, row := range rows {
				row.(map[string]any)["conditional"] = true
			}
		}
		n.Data["payloadKeys"] = rows
		n.Data["serialization"] = serialization
		return
	}
	rows, unknown := a.standardJSONPayload(s, seen)
	serialization["payloadUnknown"] = unknown
	n.Data["payloadKeys"] = rows
	n.Data["serialization"] = serialization
}
func (a *analyzer) standardJSONPayload(s *symbol, seen map[string]bool) ([]any, bool) {
	rows := []any{}
	fields, embedded, unknown := a.jsonFields(s, 0, map[string]bool{})
	for _, target := range embedded {
		if target.id != s.id {
			a.serializeType(target, seen)
			a.edge(s.id, target.id, "embeds JSON fields", "resource-to-resource")
		}
	}
	for _, field := range dominantJSONFields(fields) {
		rows = append(rows, mapData("key", field.key, "value", field.name, "conditional", field.conditional))
		if target := field.target; target != nil && target.typ != nil && target.id != s.id {
			a.serializeType(target, seen)
			a.edge(s.id, target.id, "composes", "resource-to-resource")
		}
	}
	return rows, unknown
}
