package scanner

type promotedMember struct {
	method    *symbol
	fieldType string
}

// Graph-facing selector lookup shares the instantiated selector rules. Graph
// identities name declarations even when a caller uses concrete type arguments.
func (a *analyzer) promotedSelector(typ, name, accessPackage string) (promotedMember, bool) {
	member, ok := a.instanceSelector(typeInstance{name: typ}, name, accessPackage)
	return promotedMember{method: member.method, fieldType: member.field.name}, ok
}
