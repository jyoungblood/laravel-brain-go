package brain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
)

const Upstream = "07df09a40269db5bdac7ec242141bb825eae4e51"
const Version = "0.1.0"

// Digest makes a stable identifier from semantic input, independent of scan time.
func Digest(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:])[:20] }

// Validate rejects ambiguous identities and edges whose endpoints do not exist.
func (g Graph) Validate() error { return g.validate(true) }

// Split-file fragments may refer to endpoints in another fragment. They still
// require valid, unambiguous identities before the complete merge is validated.
func (g Graph) validate(checkEndpoints bool) error {
	nodes := make(map[string]bool, len(g.Nodes))
	edges := make(map[string]bool, len(g.Edges))
	for _, n := range g.Nodes {
		if n.ID == "" || n.Type == "" {
			return fmt.Errorf("node must have an ID and type")
		}
		if nodes[n.ID] {
			return fmt.Errorf("duplicate node %q", n.ID)
		}
		nodes[n.ID] = true
	}
	for _, e := range g.Edges {
		if e.ID == "" || edges[e.ID] {
			return fmt.Errorf("empty or duplicate edge %q", e.ID)
		}
		edges[e.ID] = true
		if checkEndpoints && (!nodes[e.Source] || !nodes[e.Target]) {
			return fmt.Errorf("dangling edge %q", e.ID)
		}
	}
	return nil
}

// Node returns the matching node or nil. Treat published graphs as immutable.
func (g *Graph) Node(id string) *Node {
	for i := range g.Nodes {
		if g.Nodes[i].ID == id {
			return &g.Nodes[i]
		}
	}
	return nil
}

// Normalize orders identities for reproducible output and refreshes graph counts.
func (g *Graph) Normalize() {
	if g.Meta == nil {
		g.Meta = map[string]any{}
	}
	if g.Nodes == nil {
		g.Nodes = []Node{}
	}
	if g.Edges == nil {
		g.Edges = []Edge{}
	}
	sort.SliceStable(g.Nodes, func(i, j int) bool { return g.Nodes[i].ID < g.Nodes[j].ID })
	sort.SliceStable(g.Edges, func(i, j int) bool { return g.Edges[i].ID < g.Edges[j].ID })
	g.Meta["nodeCount"] = len(g.Nodes)
	g.Meta["edgeCount"] = len(g.Edges)
}

func lifecycleEdge(kind string) bool {
	switch kind {
	case "controller-to-action", "declares", "contains", "model-relationship", "relationship", "implements", "container-binding", "provider-binding":
		return false
	}
	return true
}

// Reachable follows executable/dependency links, never unrelated ERD or owner members.
// A negative depth means unlimited. Seeds at depth zero are included if they exist.
func (g Graph) Reachable(seeds []string, depth int) map[string]bool {
	nodes := map[string]bool{}
	for _, n := range g.Nodes {
		nodes[n.ID] = true
	}
	adjacency := map[string][]string{}
	for _, e := range g.Edges {
		if lifecycleEdge(e.Type) {
			adjacency[e.Source] = append(adjacency[e.Source], e.Target)
		}
	}
	type item struct {
		id    string
		depth int
	}
	queue := []item{}
	for _, id := range seeds {
		if nodes[id] {
			queue = append(queue, item{id, 0})
		}
	}
	seen := map[string]bool{}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if seen[current.id] {
			continue
		}
		seen[current.id] = true
		if depth >= 0 && current.depth >= depth {
			continue
		}
		for _, id := range adjacency[current.id] {
			if nodes[id] && !seen[id] {
				queue = append(queue, item{id, current.depth + 1})
			}
		}
	}
	return seen
}

