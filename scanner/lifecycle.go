package scanner

import (
	"fmt"
	"go/ast"
	"strconv"
	"strings"
)

func (r *runner) lifecycle(call *ast.CallExpr, pkg, method string, chain []chainCall, env *scope) {
	a := r.a
	r.nativeRegistrars(call, env)
	if (pkg == "go.laravel.com" || pkg == "go.laravel.com/event") && (method == "Listen" || method == "ListenAtDispatch" || method == "ListenQueued") && len(call.Args) > 0 {
		r.listener(call, method, env)
	}
	if pkg == "go.laravel.com/event" && method == "Dispatch" && len(call.Args) > 1 {
		r.dispatch(call.Args[1], env, "event", "dispatches")
	}
	if pkg == "go.laravel.com/queue" && (method == "Dispatch" || method == "DispatchSync") {
		group := false
		for _, c := range chain {
			if c.name == "NewChain" || c.name == "Chain" || c.name == "NewBatch" || c.name == "Batch" {
				group = true
				kind := "chain"
				if strings.Contains(c.name, "Batch") {
					kind = "batch"
				}
				region := "group::" + digest(r.id+strconv.Itoa(a.line(c.call))+strconv.Itoa(a.fset.Position(c.call.Pos()).Column))
				previous := ""
				for i, arg := range c.call.Args {
					id := r.dispatch(arg, env, "job", "dispatches")
					if id != "" {
						n := a.nodes[id]
						if !a.opts.DisableJobGroups {
							membership := mapData("id", region, "kind", kind, "owner", r.id)
							if kind == "chain" {
								membership["position"] = i
							}
							a.addNativeRegion(id, membership)
						}
						if r.transaction != "" {
							a.addNativeRegion(id, mapData("id", r.transaction, "kind", "transaction", "owner", r.id))
						}
						_ = n
						if !a.opts.DisableJobGroups && kind == "chain" && previous != "" {
							a.edge(previous, id, "then", "job-chain")
						}
						previous = id
					}
				}
			}
		}
		if !group && len(call.Args) > 1 {
			r.dispatch(call.Args[len(call.Args)-1], env, "job", "dispatches")
		}
	}
	if pkg == "go.laravel.com/broadcast" && (method == "Event" || method == "Now") && len(call.Args) > 1 {
		r.dispatch(call.Args[1], env, "event", "broadcasts")
	}
	if strings.HasPrefix(pkg, "go.laravel.com/schedule.") {
		r.schedule(call, chain, env)
	}
	if pkg == "go.laravel.com/routing.Channels" && (method == "Private" || method == "Presence") && len(call.Args) > 1 {
		r.nativeChannel(call, method, env)
	}
}

