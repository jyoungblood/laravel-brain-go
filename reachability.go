package brain

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// DeclaredSymbol records an inventory item and the reasons it may not be traceable.
type DeclaredSymbol struct {
	FQCN                   string   `json:"fqcn"`
	File                   string   `json:"file"`
	Kind                   string   `json:"kind"`
	UnfollowableReferences []string `json:"unfollowableReferences"`
	TracerBlind            bool     `json:"tracerBlind"`
}

// EntryPoint names a discovered application entry, including ones without graph nodes.
type EntryPoint struct {
	Kind    string   `json:"kind"`
	Label   string   `json:"label"`
	FQCN    string   `json:"fqcn,omitempty"`
	NodeIDs []string `json:"nodeIds"`
}

// ReachabilityReport describes source reachability; it makes no dead-code claim.
type ReachabilityReport struct {
	EntryPoints     []EntryPoint     `json:"entryPoints"`
	Unreached       []DeclaredSymbol `json:"unreached"`
	ClassesDeclared int              `json:"classesDeclared"`
	ClassesReached  int              `json:"classesReached"`
}

// AnalyzeReachability follows explicit entries and their executable edges.
func AnalyzeReachability(g Graph, entries []EntryPoint, inventory []DeclaredSymbol) ReachabilityReport {
	symbols := map[string]bool{}
	seeds := []string{}
	for _, entry := range entries {
		if entry.FQCN != "" {
			symbols[entry.FQCN] = true
		}
		seeds = append(seeds, entry.NodeIDs...)
	}
	for _, n := range g.Nodes {
		if symbols[str(n.Data["fqcn"])] || symbols[str(n.Data["symbol"])] {
			seeds = append(seeds, n.ID)
		}
	}
	for id := range g.Reachable(seeds, -1) {
		if n := g.Node(id); n != nil {
			if s := str(n.Data["fqcn"]); s != "" {
				symbols[s] = true
			}
			if s := str(n.Data["symbol"]); s != "" {
				symbols[s] = true
			}
			if owner := str(n.Data["owner"]); owner != "" {
				symbols[owner] = true
			}
		}
	}
	report := ReachabilityReport{EntryPoints: append([]EntryPoint{}, entries...), Unreached: []DeclaredSymbol{}, ClassesDeclared: len(inventory)}
	for i := range report.EntryPoints {
		report.EntryPoints[i].NodeIDs = slices.Clone(report.EntryPoints[i].NodeIDs)
	}
	for _, s := range inventory {
		if !symbols[s.FQCN] {
			s.UnfollowableReferences = slices.Clone(s.UnfollowableReferences)
			if s.UnfollowableReferences == nil {
				s.UnfollowableReferences = []string{}
			}
			report.Unreached = append(report.Unreached, s)
		}
	}
	report.ClassesReached = report.ClassesDeclared - len(report.Unreached)
	report.addReferenceEvidence(g, symbols)
	return report
}

// SymbolGroup is one inventory kind, sorted by largest group then kind.
type SymbolGroup struct {
	Kind    string
	Symbols []DeclaredSymbol
}

