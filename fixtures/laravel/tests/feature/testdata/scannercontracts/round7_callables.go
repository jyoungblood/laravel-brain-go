package scannercontracts

func Round7LiteralVar() string {
	var selected = func() string { return CapturedFirst() }
	return selected()
}
func Round7ParenthesizedLiteral() string {
	selected := (func() string { return CapturedSecond() })
	alias := selected
	return alias()
}
func Round7ParenthesizedImmediate() string {
	return (func() string { return CapturedSecond() })()
}
func Round7PointerCall() string {
	selected := CapturedFirst
	pointer := &selected
	*pointer = CapturedSecond
	return selected()
}
func Round7PointerDereference() string {
	selected := CapturedFirst
	pointer := &selected
	*pointer = CapturedSecond
	return (*pointer)()
}
func Round7CopiedBeforePointerWrite() string {
	selected := CapturedFirst
	copied := selected
	pointer := &selected
	*pointer = CapturedSecond
	return copied()
}

func Round7FutureParenthesizedClosure() string {
	selected := CapturedFirst
	callback := func() string { return selected() }
	selected = (func() string { return CapturedSecond() })
	return callback()
}
func Round7UnusedLiteral() { var unused = (func() string { return CapturedSecond() }); _ = unused }