// cloneValue preserves JSON-shaped metadata without aliasing mutable maps and slices.
func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if x == nil {
			return x
		}
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[k] = cloneValue(v)
		}
		return out
	case []any:
		if x == nil {
			return x
		}
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = cloneValue(v)
		}
		return out
	case []map[string]any:
		if x == nil {
			return x
		}
		out := make([]map[string]any, len(x))
		for i, v := range x {
			out[i] = cloneValue(v).(map[string]any)
		}
		return out
	case []string:
		if x == nil {
			return x
		}
		return append([]string{}, x...)
	default:
		if v == nil {
			return nil
		}
		return cloneMetadata(reflect.ValueOf(v)).Interface()
	}
}

// Metadata can contain typed catalogue structs and typed maps as well as decoded
// JSON. Preserve those types while copying their mutable members. As with JSON,
// metadata must be acyclic; opaque unexported struct state is copied by value.
func cloneMetadata(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		if v.Kind() == reflect.Pointer {
			out := reflect.New(v.Type().Elem())
			out.Elem().Set(cloneMetadata(v.Elem()))
			return out
		}
		out := reflect.New(v.Type()).Elem()
		out.Set(cloneMetadata(v.Elem()))
		return out
	case reflect.Map:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		for it := v.MapRange(); it.Next(); {
			out.SetMapIndex(it.Key(), cloneMetadata(it.Value()))
		}
		return out
	case reflect.Slice:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(cloneMetadata(v.Index(i)))
		}
		return out
	case reflect.Array:
		out := reflect.New(v.Type()).Elem()
		for i := range v.Len() {
			out.Index(i).Set(cloneMetadata(v.Index(i)))
		}
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		for i := range v.NumField() {
			if out.Field(i).CanSet() && v.Field(i).CanInterface() {
				out.Field(i).Set(cloneMetadata(v.Field(i)))
			}
		}
		return out
	default:
		return v
	}
}
func cloneMap(v map[string]any) map[string]any {
	if v == nil {
		return map[string]any{}
	}
	return cloneValue(v).(map[string]any)
}
func objects(v any) []map[string]any {
	switch rows := v.(type) {
	case []map[string]any:
		return rows
	case []any:
		out := []map[string]any{}
		for _, row := range rows {
			if obj, ok := row.(map[string]any); ok {
				out = append(out, obj)
			}
		}
		return out
	}
	return nil
}
func str(v any) string { s, _ := v.(string); return s }
func number(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case json.Number:
		i, _ := x.Int64()
		return int(i)
	}
	return 0
}

// Slice copies an induced subgraph. Invocation regions only survive with their owner.
func (g Graph) Slice(ids map[string]bool) Graph {
	out := Graph{Meta: cloneMap(g.Meta), Nodes: []Node{}, Edges: []Edge{}}
	for _, n := range g.Nodes {
		if !ids[n.ID] {
			continue
		}
		n.Data = cloneMap(n.Data)
		if regions, ok := n.Data["regions"]; ok {
			kept := []map[string]any{}
			for _, r := range objects(regions) {
				if ids[str(r["owner"])] {
					kept = append(kept, r)
				}
			}
			n.Data["regions"] = kept
		}
		out.Nodes = append(out.Nodes, n)
	}
	for _, e := range g.Edges {
		if ids[e.Source] && ids[e.Target] {
			out.Edges = append(out.Edges, e)
		}
	}
	out.Meta["nodeCount"] = len(out.Nodes)
	out.Meta["edgeCount"] = len(out.Edges)
	return out
}

// ModelERD includes model associations only; lifecycle regions never leak into it.
func (g Graph) ModelERD() Graph {
	ids := map[string]bool{}
	for _, n := range g.Nodes {
		if n.Type == "model" {
			ids[n.ID] = true
		}
	}
	out := g.Slice(ids)
	out.Edges = []Edge{}
	for _, e := range g.Edges {
		if ids[e.Source] && ids[e.Target] && (e.Type == "model-relationship" || e.Type == "relationship") {
			e.Type = "relationship"
			out.Edges = append(out.Edges, e)
		}
	}
	for i := range out.Nodes {
		delete(out.Nodes[i].Data, "regions")
	}
	out.Meta["edgeCount"] = len(out.Edges)
	return out
}

