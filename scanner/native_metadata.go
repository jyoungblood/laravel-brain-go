package scanner

import (
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
)

// decorateNativeMetadata adapts Laravel Go's explicit contracts to the
// shared viewer schema. It runs after discovery so dispatched types and
// registered listeners are known, regardless of declaration order.
func (a *analyzer) decorateNativeMetadata() {
	a.nativeRegisteredPrototypes()
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.typ == nil {
			continue
		}
		n := a.nodes[s.id]
		if n.Type == "job" {
			a.nativeJob(s)
		}
		a.nativeValidation(s)
		if n.Type == "model" {
			a.nativeModelHooks(s)
		}
		if n.Type == "event" {
			n.Data["atDispatch"] = false
			if method := a.symbols[s.name+".AtDispatch"]; method != nil {
				if value, ok := a.methodExpr(s.name, "AtDispatch").(*ast.Ident); ok && (value.Name == "true" || value.Name == "false") {
					n.Data["atDispatch"] = value.Name == "true"
				} else {
					n.Data["atDispatch"] = nil
					a.diag("dynamic-event-deferral", method.file.rel, a.line(method.fn), "AtDispatch computes whether listeners run before commit")
				}
			}
			a.nativeBroadcast(s)
		}
	}
	a.nativeModelListeners()
	a.nativeInterfaceListeners()
	a.nativeValidationCalls()
	a.nativeSchedules()
	a.nativeTransactions()
	// Keep lifecycle detail objects separate: data.broadcast is a metadata
	// object, whereas data.event.broadcast is the event's boolean flag.
	for _, n := range a.nodes {
		if regions, ok := n.Data["regions"].([]any); ok {
			for _, raw := range regions {
				if region, ok := raw.(map[string]any); ok {
					if position, ok := region["index"]; ok {
						region["position"] = position
					}
				}
			}
		}
		switch n.Type {
		case "event":
			a.eventDefaults(n.Data)
			count := 0
			immediate := false
			atDispatch, timingKnown := n.Data["atDispatch"].(bool)
			if _, declared := n.Data["atDispatch"]; !declared {
				timingKnown = true
			}
			for _, e := range a.edges {
				if e.Source == n.ID && e.Type == "event-to-listener" {
					count++
					if listener := a.nodes[e.Target]; listener.Data["queued"] != true && (atDispatch || listener.Data["deferred"] == false) {
						immediate = true
					}
				}
			}
			n.Data["listenerCount"] = count
			n.Data["orphan"] = count == 0
			n.Data["observableBeforeCommit"] = immediate
			n.Data["deferred"] = !atDispatch && !immediate
			if !timingKnown && !immediate {
				if count > 0 {
					n.Data["observableBeforeCommit"] = nil
				}
				n.Data["deferred"] = nil
			}
			n.Data["event"] = pickMetadata(n.Data, "fqcn", "file", "deferred", "properties", "listenerCount", "orphan", "observableBeforeCommit")
			event := n.Data["event"].(map[string]any)
			broadcast, ok := n.Data["broadcasts"].(map[string]any)
			event["broadcast"] = ok
			if ok {
				n.Data["broadcast"] = broadcast
			} else {
				delete(n.Data, "broadcast")
			}
		case "listener":
			n.Data["listener"] = pickMetadata(n.Data, "queued", "deferred")
		case "job":
			if n.Data["nativeJobDeclared"] != true {
				delete(n.Data, "job")
				continue
			}
			n.Data["job"] = pickMetadata(n.Data, "queued", "tries", "timeout", "backoff", "maxExceptions", "unique", "uniqueUntilProcessing", "uniqueFor", "encrypted", "afterCommit", "batchable", "middleware", "dynamic", "retryFor", "maxErrors", "debounceFor", "maxWait", "failWhenMissingModels", "backoffSchedule", "queue")
		case "schedule":
			modifiers, _ := n.Data["modifiers"].([]string)
			if modifiers == nil {
				modifiers = []string{}
			}
			if len(modifiers) == 0 && n.Data["withoutOverlapping"] == true {
				modifiers = append(modifiers, "withoutOverlapping")
			}
			if len(modifiers) == 0 && n.Data["onOneRunner"] == true {
				modifiers = append(modifiers, "onOneRunner")
			}
			n.Data["schedule"] = mapData("type", n.Data["type"], "target", n.Data["name"], "cadence", n.Data["expression"], "timezone", n.Data["timezone"], "modifiers", modifiers)
		}
	}
}