func (r *runner) nativeChannel(call *ast.CallExpr, method string, env *scope) {
	a := r.a
	name, known := a.stringValue(r.file, call.Args[0], env)
	if !known {
		a.diag("dynamic-channel", r.file.rel, a.line(call), "Computed channel registration")
		return
	}
	id := "channel::" + name
	data := a.sourceData(r.file, call, id)
	data["name"] = name
	data["channel"] = name
	data["kind"] = strings.ToLower(method)
	data["guards"] = []string{}
	a.addNode(id, "channel", name, data)
	r.callback(id, call.Args[1], env, "channel-to-action")
}
func (r *runner) dispatch(expr ast.Expr, env *scope, kind, edge string) string {
	a := r.a
	name := a.exprType(r.file, expr, env)
	if name == "" {
		name = a.resolve(r.file, expr, env)
	}
	s := a.symbols[name]
	if s == nil || s.typ == nil {
		a.diag("unresolved-dispatch", r.file.rel, a.line(expr), "Cannot determine "+kind+" type: "+exprText(expr))
		if n := a.nodes[r.id]; n != nil {
			n.Data["unresolvedDispatch"] = true
		}
		return ""
	}
	n := a.nodes[s.id]
	// An actual framework dispatch is stronger evidence than a directory name.
	n.Type = kind
	s.kind = kind
	if kind == "event" {
		a.eventDefaults(n.Data)
		if r.transaction != "" {
			n.Data["deferred"] = true
		}
	}
	if kind == "job" {
		a.decorateJob(s)
	}
	a.edge(r.id, s.id, kind, edge)
	return s.id
}
func (a *analyzer) eventDefaults(data map[string]any) {
	for k, v := range map[string]any{"deferred": true, "broadcast": false, "properties": []string{}, "listenerCount": 0, "orphan": true, "observableBeforeCommit": false} {
		if _, ok := data[k]; !ok {
			data[k] = v
		}
	}
}
func (r *runner) listener(call *ast.CallExpr, method string, env *scope) {
	a := r.a
	callback := call.Args[0]
	name := a.resolve(r.file, callback, env)
	s := a.symbols[name]
	if s == nil || s.fn == nil {
		a.diag("unresolved-listener", r.file.rel, a.line(call), "Listener function cannot be resolved: "+exprText(callback))
		return
	}
	params := s.fn.Type.Params
	if params == nil {
		return
	}
	types := []string{}
	for _, f := range params.List {
		count := len(f.Names)
		if count == 0 {
			count = 1
		}
		for i := 0; i < count; i++ {
			types = append(types, a.typeName(s.file, f.Type))
		}
	}
	eventIndex := 1
	if method == "ListenQueued" {
		eventIndex = 0
	}
	if len(types) <= eventIndex {
		return
	}
	eventType := types[eventIndex]
	listenerNode := a.nodes[s.id]
	listenerNode.Type = "listener"
	listenerNode.Data["queued"] = method == "ListenQueued"
	listenerNode.Data["deferred"] = method != "ListenAtDispatch"
	listenerNode.Data["event"] = eventType
	if event := a.symbols[eventType]; event != nil && event.typ != nil {
		n := a.nodes[event.id]
		if _, isInterface := event.typ.Type.(*ast.InterfaceType); isInterface {
			listenerNode.Data["listensToInterface"] = eventType
			a.diag("interface-listener", r.file.rel, a.line(call), "Listener receives types implementing "+eventType+"; runtime implementations may exist outside the scan")
			for _, candidate := range a.symbols {
				if candidate.kind == "event" && a.implements(candidate, event) {
					a.edge(candidate.id, s.id, "listens", "event-to-listener")
				}
			}
		} else {
			event.kind = "event"
			n.Type = "event"
			a.eventDefaults(n.Data)
			a.edge(event.id, s.id, "listens", "event-to-listener")
		}
	}
	if method == "ListenQueued" && len(s.results) > 0 {
		if job := a.symbols[s.results[0]]; job != nil {
			job.kind = "job"
			a.nodes[job.id].Type = "job"
			a.decorateJob(job)
			a.edge(s.id, job.id, "queues", "dispatches")
		}
	}
}
func (a *analyzer) implements(typ, iface *symbol) bool {
	inter, ok := iface.typ.Type.(*ast.InterfaceType)
	if !ok {
		return false
	}
	for _, f := range inter.Methods.List {
		for _, name := range f.Names {
			if a.symbols[typ.name+"."+name.Name] == nil {
				return false
			}
		}
	}
	return true
}
func (r *runner) schedule(call *ast.CallExpr, chain []chainCall, env *scope) {
	a := r.a
	for _, c := range chain {
		if c.name != "Call" && c.name != "Command" && c.name != "Job" && c.name != "Exec" && c.name != "Shell" {
			continue
		}
		if len(c.call.Args) == 0 {
			return
		}
		id := "schedule::" + digest(r.file.rel+fmt.Sprint(a.line(c.call))+exprText(c.call))
		if a.nodes[id] != nil {
			return
		}
		name, known := a.stringValue(r.file, c.call.Args[0], env)
		if !known {
			name = exprText(c.call.Args[0])
		}
		if c.name == "Job" {
			if job := a.exprType(r.file, c.call.Args[0], env); a.symbols[job] != nil {
				name = job
			}
		}
		expression := "* * * * *"
		frequency := "EveryMinute"
		overlap, one := false, false
		for _, ch := range chain {
			switch ch.name {
			case "Cron":
				if len(ch.call.Args) > 0 {
					expression, _ = a.stringValue(r.file, ch.call.Args[0], env)
					frequency = "Cron"
				}
			case "EveryMinute":
				expression = "* * * * *"
				frequency = ch.name
			case "EveryFiveMinutes":
				expression = "*/5 * * * *"
				frequency = ch.name
			case "EveryTenMinutes":
				expression = "*/10 * * * *"
				frequency = ch.name
			case "EveryFifteenMinutes":
				expression = "*/15 * * * *"
				frequency = ch.name
			case "EveryThirtyMinutes":
				expression = "*/30 * * * *"
				frequency = ch.name
			case "Hourly":
				expression = "0 * * * *"
				frequency = ch.name
			case "Daily":
				expression = "0 0 * * *"
				frequency = ch.name
			case "DailyAt", "At":
				frequency = ch.name
				if len(ch.call.Args) > 0 {
					if v, ok := a.stringValue(r.file, ch.call.Args[0], env); ok {
						h, m, ok := strings.Cut(v, ":")
						if ok {
							hi, e1 := strconv.Atoi(h)
							mi, e2 := strconv.Atoi(m)
							if e1 == nil && e2 == nil {
								expression = fmt.Sprintf("%d %d * * *", mi, hi)
							}
						}
					}
				}
			case "Weekly":
				expression = "0 0 * * 0"
				frequency = ch.name
			case "Monthly":
				expression = "0 0 1 * *"
				frequency = ch.name
			case "WithoutOverlapping", "WithoutOverlappingFor":
				overlap = true
			case "OnOneRunner":
				one = true
			case "Name":
				if len(ch.call.Args) > 0 {
					if v, ok := a.stringValue(r.file, ch.call.Args[0], env); ok {
						name = v
					}
				}
			}
		}
		data := a.sourceData(r.file, c.call, id)
		data["name"] = name
		data["expression"] = expression
		data["frequency"] = frequency
		data["timezone"] = "UTC"
		data["withoutOverlapping"] = overlap
		data["onOneServer"] = one
		data["onOneRunner"] = one
		data["type"] = strings.ToLower(c.name)
		data["conditional"] = r.conditional
		a.addNode(id, "schedule", name, data)
		switch c.name {
		case "Call":
			if len(c.call.Args) > 1 {
				r.callback(id, c.call.Args[1], env, "schedule-to-action")
			}
		case "Command":
			command := strings.Fields(name)
			if len(command) > 0 {
				for _, n := range a.nodes {
					if n.Type == "command" && n.Data["signature"] == command[0] {
						a.edge(id, n.ID, "runs", "schedule-to-command")
					}
				}
			}
		case "Job":
			old := r.id
			r.id = id
			r.dispatch(c.call.Args[0], env, "job", "schedule-to-job")
			r.id = old
		}
		return
	}
}
func (a *analyzer) decorateLifecycle() {
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.typ == nil {
			continue
		}
		n := a.nodes[s.id]
		if fn := a.symbols[s.name+".BroadcastOn"]; fn != nil && fn.fn.Body != nil {
			n.Type = "event"
			s.kind = "event"
			a.eventDefaults(n.Data)
			n.Data["broadcast"] = true
			channels := []any{}
			ast.Inspect(fn.fn.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				pkg, method, _ := a.callRoot(fn.file, call, a.functionScope(fn))
				if pkg != "go.laravel.com/broadcast" || len(call.Args) == 0 || (method != "Public" && method != "Private" && method != "Presence") {
					return true
				}
				value, known := a.stringValue(fn.file, call.Args[0], a.functionScope(fn))
				declared := a.nodes["channel::"+value] != nil
				channels = append(channels, mapData("name", value, "kind", strings.ToLower(method), "computed", !known, "declared", declared))
				if known && declared {
					a.edge(s.id, "channel::"+value, "broadcasts", "event-to-channel")
				}
				return true
			})
			var alias any
			if v, ok := a.constantMethod(s.name, "BroadcastAs"); ok {
				alias = v
			}
			var queue any
			if v, ok := a.constantMethod(s.name, "BroadcastQueue"); ok {
				queue = v
			}
			n.Data["broadcasts"] = mapData("queued", true, "alias", alias, "customPayload", a.symbols[s.name+".BroadcastWith"] != nil, "conditional", a.symbols[s.name+".BroadcastWhen"] != nil, "queue", queue, "channels", channels)
			n.Data["broadcastData"] = n.Data["broadcasts"]
		}
		if s.kind == "event" {
			count := 0
			atDispatch := false
			if v, ok := a.methodExpr(s.name, "AtDispatch").(*ast.Ident); ok {
				atDispatch = v.Name == "true"
			}
			for _, e := range a.edges {
				if e.Source == s.id && e.Type == "event-to-listener" {
					count++
					if listener := a.nodes[e.Target]; listener != nil && listener.Data["deferred"] == false {
						atDispatch = true
					}
				}
			}
			n.Data["listenerCount"] = count
			n.Data["orphan"] = count == 0
			n.Data["observableBeforeCommit"] = atDispatch
			n.Data["deferred"] = !atDispatch
		}
	}
}