// Provenance assigns entities to their declaring source file.
func (g Graph) Provenance() map[string]any {
	byFile := map[string]map[string][]string{}
	nodeFile := map[string]string{}
	edgeFile := map[string]string{}
	add := func(file, key, id string) {
		if byFile[file] == nil {
			byFile[file] = map[string][]string{"nodes": {}, "edges": {}}
		}
		byFile[file][key] = append(byFile[file][key], id)
	}
	for _, n := range g.Nodes {
		file := str(n.Data["file"])
		nodeFile[n.ID] = file
		add(file, "nodes", n.ID)
	}
	for _, e := range g.Edges {
		file := nodeFile[e.Source]
		edgeFile[e.ID] = file
		add(file, "edges", e.ID)
	}
	return map[string]any{"by_file": byFile, "node_file": nodeFile, "edge_file": edgeFile}
}

func securityIssues(g Graph) ([]map[string]any, string) {
	issues := []map[string]any{}
	seen := map[string]bool{}
	risk := "none"
	ranks := map[string]int{"none": 0, "low": 1, "medium": 2, "high": 3, "critical": 4}
	for _, n := range g.Nodes {
		security, _ := n.Data["security"].(map[string]any)
		for _, issue := range objects(security["issues"]) {
			encoded, _ := json.Marshal(issue)
			id := str(issue["id"])
			if id == "" {
				id = Digest(string(encoded))
			}
			if !seen[id] {
				seen[id] = true
				issues = append(issues, issue)
			}
			if ranks[str(issue["severity"])] > ranks[risk] {
				risk = str(issue["severity"])
			}
		}
	}
	return issues, risk
}

// IssueSummary counts unique findings even when propagated to multiple callers.
func (g Graph) IssueSummary() map[string]any {
	issues, risk := securityIssues(g)
	n1, fatMethod, fatClass := 0, 0, 0
	for _, n := range g.Nodes {
		if n.Data["hasN1"] == true {
			n1++
		}
		if n.Data["fatMethod"] == true {
			fatMethod++
		}
		if n.Data["fatClass"] == true {
			fatClass++
		}
	}
	return map[string]any{"issueCount": len(issues) + n1 + fatMethod + fatClass, "securityCount": len(issues), "n1Count": n1, "fatMethodCount": fatMethod, "fatClassCount": fatClass, "riskLevel": risk}
}

func (g *Graph) aggregateSecurity() {
	// Recompute each node before propagation so removed catalogue/report findings
	// cannot leave a stale risk badge on a model or service.
	for i := range g.Nodes {
		n := &g.Nodes[i]
		security, ok := n.Data["security"].(map[string]any)
		if !ok {
			continue
		}
		// Aggregates are derived evidence, never direct findings. Strip the old
		// copies before rebuilding so a removed edge/finding cannot retain risk.
		direct := []map[string]any{}
		for _, issue := range objects(security["issues"]) {
			if str(issue["propagatedFrom"]) == "" {
				direct = append(direct, issue)
			}
		}
		security = cloneMap(security)
		security["issues"] = direct
		n.Data["security"] = security
		issues, risk := securityIssues(Graph{Nodes: []Node{*n}})
		security = cloneMap(security)
		security["issues"] = issues
		security["riskLevel"] = risk
		n.Data["security"] = security
	}

	// Every route reads the same direct evidence. Reading routes already
	// enriched in this pass would feed propagated copies around a cycle and
	// could replace the receiving route's own finding with a derived copy.
	directGraph := g.Slice(allIDs(*g))
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if n.Type != "route" {
			continue
		}
		reachable := directGraph.Slice(directGraph.Reachable([]string{n.ID}, -1))
		// Direct ownership wins when the same finding also exists on a callee.
		sort.SliceStable(reachable.Nodes, func(i, j int) bool {
			return reachable.Nodes[i].ID == n.ID && reachable.Nodes[j].ID != n.ID
		})
		for j := range reachable.Nodes {
			child := &reachable.Nodes[j]
			if child.ID == n.ID {
				continue
			}
			security, _ := child.Data["security"].(map[string]any)
			for _, issue := range objects(security["issues"]) {
				if str(issue["id"]) == "" {
					encoded, _ := json.Marshal(issue)
					issue["id"] = Digest(string(encoded))
				}
				if str(issue["propagatedFrom"]) == "" {
					issue["propagatedFrom"] = child.ID
				}
			}
		}
		issues, risk := securityIssues(reachable)
		security, _ := n.Data["security"].(map[string]any)
		security = cloneMap(security)
		security["issues"] = issues
		security["riskLevel"] = risk
		security["scope"] = "bounded source analysis; absence of findings is not security clearance"
		n.Data["security"] = security
	}
}