func pickMetadata(data map[string]any, keys ...string) map[string]any {
	result := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := data[key]; ok {
			result[key] = value
		}
	}
	return result
}

func (a *analyzer) nativeJob(s *symbol) {
	data := a.nodes[s.id].Data
	data["nativeJobDeclared"] = a.symbols[s.name+".JobOptions"] != nil || a.symbols[s.name+".Middleware"] != nil || a.symbols[s.name+".DebounceID"] != nil
	// UniqueID alone does not enable uniqueness. The worker reads queue.Options.
	data["tries"] = float64(1)
	data["timeout"] = float64(60)
	data["backoff"] = float64(0)
	data["maxExceptions"] = nil
	data["unique"] = false
	data["uniqueUntilProcessing"] = false
	data["uniqueFor"] = nil
	data["encrypted"] = false
	data["afterCommit"] = true
	data["batchable"] = true
	data["middleware"] = []string{}
	data["dynamic"] = []string{}
	data["queue"] = nil
	data["backoffSchedule"] = []float64{}
	data["configurationSource"] = "go.laravel.com/queue.Options"
	if a.laravelVersion != "" {
		data["configurationSource"] = "go.laravel.com/queue.Options (" + a.laravelVersion + ")"
	}
	optionMethod := a.symbols[s.name+".JobOptions"]
	if optionMethod != nil {
		literal, ok := a.methodExpr(s.name, "JobOptions").(*ast.CompositeLit)
		if !ok || a.typeName(optionMethod.file, literal.Type) != "go.laravel.com/queue.Options" {
			data["dynamic"] = append(data["dynamic"].([]string), "JobOptions")
			data["unique"] = nil
			data["tries"] = nil
			data["timeout"] = nil
			data["backoff"] = nil
			a.diag("dynamic-job-options", s.file.rel, a.line(optionMethod.decl), "JobOptions is computed; runtime queue options are unknown")
		} else {
			fields := map[string]string{"UniqueFor": "uniqueFor", "Tries": "tries", "Timeout": "timeout", "RetryFor": "retryFor", "MaxErrors": "maxErrors", "DebounceFor": "debounceFor", "MaxWait": "maxWait"}
			for _, element := range literal.Elts {
				kv, ok := element.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok {
					continue
				}
				if field, ok := fields[key.Name]; ok {
					if value, known := a.nativeNumber(optionMethod.file, kv.Value, 0); known {
						if field != "tries" && field != "maxErrors" {
							value /= 1e9
						}
						if value != 0 || field != "tries" && field != "timeout" {
							data[field] = value
						}
						if field == "maxErrors" {
							data["maxExceptions"] = value
						}
					} else {
						data[field] = nil
						data["dynamic"] = append(data["dynamic"].([]string), key.Name)
					}
					continue
				}
				switch key.Name {
				case "Unique":
					if value, ok := kv.Value.(*ast.Ident); ok && (value.Name == "true" || value.Name == "false") {
						data["unique"] = value.Name == "true"
					} else {
						data["unique"] = nil
						data["dynamic"] = append(data["dynamic"].([]string), key.Name)
					}
				case "Queue":
					if value, known := a.stringValue(optionMethod.file, kv.Value, a.functionScope(optionMethod)); known {
						data["queue"] = value
					} else {
						data["dynamic"] = append(data["dynamic"].([]string), "Queue")
					}
				case "Backoff":
					values := []float64{}
					known := true
					if list, ok := kv.Value.(*ast.CompositeLit); ok {
						for _, element := range list.Elts {
							if value, ok := a.nativeNumber(optionMethod.file, element, 0); ok {
								values = append(values, value/1e9)
							} else {
								known = false
							}
						}
					} else {
						known = false
					}
					if known {
						data["backoffSchedule"] = values
						if len(values) > 0 {
							data["backoff"] = values[0]
						}
					} else {
						data["backoff"] = nil
						data["dynamic"] = append(data["dynamic"].([]string), "Backoff")
					}
				case "FailWhenMissingModels":
					if value, ok := kv.Value.(*ast.Ident); ok && (value.Name == "true" || value.Name == "false") {
						data["failWhenMissingModels"] = value.Name == "true"
					} else {
						data["dynamic"] = append(data["dynamic"].([]string), key.Name)
					}
				}
			}
		}
	}
	// A positive duration implies uniqueness regardless of field order.
	if ttl, ok := data["uniqueFor"].(float64); ok && ttl > 0 {
		data["unique"] = true
	} else if data["unique"] != true && slices.Contains(data["dynamic"].([]string), "UniqueFor") {
		data["unique"] = nil
	}
	if m := a.symbols[s.name+".Middleware"]; m != nil {
		if list, ok := a.methodExpr(s.name, "Middleware").(*ast.CompositeLit); ok {
			names := []string{}
			for _, e := range list.Elts {
				names = append(names, nativeMiddlewareName(e))
			}
			data["middleware"] = names
		} else {
			data["dynamic"] = append(data["dynamic"].([]string), "Middleware")
		}
	}
	if m := a.symbols[s.name+".DebounceID"]; m != nil {
		data["debounced"] = true
	}
}

