package brain

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// Usages groups distinct incoming callers by source file, retaining edge kinds.
func Usages(graph *Graph, nodeID string) (map[string]any, error) {
	if graph == nil {
		return nil, fmt.Errorf("no scan data")
	}
	node := graph.Node(nodeID)
	if node == nil {
		return nil, nil
	}
	callers := map[string][]Edge{}
	for _, e := range graph.Edges {
		if e.Target == nodeID && e.Source != nodeID {
			callers[e.Source] = append(callers[e.Source], e)
		}
	}
	groups := map[string][]map[string]any{}
	callerIDs := []string{}
	for id := range callers {
		callerIDs = append(callerIDs, id)
	}
	sort.Strings(callerIDs)
	for _, id := range callerIDs {
		caller := graph.Node(id)
		if caller == nil {
			continue
		}
		labels, kinds := []string{}, []string{}
		for _, e := range callers[id] {
			labels = appendUnique(labels, e.Label)
			kinds = appendUnique(kinds, e.Type)
		}
		file := str(caller.Data["file"])
		key := file
		if key == "" {
			key = "\x00" + id
		}
		groups[key] = append(groups[key], map[string]any{"nodeId": id, "label": caller.Label, "type": caller.Type, "edgeLabel": strings.Join(labels, ", "), "edgeType": strings.Join(kinds, ", ")})
	}
	keys := []string{}
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	files := []map[string]any{}
	fileCount := 0
	count := 0
	for _, key := range keys {
		var file any = key
		if strings.HasPrefix(key, "\x00") {
			file = nil
		} else {
			fileCount++
		}
		count += len(groups[key])
		files = append(files, map[string]any{"file": file, "count": len(groups[key]), "usages": groups[key]})
	}
	return map[string]any{"nodeId": nodeID, "label": node.Label, "type": node.Type, "file": node.Data["file"], "usageCount": count, "fileCount": fileCount, "files": files}, nil
}
func appendUnique(items []string, s string) []string {
	if s == "" {
		return items
	}
	for _, v := range items {
		if v == s {
			return items
		}
	}
	return append(items, s)
}