// BuildScan derives viewer tabs and inventories from a collected source graph.
func BuildScan(graph Graph, sources map[string]string, diagnostics []map[string]any) *Scan {
	if diagnostics == nil {
		diagnostics = []map[string]any{}
	}
	if sources == nil {
		sources = map[string]string{}
	}
	// The returned snapshot owns its containers; normalization and later
	// enrichment must not change a caller's graph or previously published scan.
	graph.Nodes = append([]Node{}, graph.Nodes...)
	graph.Edges = append([]Edge{}, graph.Edges...)
	sourceCopy := make(map[string]string, len(sources))
	for file, content := range sources {
		sourceCopy[file] = content
	}
	sources = sourceCopy
	diagnostics = cloneValue(diagnostics).([]map[string]any)
	graph.Meta = cloneMap(graph.Meta)
	// Reachability belongs to the complete graph and is rebuilt below. Keeping
	// an earlier report here would copy stale topology into every exported tab.
	delete(graph.Meta, "reachability")
	graph.Normalize()
	for i := range graph.Nodes {
		graph.Nodes[i].Data = cloneMap(graph.Nodes[i].Data)
		// Route inspectors read the model alias without requiring the ERD panel.
		if graph.Nodes[i].Type == "model" {
			if erd, ok := graph.Nodes[i].Data["erd"].(map[string]any); ok {
				if alias, ok := erd["morphAlias"].(string); ok && alias != "" {
					graph.Nodes[i].Data["morphAlias"] = alias
				}
			}
		}
	}
	graph.aggregateSecurity()
	at := str(graph.Meta["analyzedAt"])
	if at == "" {
		at = time.Now().UTC().Format(time.RFC3339Nano)
		graph.Meta["analyzedAt"] = at
	}
	graph.Meta["runtime"] = "go"
	graph.Meta["upstream"] = Upstream
	tabs := map[string]Graph{}
	entries := []map[string]any{}
	routeCount := 0
	add := func(id, label, category string, sub Graph, count int, extra map[string]any) {
		sub.Meta["nodeCount"] = len(sub.Nodes)
		sub.Meta["edgeCount"] = len(sub.Edges)
		tabs[id] = sub
		entry := map[string]any{"id": id, "label": label, "category": category, "routeCount": count, "nodeCount": len(sub.Nodes), "edgeCount": len(sub.Edges), "file": ".graph-" + id + ".json"}
		for k, v := range extra {
			entry[k] = v
		}
		summary := sub.IssueSummary()
		if number(summary["issueCount"]) > 0 {
			for k, v := range summary {
				entry[k] = v
			}
		}
		entries = append(entries, entry)
	}
	for _, n := range graph.Nodes {
		category := ""
		switch n.Type {
		case "route":
			category = "Route"
			routeCount++
		case "command":
			category = "Command"
		case "channel":
			category = "Channel"
		case "schedule":
			category = "Schedule"
		}
		if category == "" {
			continue
		}
		ids := graph.Reachable([]string{n.ID}, -1)
		for _, e := range graph.Edges {
			if e.Type == "controller-to-action" && ids[e.Target] {
				ids[e.Source] = true
			}
			if category == "Channel" && e.Target == n.ID && e.Type == "event-to-channel" {
				ids[e.Source] = true
			}
		}
		sub := graph.Slice(ids)
		filtered := []Edge{}
		for _, e := range sub.Edges {
			if e.Type != "model-relationship" && e.Type != "relationship" {
				filtered = append(filtered, e)
			}
		}
		sub.Edges = filtered
		count := 0
		if category == "Route" {
			count = 1
		}
		label := n.Label
		if category == "Command" && str(n.Data["signature"]) != "" {
			label = str(n.Data["signature"])
		}
		add(strings.ToLower(category)+"-"+Digest(n.ID), label, category, sub, count, tabDetails(n))
	}
	if erd := graph.ModelERD(); len(erd.Nodes) > 0 {
		add("erd--models", "Model ERD", "ERD", erd, 0, nil)
	}
	eventIDs := map[string]bool{}
	for _, n := range graph.Nodes {
		if n.Type == "event" || n.Type == "listener" {
			eventIDs[n.ID] = true
		}
	}
	if len(eventIDs) > 0 {
		add("events--choreography", "Events", "Events", graph.Slice(eventIDs), 0, nil)
	}
	if len(graph.Nodes) > 0 {
		add("architecture--all", "Architecture", "Architecture", graph.Slice(allIDs(graph)), 0, nil)
	}
	report, unreached := reachability(graph, diagnostics)
	graph.Meta["reachability"] = report
	if len(unreached.Nodes) > 0 && graph.Meta["reachabilityEnabled"] != false {
		add("reachability--inventory", "Reachability", "Reachability", unreached, len(unreached.Nodes), nil)
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		return fmt.Sprint(a["category"], a["label"], a["id"]) < fmt.Sprint(b["category"], b["label"], b["id"])
	})
	capabilities := map[string]any{"runtime": "go", "framework": "go.laravel.com v0.2.0", "mode": "source-only", "upstream": Upstream, "scanExecutesTarget": false, "sourceCoverage": "partial", "fullFeatureParity": false, "liveDatabase": false, "dynamicDispatch": "source-candidates", "securityAnalysis": "bounded-source-analysis"}
	manifest := map[string]any{"project": graph.Meta["project"], "analyzedAt": at, "totalRoutes": routeCount, "totalNodes": len(graph.Nodes), "totalEdges": len(graph.Edges), "tabs": entries}
	return &Scan{Manifest: manifest, Graph: graph, Tabs: tabs, Diagnostics: diagnostics, Capabilities: capabilities, Sources: sources}
}
func allIDs(g Graph) map[string]bool {
	out := map[string]bool{}
	for _, n := range g.Nodes {
		out[n.ID] = true
	}
	return out
}