func nativeMiddlewareName(expr ast.Expr) string {
	if call, ok := expr.(*ast.CallExpr); ok {
		return nativeMiddlewareName(call.Fun)
	}
	if selector, ok := expr.(*ast.SelectorExpr); ok {
		if _, configured := selector.X.(*ast.CallExpr); configured {
			return nativeMiddlewareName(selector.X)
		}
	}
	return exprText(expr)
}

func (a *analyzer) nativeBroadcast(s *symbol) {
	data := a.nodes[s.id].Data
	broadcast, ok := data["broadcasts"].(map[string]any)
	if !ok {
		return
	}
	if value, ok := a.methodExpr(s.name, "BroadcastNow").(*ast.Ident); ok {
		broadcast["queued"] = value.Name != "true"
	}
	if fn := a.symbols[s.name+".BroadcastQueue"]; fn != nil && fn.fn.Body != nil && len(fn.fn.Body.List) == 1 {
		if returned, ok := fn.fn.Body.List[0].(*ast.ReturnStmt); ok && len(returned.Results) == 2 {
			if value, ok := a.stringValue(fn.file, returned.Results[0], a.functionScope(fn)); ok {
				broadcast["connection"] = value
			}
			if value, ok := a.stringValue(fn.file, returned.Results[1], a.functionScope(fn)); ok {
				broadcast["queue"] = value
			}
		}
	}
	if value, ok := a.constantMethod(s.name, "BroadcastVia"); ok {
		broadcast["via"] = value
	}
	if channels, ok := broadcast["channels"].([]any); ok {
		fn := a.symbols[s.name+".BroadcastOn"]
		index := 0
		ast.Inspect(fn.fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			pkg, method, _ := a.callRoot(fn.file, call, a.functionScope(fn))
			if pkg != "go.laravel.com/broadcast" || len(call.Args) == 0 || (method != "Public" && method != "Private" && method != "Presence") {
				return true
			}
			if index >= len(channels) {
				return true
			}
			channel := channels[index].(map[string]any)
			index++
			pattern, readable := a.nativeChannelPattern(fn.file, call.Args[0], a.functionScope(fn))
			known := readable && channelHasLiteralSegment(pattern)
			if readable {
				channel["name"] = pattern
			} else {
				channel["name"] = "{computed}"
			}
			channel["computed"] = !known
			channel["declared"] = false
			if !known {
				channel["expression"] = exprText(call.Args[0])
				return true
			}
			for _, candidate := range a.nodes {
				declared, _ := candidate.Data["name"].(string)
				if candidate.Type == "channel" && candidate.Data["file"] != nil && canonicalChannelPattern(declared) == canonicalChannelPattern(pattern) {
					channel["declared"] = true
					a.edge(s.id, candidate.ID, "broadcasts", "event-to-channel")
				}
			}
			return true
		})
	}
}

