package scanner

// decorateMethodTargets preserves Go's selector rules for the viewer's
// owner-and-method requests. A promoted method identifies its declaring symbol;
// ambiguous diamonds and fields that hide methods deliberately have no target.
func (a *analyzer) decorateMethodTargets() {
	declared := map[string][]string{}
	for _, symbol := range a.symbols {
		if symbol.fn != nil && symbol.owner != "" {
			declared[symbol.owner] = append(declared[symbol.owner], symbol.fn.Name.Name)
		}
	}
	for _, symbol := range a.symbols {
		if symbol.typ == nil {
			continue
		}
		names := map[string]bool{}
		seen := map[string]bool{}
		var collect func(string, int)
		collect = func(name string, depth int) {
			if seen[name] || depth >= 32 {
				return
			}
			seen[name] = true
			for _, method := range declared[name] {
				names[method] = true
			}
			candidate := a.symbols[name]
			if candidate == nil || candidate.typ == nil {
				return
			}
			if candidate.typ.Assign.IsValid() {
				collect(a.typeName(candidate.file, candidate.typ.Type), depth+1)
			} else if owner, structure, _ := a.instanceStructure(typeInstance{name: name}); structure != nil {
				// Defined types keep their underlying struct's embedded fields,
				// but not methods declared on the underlying named type itself.
				for _, field := range structure.Fields.List {
					if len(field.Names) == 0 {
						collect(a.typeName(owner.file, field.Type), depth+1)
					}
				}
			}
		}
		collect(symbol.name, 0)
		targets := map[string]string{}
		for name := range names {
			if member, ok := a.promotedSelector(symbol.name, name, symbol.file.pkg); ok && member.method != nil {
				targets[name] = member.method.id
			}
		}
		if len(targets) > 0 {
			a.nodes[symbol.id].Data["methodTargets"] = targets
		}
	}
}