// Context exports structural facts and source from the same immutable scan.
// Budget is an approximate token budget. Structural evidence is never silently dropped.
func Context(scan *Scan, nodeID, route string, budget int) (map[string]any, error) {
	if scan == nil {
		return nil, fmt.Errorf("no scan data")
	}
	var focal *Node
	if nodeID != "" {
		focal = scan.Graph.Node(nodeID)
		if focal == nil {
			return nil, fmt.Errorf("node not found: %s", nodeID)
		}
	}
	if nodeID == "" && route != "" {
		// Preserve exact native path/name identity before the convenience
		// case-insensitive lookup. Never choose arbitrarily between routes.
		for _, equal := range []func(string, string) bool{func(a, b string) bool { return a == b }, strings.EqualFold} {
			for i := range scan.Graph.Nodes {
				n := &scan.Graph.Nodes[i]
				if n.Type != "route" || !(equal(n.Label, route) || equal(str(n.Data["uri"]), route) || equal(str(n.Data["name"]), route)) {
					continue
				}
				if focal != nil {
					return nil, fmt.Errorf("ambiguous route %q; specify a node ID or full route label", route)
				}
				focal = n
			}
			if focal != nil {
				break
			}
		}
		if focal == nil {
			return nil, fmt.Errorf("route not found: %s", route)
		}
	}

	selected := scan.Graph
	if focal != nil {
		selected = scan.Graph.Slice(scan.Graph.Reachable([]string{focal.ID}, 3))
	}
	if budget == 0 {
		budget = 8000
	}
	if budget < 0 {
		return nil, fmt.Errorf("budget must be positive")
	}
	budget = min(budget, 50000)
	maxBytes := budget * 4
	var out strings.Builder
	fmt.Fprintf(&out, "# %s — Go architecture\n\nSource-only scan. Missing edges are not proof of no impact.\n\n## Analysis notes\n\n", str(scan.Manifest["project"]))
	for _, d := range scan.Diagnostics {
		fmt.Fprintf(&out, "- %s: %s\n", str(d["code"]), str(d["message"]))
	}
	out.WriteString("\n## Symbols\n\n")
	for _, n := range selected.Nodes {
		fmt.Fprintf(&out, "- %s: %s (`%s`)\n", n.Type, n.Label, n.ID)
	}
	out.WriteString("\n## Call chain\n\n")
	for _, e := range selected.Edges {
		fmt.Fprintf(&out, "- `%s` → `%s` (%s)\n", e.Source, e.Target, e.Label)
	}
	out.WriteString("\n## Complexity and operations\n\n")
	for _, n := range selected.Nodes {
		if n.Data["metrics"] != nil {
			m, _ := json.Marshal(n.Data["metrics"])
			fmt.Fprintf(&out, "- %s: %s\n", n.Label, m)
		}
		for _, key := range []string{"dbQueries", "httpCalls"} {
			if rows := objects(n.Data[key]); len(rows) > 0 {
				b, _ := json.Marshal(rows)
				fmt.Fprintf(&out, "  %s: %s\n", key, b)
			}
		}
	}
	cacheLines := []string{}
	for _, n := range selected.Nodes {
		for _, op := range objects(n.Data["cacheOps"]) {
			line := fmt.Sprintf("- %s %s", str(op["kind"]), str(op["method"]))
			switch str(op["keyKind"]) {
			case "none":
			case "computed":
				line += " (computed key)"
			default:
				line += fmt.Sprintf(" %q", str(op["key"]))
			}
			if store := str(op["store"]); store != "" {
				line += " store=" + store
			}
			if ttl := op["ttl"]; ttl != nil {
				line += fmt.Sprintf(" ttl=%vs", ttl)
			}
			tags := []string{}
			switch values := op["tags"].(type) {
			case []string:
				tags = values
			case []any:
				for _, v := range values {
					tags = append(tags, str(v))
				}
			}
			if len(tags) > 0 {
				line += " tags=" + strings.Join(tags, ",")
			}
			line += " (in " + n.Label + ")"
			cacheLines = append(cacheLines, line)
		}
	}
	if len(cacheLines) > 0 {
		out.WriteString("\n## Cache Operations\n\n" + strings.Join(cacheLines, "\n") + "\n")
	}
	structural := out.Len()
	remaining := max(0, maxBytes-structural)
	// Match the original allocation: dependencies get 15% of the remaining
	// space, shared by both ecosystems. Unspent space rolls to the second table.
	packageBudget := remaining * 15 / 100
	ecosystemRows := map[string][]map[string]any{}
	for _, p := range objects(scan.Graph.Meta["packages"]) {
		ecosystem := str(p["ecosystem"])
		ecosystemRows[ecosystem] = append(ecosystemRows[ecosystem], p)
	}
	firstShare := packageBudget
	if len(ecosystemRows["npm"]) > 0 {
		firstShare = packageBudget / 2
	}
	backend := contextPackageSection("go", ecosystemRows["go"], firstShare)
	frontend := contextPackageSection("npm", ecosystemRows["npm"], packageBudget-len(backend))
	out.WriteString(backend)
	out.WriteString(frontend)
	out.WriteString("\n## Source snippets\n\n")
	// Omission summaries and section headings are mandatory metadata too. A
	// tiny budget can fit symbols yet overflow after these truthful summaries.
	structural = out.Len()
	ordered := append([]Node{}, selected.Nodes...)
	if focal != nil {
		sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].ID == focal.ID && ordered[j].ID != focal.ID })
	}
	emitted := map[string]bool{}
	for _, n := range ordered {
		file := str(n.Data["file"])
		if file == "" || filepath.IsAbs(file) || !filepath.IsLocal(file) || emitted[file] {
			continue
		}
		content, ok := scan.Sources[file]
		if !ok {
			continue
		}
		emitted[file] = true
		label := ""
		if focal != nil && n.ID == focal.ID {
			start, end := number(n.Data["startLine"]), number(n.Data["endLine"])
			if start > 0 && end >= start {
				lines := strings.Split(content, "\n")
				if start <= len(lines) {
					end = min(end, len(lines))
					content = strings.Join(lines[start-1:end], "\n")
					label = fmt.Sprintf(" (focal excerpt, lines %d–%d)", start, end)
				}
			}
		}
		fence := contextSourceFence(content)
		heading := fmt.Sprintf("### %s%s\n\n%sgo\n", file, label, fence)
		closing := "\n" + fence + "\n\n"
		available := maxBytes - out.Len() - len(heading) - len(closing)
		if available <= 0 {
			break
		}
		marker := "\n… source truncated"
		if len(content) > available {
			if available < len(marker) {
				break
			}
			content = utf8Prefix(content, available-len(marker)) + marker
		}
		out.WriteString(heading)
		out.WriteString(content)
		out.WriteString(closing)
	}
	var focalID any
	if focal != nil {
		focalID = focal.ID
	}
	// Exports own their containers just like graph slices. Callers may annotate
	// an export without modifying the published snapshot used by other readers.
	return cloneMap(map[string]any{"project": scan.Manifest["project"], "nodeId": focalID, "nodes": selected.Nodes, "edges": selected.Edges, "packages": scan.Graph.Meta["packages"], "markdown": out.String(), "budget": budget, "structuralBudgetExceeded": structural > maxBytes, "diagnostics": scan.Diagnostics, "capabilities": scan.Capabilities}), nil
}

