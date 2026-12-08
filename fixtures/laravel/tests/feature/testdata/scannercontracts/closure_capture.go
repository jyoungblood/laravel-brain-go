package scannercontracts

func CapturedFirst() string  { return "first" }
func CapturedSecond() string { return "second" }

func InvokeCapturedLater() string {
	selected := CapturedFirst
	callback := func() string { return selected() }
	selected = CapturedSecond
	return callback()
}

func InvokeCapturedStable() string {
	selected := CapturedFirst
	callback := func() string { return selected() }
	return callback()
}

func InvokeCapturedThroughEarlierClosure() string {
	selected := CapturedFirst
	mutate := func() { selected = CapturedSecond }
	callback := func() string { return selected() }
	mutate()
	return callback()
}

func InvokeCapturedWithShadow() string {
	selected := CapturedFirst
	callback := func() string { return selected() }
	{
		selected := CapturedSecond
		_ = selected
	}
	return callback()
}

func InvokeCapturedThroughPointer() string {
	selected := CapturedFirst
	pointer := &selected
	callback := func() string { return selected() }
	*pointer = CapturedSecond
	return callback()
}

func CaptureLoopValues() []string {
	var callbacks []func() string
	for index, selected := 0, CapturedFirst; index < 2; index, selected = index+1, CapturedSecond {
		callbacks = append(callbacks, func() string { return selected() })
	}
	return []string{callbacks[0](), callbacks[1]()}
}

func InvokeCapturedReplacementClosure() string {
	selected := func() string { return CapturedFirst() }
	callback := func() string { return selected() }
	selected = func() string { return CapturedSecond() }
	return callback()
}

func InvokeCapturedThroughParenthesizedPointer() string {
	selected := CapturedFirst
	pointer := &(selected)
	callback := func() string { return selected() }
	*pointer = CapturedSecond
	return callback()
}

func InvokeCapturedParenthesizedAssignment() string {
	selected := CapturedFirst
	callback := func() string { return selected() }
	(selected) = CapturedSecond
	return callback()
}