func (a *analyzer) nativeValidation(s *symbol) {
	rules := a.symbols[s.name+".Rules"]
	if rules == nil || rules.fn.Body == nil || len(rules.results) != 1 || rules.results[0] != "go.laravel.com/validation.Rules" {
		return
	}
	fields := map[string]string{}
	if st, ok := s.typ.Type.(*ast.StructType); ok {
		for _, field := range st.Fields.List {
			for _, name := range field.Names {
				jsonName := strings.Split(tags(field).Get("json"), ",")[0]
				if jsonName == "" {
					jsonName = name.Name
				}
				fields[name.Name] = jsonName
			}
		}
	}
	collected := []any{}
	ast.Inspect(rules.fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		pkg, method, _ := a.callRoot(rules.file, call, a.functionScope(rules))
		if pkg != "go.laravel.com/validation/rule" || method != "Field" || len(call.Args) < 2 {
			return true
		}
		pointer, ok := unwrap(call.Args[0]).(*ast.SelectorExpr)
		if !ok {
			return true
		}
		field, ok := fields[pointer.Sel.Name]
		if !ok {
			return true
		}
		values := []string{}
		for _, rule := range call.Args[1:] {
			values = append(values, exprText(rule))
		}
		collected = append(collected, mapData("field", field, "rules", strings.Join(values, " | ")))
		return true
	})
	node := a.nodes[s.id]
	node.Type = "validation_request"
	node.Data["validationRules"] = collected
	// A direct validation.For return is readable. Helper-returned or assembled
	// rules are still a real request declaration, but their contents are unknown.
	known := false
	if call, ok := a.methodExpr(s.name, "Rules").(*ast.CallExpr); ok {
		pkg, method, _ := a.callRoot(rules.file, call, a.functionScope(rules))
		known = pkg == "go.laravel.com/validation" && method == "For"
	}
	node.Data["validationRulesKnown"] = known
	if !known {
		node.Data["validationRules"] = nil
		a.diag("dynamic-validation-rules", rules.file.rel, a.line(rules.fn), "Rules method computes its result; validation rows are unknown")
	}
	if authorize := a.symbols[s.name+".Authorize"]; authorize != nil {
		a.edge(s.id, authorize.id, "authorize", "calls")
	}
}

func (a *analyzer) nativeValidationCalls() {
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.fn == nil || s.fn.Body == nil {
			continue
		}
		ast.Inspect(s.fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := baseType(call.Fun).(*ast.SelectorExpr)
			if !ok || !strings.HasPrefix(selector.Sel.Name, "Validate") || a.exprType(s.file, selector.X, a.functionScope(s)) != "go.laravel.com/web.Request" {
				return true
			}
			var target string
			switch selector.Sel.Name {
			case "Validate", "ValidateIn":
				if args := genericArgs(call.Fun); len(args) == 1 {
					target = a.typeName(s.file, args[0])
				}
			case "ValidateInto", "ValidateInInto", "ValidateIntoBag":
				index := 0
				if selector.Sel.Name != "ValidateInto" {
					index = 1 // v0.4 renamed ValidateInInto, keeping the bag first.
				}
				if len(call.Args) > index {
					target = a.inferredArgumentType(s.file, call.Args[index], 0)
				}
			}
			form := a.symbols[target]
			if form == nil || a.nodes[form.id].Type != "validation_request" {
				return true
			}
			a.edge(s.id, form.id, "validates", "validates")
			a.nodes[s.id].Data["validationRules"] = a.nodes[form.id].Data["validationRules"]
			return true
		})
	}
}

func (a *analyzer) nativeModelHooks(s *symbol) {
	hooks := []string{}
	for _, name := range []string{"Creating", "Updating", "Deleting"} {
		hook := a.symbols[s.name+"."+name]
		if hook == nil {
			continue
		}
		hooks = append(hooks, name)
		a.edge(s.id, hook.id, name, "model-hook")
		a.nodes[hook.id].Data["modelHook"] = mapData("model", s.name, "event", name, "withinTransaction", true)
	}
	a.nodes[s.id].Data["hooks"] = hooks
	if alias, ok := a.constantMethod(s.name, "MorphName"); ok {
		if erd, ok := a.nodes[s.id].Data["erd"].(map[string]any); ok {
			erd["morphAlias"] = alias
		}
	}
}