// Comments can contain Markdown examples. A fence longer than every run in the
// selected source keeps those examples inside the exported code block.
func contextSourceFence(source string) string {
	longest, run := 0, 0
	for i := range len(source) {
		if source[i] == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(3, longest+1))
}

// A table that cannot fit still identifies its ecosystem and omitted count.
// This explicit summary has the same mandatory-metadata exception as upstream.
func contextPackageSection(ecosystem string, rows []map[string]any, allowance int) string {
	if len(rows) == 0 {
		return ""
	}
	heading := fmt.Sprintf("\n## Packages (%s)\n\n", ecosystem)
	body := ""
	shown := 0
	for _, row := range rows {
		line := fmt.Sprintf("- %s: %s\n", str(row["name"]), str(row["version"]))
		remainder := len(rows) - shown - 1
		marker := ""
		if remainder > 0 {
			marker = fmt.Sprintf("… %d packages omitted\n", remainder)
		}
		if len(heading)+len(body)+len(line)+len(marker) > allowance {
			break
		}
		body += line
		shown++
	}
	if shown == 0 {
		return heading + fmt.Sprintf("… all %d packages omitted\n", len(rows))
	}
	if shown < len(rows) {
		body += fmt.Sprintf("… %d packages omitted\n", len(rows)-shown)
	}
	return heading + body
}

func utf8Prefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// Rules renders an editor-specific architecture guide; it performs no file writes.
func Rules(scan *Scan, target string) (string, error) {
	if scan == nil {
		return "", fmt.Errorf("no scan data")
	}
	switch target {
	case "claude", "cursor", "windsurf", "copilot", "junie", "aider", "agents", "codex":
	default:
		return "", fmt.Errorf("unknown rules target: %s", target)
	}
	var out strings.Builder
	if target == "cursor" {
		out.WriteString("---\ndescription: Go project architecture from Brain\nalwaysApply: true\n---\n\n")
	}
	fmt.Fprintf(&out, "# %s — architecture guide\n\nGenerated by Laravel Brain from source declarations. Re-scan after changes.\n\nRuntime: Go. %v routes, %v nodes, %v edges.\n\nUse gofmt, go vet and go test. Inspect source before changing behavior. Dynamic dispatch and generated code may not appear in this graph.\n\n## Routes\n\n", str(scan.Manifest["project"]), scan.Manifest["totalRoutes"], scan.Manifest["totalNodes"], scan.Manifest["totalEdges"])
	for _, n := range scan.Graph.Nodes {
		if n.Type == "route" {
			fmt.Fprintf(&out, "- %s → %v\n", n.Label, n.Data["handler"])
		}
	}
	out.WriteString("\n## Complexity hotspots\n\n")
	nodes := append([]Node{}, scan.Graph.Nodes...)
	sort.SliceStable(nodes, func(i, j int) bool {
		a, _ := nodes[i].Data["metrics"].(map[string]any)
		b, _ := nodes[j].Data["metrics"].(map[string]any)
		return number(a["cyclomaticComplexity"]) > number(b["cyclomaticComplexity"])
	})
	count := 0
	for _, n := range nodes {
		if n.Data["fatMethod"] == true {
			m, _ := n.Data["metrics"].(map[string]any)
			fmt.Fprintf(&out, "- %s: complexity %v, %v\n", n.Label, m["cyclomaticComplexity"], n.Data["file"])
			count++
			if count == 20 {
				break
			}
		}
	}
	packages, _ := json.MarshalIndent(scan.Graph.Meta["packages"], "", "  ")
	fmt.Fprintf(&out, "\n## Packages\n\n```json\n%s\n```\n", packages)
	return out.String(), nil
}