func tabDetails(n Node) map[string]any {
	details := map[string]any{"routeFile": n.Data["file"]}
	if n.Type == "schedule" {
		details["schedule"] = n.Data["schedule"]
	}
	return details
}

// IsolatedNodeCounts returns declarations with no incoming or outgoing edge.
func (g Graph) IsolatedNodeCounts() map[string]int {
	touched := map[string]bool{}
	for _, e := range g.Edges {
		touched[e.Source] = true
		touched[e.Target] = true
	}
	counts := map[string]int{}
	for _, n := range g.Nodes {
		if !touched[n.ID] {
			counts[n.Type]++
		}
	}
	return counts
}

// NodesOutsideTabs counts graph nodes omitted from all supplied tabs.
func (g Graph) NodesOutsideTabs(tabs []Graph) map[string]int {
	shown := map[string]bool{}
	for _, tab := range tabs {
		for _, n := range tab.Nodes {
			shown[n.ID] = true
		}
	}
	counts := map[string]int{}
	for _, n := range g.Nodes {
		if !shown[n.ID] {
			counts[n.Type]++
		}
	}
	return counts
}

// MergeGraphs combines compatible snapshots without repeating shared identities.
func MergeGraphs(graphs []Graph) (Graph, error) {
	if len(graphs) == 0 {
		return Graph{}, fmt.Errorf("no scan data")
	}
	out := Graph{Meta: cloneMap(graphs[0].Meta), Nodes: []Node{}, Edges: []Edge{}}
	nodes := map[string]Node{}
	edges := map[string]Edge{}
	for _, g := range graphs {
		if err := g.validate(false); err != nil {
			return Graph{}, err
		}
		for _, n := range g.Nodes {
			if old, ok := nodes[n.ID]; ok {
				merged, err := mergeProjectedNode(old, n)
				if err != nil {
					return Graph{}, err
				}
				nodes[n.ID] = merged
			} else {
				nodes[n.ID] = Node{ID: n.ID, Type: n.Type, Label: n.Label, Data: cloneMap(n.Data)}
			}
		}
		for _, e := range g.Edges {
			if old, ok := edges[e.ID]; ok && old != e {
				// ModelERD uses the viewer's relationship alias for the same
				// edge. Restore the source spelling; every other field must
				// still agree, and unrelated edge kinds remain conflicts.
				if (old.Type == "model-relationship" && e.Type == "relationship") || (old.Type == "relationship" && e.Type == "model-relationship") {
					old.Type, e.Type = "model-relationship", "model-relationship"
				}
				if old != e {
					return Graph{}, fmt.Errorf("conflicting edge %s", e.ID)
				}
			}
			edges[e.ID] = e
		}
	}
	for _, node := range nodes {
		out.Nodes = append(out.Nodes, node)
	}
	for _, edge := range edges {
		out.Edges = append(out.Edges, edge)
	}
	out.Normalize()
	return out, out.Validate()
}