func (a *analyzer) nativeModelListeners() {
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.fn == nil || s.fn.Type.Params == nil || a.nodes[s.id].Data["event"] == nil {
			continue
		}
		for _, parameter := range s.fn.Type.Params.List {
			args := genericArgs(parameter.Type)
			if len(args) != 1 {
				continue
			}
			eventName := a.typeName(s.file, parameter.Type)
			if eventName != "go.laravel.com/model.Created" && eventName != "go.laravel.com/model.Updated" && eventName != "go.laravel.com/model.Deleted" {
				continue
			}
			model := a.symbols[a.typeName(s.file, args[0])]
			if model == nil || model.kind != "model" {
				continue
			}
			id := "event::" + eventName + "[" + model.name + "]"
			data := a.sourceData(s.file, parameter, id)
			data["fqcn"] = eventName + "[" + model.name + "]"
			data["properties"] = []string{"Model"}
			data["nativeModelEvent"] = true
			if strings.HasSuffix(eventName, "Updated") {
				data["properties"] = []string{"Model", "Changes"}
			}
			a.eventDefaults(data)
			a.addNode(id, "event", strings.TrimPrefix(eventName, "go.laravel.com/model.")+"["+model.fnName()+"]", data)
			a.edge(model.id, id, "model lifecycle", "model-event")
			a.edge(id, s.id, "listens", "event-to-listener")
			a.nodes[s.id].Data["observes"] = model.name
		}
	}
}

// A listener of any observes all known dispatched event types. Interface
// implementations must match method signatures, not just their names.
func (a *analyzer) nativeInterfaceListeners() {
	for _, name := range a.symbolNames() {
		listener := a.symbols[name]
		if listener.fn == nil {
			continue
		}
		n := a.nodes[listener.id]
		eventType, _ := n.Data["event"].(string)
		if eventType == "" {
			continue
		}
		iface := a.symbols[eventType]
		if eventType != "any" && (iface == nil || iface.typ == nil) {
			continue
		}
		if eventType != "any" {
			if _, ok := a.interfaceMethods(iface); !ok {
				continue
			}
		}
		for id, e := range a.edges {
			if e.Target == listener.id && e.Type == "event-to-listener" {
				delete(a.edges, id)
			}
		}
		for _, candidateName := range a.symbolNames() {
			candidate := a.symbols[candidateName]
			if candidate.typ == nil || a.nodes[candidate.id].Type != "event" {
				continue
			}
			if eventType == "any" || a.nativeImplements(candidate, iface) {
				a.edge(candidate.id, listener.id, "listens", "event-to-listener")
			}
		}
		if eventType == "any" {
			for _, event := range a.nodes {
				if event.Type == "event" && event.Data["nativeModelEvent"] == true {
					a.edge(event.ID, listener.id, "listens", "event-to-listener")
				}
			}
		}
		n.Data["possibleImplementations"] = true
	}
}

func (a *analyzer) signatureTypes(file *sourceFile, fields *ast.FieldList) []string {
	out := []string{}
	if fields == nil {
		return out
	}
	for _, field := range fields.List {
		count := len(field.Names)
		if count == 0 {
			count = 1
		}
		name := a.typeSignature(file, field.Type)
		for range count {
			out = append(out, name)
		}
	}
	return out
}

