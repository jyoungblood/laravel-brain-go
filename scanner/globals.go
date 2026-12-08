package scanner

import "sort"

func (a *analyzer) inferGlobals() {
	names := make([]string, 0, len(a.globals))
	for name := range a.globals {
		names = append(names, name)
	}
	sort.Strings(names)
	// Static Go types are stable even when the stored value changes. A bounded
	// fixed point handles aliases without following recursive initializers forever.
	for pass := 0; pass < 32; pass++ {
		changed := false
		for _, name := range names {
			b := a.globals[name]
			if b.typ == "" && b.expr != nil {
				typ := a.exprType(b.file, b.expr, newScope(nil))
				if typ != "" {
					b.typ = typ
					a.globals[name] = b
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	for _, name := range names {
		b := a.globals[name]
		if b.expr == nil {
			continue
		}
		resolved := a.resolve(b.file, b.expr, newScope(nil))
		if s := a.symbols[resolved]; s != nil && s.fn != nil {
			b.candidates = []string{resolved}
			b.uncertain = true
			a.globals[name] = b
		}
	}
}