// Slice filters invocation regions by owner and ModelERD omits them entirely.
// These are compatible projections of one node, so reconstruct their union
// while still rejecting conflicting source facts or conflicting region IDs.
func mergeProjectedNode(first, next Node) (Node, error) {
	left, right := first, next
	left.Data, right.Data = cloneMap(first.Data), cloneMap(next.Data)
	delete(left.Data, "regions")
	delete(right.Data, "regions")
	a, err := json.Marshal(left)
	if err != nil {
		return Node{}, fmt.Errorf("node %s: %w", first.ID, err)
	}
	b, err := json.Marshal(right)
	if err != nil {
		return Node{}, fmt.Errorf("node %s: %w", next.ID, err)
	}
	if string(a) != string(b) {
		return Node{}, fmt.Errorf("conflicting node %s", first.ID)
	}
	regions := map[string]map[string]any{}
	hasRegions, knownRegions := false, false
	for _, node := range []Node{first, next} {
		value, exists := node.Data["regions"]
		if !exists {
			continue
		}
		hasRegions = true
		encoded, err := json.Marshal(value)
		if err != nil {
			return Node{}, fmt.Errorf("node %s regions: %w", node.ID, err)
		}
		knownRegions = knownRegions || string(encoded) != "null"
		var rows []map[string]any
		if err := json.Unmarshal(encoded, &rows); err != nil {
			return Node{}, fmt.Errorf("node %s regions: %w", node.ID, err)
		}
		// Preserve native metadata types when the producer supplied the usual
		// map slices; decoding above also validates other JSON-shaped inputs.
		if native := objects(value); len(native) == len(rows) {
			rows = native
		}
		for _, region := range rows {
			encoded, _ := json.Marshal(region)
			key := str(region["id"])
			if key == "" {
				key = string(encoded)
			}
			if prior, exists := regions[key]; exists {
				old, _ := json.Marshal(prior)
				if string(old) != string(encoded) {
					return Node{}, fmt.Errorf("conflicting region %s on node %s", key, node.ID)
				}
			}
			regions[key] = cloneValue(region).(map[string]any)
		}
	}
	if hasRegions {
		keys := make([]string, 0, len(regions))
		for key := range regions {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var merged []map[string]any
		if knownRegions {
			merged = make([]map[string]any, 0, len(keys))
		}
		for _, key := range keys {
			merged = append(merged, regions[key])
		}
		left.Data["regions"] = merged
	}
	return left, nil
}