// nativeNumber evaluates only bounded numeric constant expressions. Durations
// retain their nanosecond representation until the receiving field converts
// them to seconds; an untyped literal 30 is not thirty seconds.
func (a *analyzer) nativeNumber(file *sourceFile, expr ast.Expr, depth int) (float64, bool) {
	if depth > 16 {
		return 0, false
	}
	switch value := expr.(type) {
	case *ast.BasicLit:
		if value.Kind == token.INT || value.Kind == token.FLOAT {
			n, err := strconv.ParseFloat(strings.ReplaceAll(value.Value, "_", ""), 64)
			return n, err == nil
		}
	case *ast.ParenExpr:
		return a.nativeNumber(file, value.X, depth+1)
	case *ast.UnaryExpr:
		n, ok := a.nativeNumber(file, value.X, depth+1)
		if value.Op == token.SUB {
			return -n, ok
		}
		if value.Op == token.ADD {
			return n, ok
		}
	case *ast.BinaryExpr:
		l, ok := a.nativeNumber(file, value.X, depth+1)
		r, ok2 := a.nativeNumber(file, value.Y, depth+1)
		if !ok || !ok2 {
			return 0, false
		}
		switch value.Op {
		case token.MUL:
			return l * r, true
		case token.ADD:
			return l + r, true
		case token.SUB:
			return l - r, true
		case token.QUO:
			if r != 0 {
				return l / r, true
			}
		}
	case *ast.SelectorExpr:
		if pkg, ok := value.X.(*ast.Ident); ok && file.imports[pkg.Name] == "time" {
			durations := map[string]float64{"Nanosecond": 1, "Microsecond": 1e3, "Millisecond": 1e6, "Second": 1e9, "Minute": 60e9, "Hour": 3600e9}
			n, ok := durations[value.Sel.Name]
			return n, ok
		}
	case *ast.Ident:
		if b, ok := a.globals[file.pkg+"."+value.Name]; ok && b.expr != nil {
			return a.nativeNumber(b.file, b.expr, depth+1)
		}
	}
	return 0, false
}

// A channel pattern preserves property placeholders, never the runtime value.
func (a *analyzer) nativeChannelPattern(file *sourceFile, expr ast.Expr, env *scope) (string, bool) {
	if text, ok := a.stringValue(file, expr, env); ok {
		return text, true
	}
	switch value := expr.(type) {
	case *ast.SelectorExpr:
		if receiver, ok := value.X.(*ast.Ident); ok {
			if binding, ok := env.get(receiver.Name); ok && a.symbols[binding.typ] != nil {
				return "{" + value.Sel.Name + "}", true
			}
		}
	case *ast.BinaryExpr:
		if value.Op == token.ADD {
			left, ok := a.nativeChannelPattern(file, value.X, env)
			right, ok2 := a.nativeChannelPattern(file, value.Y, env)
			return left + right, ok && ok2
		}
	case *ast.CallExpr:
		pkg, method, _ := a.callRoot(file, value, env)
		if pkg == "strconv" && (method == "FormatInt" || method == "FormatUint" || method == "Itoa") && len(value.Args) > 0 {
			return a.nativeChannelPattern(file, value.Args[0], env)
		}
		if pkg != "fmt" || method != "Sprintf" || len(value.Args) == 0 {
			return "", false
		}
		format, ok := a.stringValue(file, value.Args[0], env)
		if !ok {
			return "", false
		}
		var out strings.Builder
		arg := 1
		for i := 0; i < len(format); i++ {
			if format[i] != '%' {
				out.WriteByte(format[i])
				continue
			}
			i++
			if i >= len(format) {
				return "", false
			}
			if format[i] == '%' {
				out.WriteByte('%')
				continue
			}
			if !strings.ContainsRune("sdv", rune(format[i])) || arg >= len(value.Args) {
				return "", false
			}
			replacement, ok := a.nativeChannelPattern(file, value.Args[arg], env)
			if !ok {
				return "", false
			}
			out.WriteString(replacement)
			arg++
		}
		if arg != len(value.Args) {
			return "", false
		}
		return out.String(), true
	}
	return "", false
}

func canonicalChannelPattern(pattern string) string {
	var out strings.Builder
	inside := false
	for _, c := range pattern {
		if c == '{' {
			inside = true
			out.WriteString("{}")
		} else if c == '}' {
			inside = false
		} else if !inside {
			out.WriteRune(c)
		}
	}
	return out.String()
}

func channelHasLiteralSegment(pattern string) bool {
	var literal strings.Builder
	inside := false
	for _, c := range pattern {
		if c == '{' {
			inside = true
		} else if c == '}' {
			inside = false
		} else if !inside {
			literal.WriteRune(c)
		}
	}
	return strings.Trim(literal.String(), ".-_/ ") != ""
}
