package scanner

import (
	"go/ast"
	"strings"
)

func (a *analyzer) decorateMembers() {
	invoked := map[string]bool{}
	for _, edge := range a.edges {
		switch edge.Type {
		case "calls", "route-to-action", "callback", "event-to-listener", "job-to-action", "command-to-action", "schedule-to-action", "channel-to-action", "policy", "serializes-with":
			invoked[edge.Target] = true
		}
	}
	byOwner := map[string][]any{}
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.fn == nil {
			continue
		}
		params := []any{}
		if s.fn.Type.Params != nil {
			for _, f := range s.fn.Type.Params.List {
				typ := a.typeSignature(s.file, f.Type)
				if len(f.Names) == 0 {
					params = append(params, mapData("name", "", "type", typ))
				} else {
					for _, name := range f.Names {
						params = append(params, mapData("name", name.Name, "type", typ))
					}
				}
			}
		}
		returns := a.signatureTypes(s.file, s.fn.Type.Results)
		returnType := strings.Join(returns, ", ")
		if len(returns) > 1 {
			returnType = "(" + returnType + ")"
		}
		visibility := "private"
		if ast.IsExported(s.fn.Name.Name) {
			visibility = "public"
		}
		member := mapData("name", s.fn.Name.Name, "kind", "method", "visibility", visibility, "static", false, "params", params, "returnType", returnType, "invoked", invoked[s.id], "line", a.line(s.fn), "startLine", a.line(s.fn), "endLine", a.endLine(s.fn))
		a.nodes[s.id].Data["params"] = params
		a.nodes[s.id].Data["returnType"] = returnType
		if s.owner != "" {
			byOwner[s.owner] = append(byOwner[s.owner], member)
		}
	}
	for name, members := range byOwner {
		if owner := a.symbols[name]; owner != nil {
			a.nodes[owner.id].Data["members"] = members
		}
		for _, s := range a.symbols {
			if s.owner == name {
				a.nodes[s.id].Data["members"] = members
				a.nodes[s.id].Data["owner"] = name
			}
		}
	}
}