func (r ReachabilityReport) Groups(blind bool) []SymbolGroup {
	groups := map[string][]DeclaredSymbol{}
	for _, s := range r.Unreached {
		if s.TracerBlind == blind {
			s.UnfollowableReferences = slices.Clone(s.UnfollowableReferences)
			groups[s.Kind] = append(groups[s.Kind], s)
		}
	}
	out := []SymbolGroup{}
	for kind, items := range groups {
		out = append(out, SymbolGroup{kind, items})
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Symbols) != len(out[j].Symbols) {
			return len(out[i].Symbols) > len(out[j].Symbols)
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

// Tab renders the original viewer's folded inventory sections in reading order.
func (r ReachabilityReport) Tab(meta map[string]any) Graph {
	g := Graph{Meta: cloneMap(meta), Nodes: []Node{}, Edges: []Edge{}}
	addNode := func(id, kind, label string, data map[string]any) {
		g.Nodes = append(g.Nodes, Node{ID: id, Type: kind, Label: label, Data: cloneMap(data)})
	}
	addEdge := func(a, b, kind string) {
		g.Edges = append(g.Edges, Edge{ID: Digest(a + "\x00" + b + "\x00" + kind), Source: a, Target: b, Type: kind})
	}
	if len(r.EntryPoints) > 0 {
		root := "reachability::entry-points"
		addNode(root, "entry_point_group", fmt.Sprintf("Entry points (%d)", len(r.EntryPoints)), map[string]any{"section": "entry-points", "count": len(r.EntryPoints), "classesDeclared": r.ClassesDeclared, "classesReached": r.ClassesReached})
		groups := map[string][]EntryPoint{}
		for _, e := range r.EntryPoints {
			groups[e.Kind] = append(groups[e.Kind], e)
		}
		kinds := []string{}
		for k := range groups {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		for _, kind := range kinds {
			group := root + "::" + kind
			addNode(group, "entry_point_group", fmt.Sprintf("%s (%d)", reachabilityKindLabel(kind), len(groups[kind])), map[string]any{"collapsedByDefault": true, "kind": kind, "section": "entry-points", "count": len(groups[kind])})
			addEdge(root, group, "entry-point-group")
			for i, e := range groups[kind] {
				id := fmt.Sprintf("entry::%s::%s::%d", kind, Digest(e.Label), i)
				addNode(id, "entry_point", e.Label, map[string]any{"section": "entry-points", "fqcn": e.FQCN, "kind": kind, "nodeIds": e.NodeIDs})
				addEdge(group, id, "entry-point")
			}
		}
	}
	for _, blind := range []bool{false, true} {
		groups := r.Groups(blind)
		count := 0
		for _, group := range groups {
			count += len(group.Symbols)
		}
		if count == 0 {
			continue
		}
		root, title := "reachability::unreached", "Nothing reaches these from an entry point"
		if blind {
			root, title = "reachability::unfollowed", "Outside what the tracer follows"
		}
		addNode(root, "unreached_group", fmt.Sprintf("%s (%d)", title, count), map[string]any{"section": "unreached", "count": count})
		for _, group := range groups {
			id := root + "::" + group.Kind
			addNode(id, "unreached_group", fmt.Sprintf("%s (%d)", reachabilityKindLabel(group.Kind), len(group.Symbols)), map[string]any{"collapsedByDefault": true, "kind": group.Kind, "section": "unreached", "count": len(group.Symbols)})
			addEdge(root, id, "unreached-group")
			for _, s := range group.Symbols {
				nodeID := "unreached::" + Digest(s.FQCN)
				addNode(nodeID, "unreached_class", s.FQCN, map[string]any{"section": "unreached", "fqcn": s.FQCN, "file": s.File, "kind": s.Kind, "unfollowableReferences": s.UnfollowableReferences, "tracerBlind": s.TracerBlind, "note": "No scanned entry point reaches this declaration. This is about what the tracer follows, not about whether the code runs. Runtime registration and dynamic calls may be unknown."})
				addEdge(id, nodeID, "unreached")
			}
		}
	}
	g.Meta["nodeCount"] = len(g.Nodes)
	g.Meta["edgeCount"] = len(g.Edges)
	return g
}
func reachability(g Graph, diagnostics []map[string]any) (ReachabilityReport, Graph) {
	entries := []EntryPoint{}
	inventory := []DeclaredSymbol{}
	for _, n := range g.Nodes {
		switch n.Type {
		case "route", "command", "schedule", "channel":
			fqcn := str(n.Data["symbol"])
			if fqcn == "" {
				fqcn = str(n.Data["fqcn"])
			}
			if n.Type == "schedule" {
				fqcn = ""
				for _, edge := range g.Edges {
					if edge.Source == n.ID && edge.Type == "schedule-to-job" {
						if target := g.Node(edge.Target); target != nil {
							fqcn = str(target.Data["symbol"])
							if fqcn == "" {
								fqcn = str(target.Data["fqcn"])
							}
						}
					}
				}
			}
			entries = append(entries, EntryPoint{Kind: n.Type, Label: n.Label, FQCN: fqcn, NodeIDs: []string{n.ID}})
		case "listener":
			queued := n.Data["queued"] == true
			if details, ok := n.Data["listener"].(map[string]any); ok {
				queued = queued || details["queued"] == true
			}
			if queued {
				fqcn := str(n.Data["symbol"])
				if fqcn == "" {
					fqcn = str(n.Data["fqcn"])
				}
				entries = append(entries, EntryPoint{Kind: "listener", Label: n.Label, FQCN: fqcn, NodeIDs: []string{n.ID}})
			}
		}
		if !strings.HasPrefix(n.ID, "fn::") && !strings.HasPrefix(n.ID, "type::") && !strings.HasPrefix(n.ID, "model::") {
			continue
		}
		symbol := str(n.Data["symbol"])
		if symbol == "" {
			symbol = str(n.Data["fqcn"])
		}
		if symbol == "" {
			symbol = n.ID
		}
		refs := []string{}
		switch values := n.Data["unfollowableReferences"].(type) {
		case []string:
			refs = append(refs, values...)
		case []any:
			for _, v := range values {
				if s := str(v); s != "" {
					refs = appendUnique(refs, s)
				}
			}
		}
		for _, d := range diagnostics {
			if d["subject"] == symbol {
				if code := str(d["code"]); code != "" {
					refs = appendUnique(refs, code)
				}
			}
		}
		blind := n.Data["tracerBlind"] == true
		switch n.Type {
		case "service_provider", "exception", "interface":
			blind = true
		}
		inventory = append(inventory, DeclaredSymbol{FQCN: symbol, File: str(n.Data["file"]), Kind: n.Type, UnfollowableReferences: refs, TracerBlind: blind})
	}
	report := AnalyzeReachability(g, entries, inventory)
	return report, report.Tab(g.Meta)
}

// Reference evidence does not make a whole declaration kind untraceable. A
// registered service stays in the ordinary inventory with its concrete caveat.
func (r *ReachabilityReport) addReferenceEvidence(g Graph, reached map[string]bool) {
	unreached := map[string]int{}
	for i, symbol := range r.Unreached {
		unreached[symbol.FQCN] = i
	}
	symbolOf := func(node *Node) string {
		if node == nil {
			return ""
		}
		if symbol := str(node.Data["symbol"]); symbol != "" {
			return symbol
		}
		return str(node.Data["fqcn"])
	}
	for _, edge := range g.Edges {
		reference := ""
		switch edge.Type {
		case "provider-binding", "container-binding":
			reference = "container-binding"
		case "embeds", "implements":
			if reached[symbolOf(g.Node(edge.Source))] {
				reference = "inherited-by-reached-class"
			}
		}
		if reference == "" {
			continue
		}
		if i, ok := unreached[symbolOf(g.Node(edge.Target))]; ok {
			r.Unreached[i].UnfollowableReferences = appendUnique(r.Unreached[i].UnfollowableReferences, reference)
		}
	}
}

func reachabilityKindLabel(kind string) string {
	if label := map[string]string{
		"route": "Routes", "command": "Commands", "channel": "Broadcast channels", "schedule": "Schedules", "listener": "Listeners", "queued_listener": "Queued listeners",
		"service": "Services", "job": "Jobs", "event": "Events", "service_provider": "Service providers", "exception": "Exceptions", "interface": "Interfaces", "model": "Models", "controller": "Controllers", "action": "Actions", "mail": "Mailables", "notification": "Notifications", "enum": "Enums",
	}[kind]; label != "" {
		return label
	}
	return kind
}
