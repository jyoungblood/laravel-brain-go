package brain

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestUsagesDeduplicatesCallersAndGroupsFiles(t *testing.T) {
	g := testGraph()
	g.Edges = append(g.Edges, testEdge("fn::handler", "model::Order", "queries"), testEdge("model::Order", "model::Order", "self"))
	g.Nodes = append(g.Nodes, testNode("other", "service"), testNode("external", "service"))
	g.Node("other").Data["file"] = "fn::handler.go"
	delete(g.Node("external").Data, "file")
	g.Edges = append(g.Edges, testEdge("other", "model::Order", "calls"), testEdge("external", "model::Order", "references"))
	result, err := Usages(&g, "model::Order")
	if err != nil {
		t.Fatal(err)
	}
	if result["usageCount"] != 3 || result["fileCount"] != 1 || result["nodeId"] != "model::Order" || result["file"] != "model::Order.go" {
		t.Fatal(result)
	}
	files := objects(result["files"])
	if len(files) != 2 {
		t.Fatal(files)
	}
	for _, file := range files {
		if file["file"] == "fn::handler.go" {
			if file["count"] != 2 {
				t.Fatal(file)
			}
			for _, u := range objects(file["usages"]) {
				if u["nodeId"] == "fn::handler" {
					if u["edgeType"] != "calls, queries" || u["edgeLabel"] != "calls, queries" {
						t.Fatal(u)
					}
				}
			}
		}
	}
	empty, err := Usages(&g, "fn::sibling")
	if err != nil || empty["usageCount"] != 1 {
		t.Fatal(empty, err)
	}
	orphan, err := Usages(&g, "external")
	if err != nil || orphan["usageCount"] != 0 || len(objects(orphan["files"])) != 0 {
		t.Fatal(orphan, err)
	}
	if result, err := Usages(&g, "missing"); err != nil || result != nil {
		t.Fatal("unknown node must return null", result, err)
	}
}
func TestContextUsesCapturedSourceAndFocalExcerpt(t *testing.T) {
	g := testGraph()
	g.Node("fn::handler").Data["startLine"] = 3
	g.Node("fn::handler").Data["endLine"] = 4
	g.Node("route").Data["uri"] = "/orders"
	g.Node("route").Data["name"] = "orders.index"
	scan := BuildScan(g, map[string]string{"fn::handler.go": "package x\n// prefix\nfunc Handler() {\n captured()\n}\n// suffix"}, nil)
	result, err := Context(scan, "fn::handler", "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	markdown := str(result["markdown"])
	for _, want := range []string{"focal excerpt, lines 3–4", "func Handler()", "captured()", "Source-only scan", "Go architecture"} {
		if !strings.Contains(markdown, want) {
			t.Fatalf("missing %q: %s", want, markdown)
		}
	}
	if strings.Contains(markdown, "// suffix") || strings.Contains(markdown, "// prefix") {
		t.Fatal("focal source not bounded")
	}
	for _, route := range []string{"/orders", "orders.index", "ROUTE"} {
		r, err := Context(scan, "", route, 1000)
		if err != nil || r["nodeId"] != "route" {
			t.Fatal(r, err)
		}
	}
	for _, args := range [][2]string{{"missing", ""}, {"", "/missing"}, {"missing", "/orders"}} {
		if _, err := Context(scan, args[0], args[1], 1000); err == nil {
			t.Fatal("bad context selection accepted")
		}
	}
	if scan.Graph.Node("fn::sibling") == nil {
		t.Fatal("context mutated scan")
	}
}

func TestContextNodeSelectionTakesPrecedenceOverRoute(t *testing.T) {
	scan := BuildScan(testGraph(), nil, nil)
	for _, route := range []string{"ROUTE", "/does-not-exist"} {
		result, err := Context(scan, "fn::handler", route, 1000)
		if err != nil || result["nodeId"] != "fn::handler" {
			t.Fatalf("node selection lost to route %q: result=%v err=%v", route, result, err)
		}
	}
}
func TestContextBudgetUnicodeDependenciesAndUnsafeSources(t *testing.T) {
	g := Graph{Meta: map[string]any{"project": "日本語", "packages": []map[string]any{{"name": "go.laravel.com", "version": "v0.2.0", "ecosystem": "go"}, {"name": "react", "version": "19", "ecosystem": "npm"}}}, Nodes: []Node{testNode("fn::a", "service")}, Edges: []Edge{}}
	g.Nodes[0].Data["file"] = "a.go"
	g.Nodes[0].Data["cacheOps"] = []map[string]any{{"kind": "read", "method": "Get", "key": "", "keyKind": "computed"}}
	scan := BuildScan(g, map[string]string{"a.go": strings.Repeat("世界", 2000)}, nil)
	result, err := Context(scan, "fn::a", "", 500)
	if err != nil {
		t.Fatal(err)
	}
	markdown := str(result["markdown"])
	if !utf8.ValidString(markdown) || len(markdown) > 2000 || !strings.Contains(markdown, "source truncated") || !strings.Contains(markdown, "Cache Operations") {
		t.Fatal(markdown)
	}
	for _, ecosystem := range []string{"Packages (go)", "Packages (npm)"} {
		if !strings.Contains(markdown, ecosystem) {
			t.Fatal("ecosystem hidden", markdown)
		}
	}
	for _, path := range []string{"../escape.go", "/absolute.go"} {
		scan.Graph.Nodes[0].Data["file"] = path
		scan.Sources[path] = "SECRET"
		r, _ := Context(scan, "fn::a", "", 500)
		if strings.Contains(str(r["markdown"]), "SECRET") {
			t.Fatal("unsafe source included")
		}
	}
}
func TestContextReportsStructuralBudgetOverflow(t *testing.T) {
	g := testGraph()
	g.Nodes[0].Label = strings.Repeat("x", 2200)
	scan := BuildScan(g, nil, nil)
	result, err := Context(scan, "", "", 500)
	if err != nil {
		t.Fatal(err)
	}
	if result["structuralBudgetExceeded"] != true || !strings.Contains(str(result["markdown"]), g.Nodes[0].Label) {
		t.Fatal("structure silently omitted")
	}
}
func TestRulesTargetsAndHotspots(t *testing.T) {
	g := testGraph()
	g.Node("fn::handler").Data["fatMethod"] = true
	g.Node("fn::handler").Data["metrics"] = map[string]any{"cyclomaticComplexity": 12}
	scan := BuildScan(g, nil, nil)
	for _, target := range []string{"claude", "cursor", "windsurf", "copilot", "junie", "aider", "agents", "codex"} {
		t.Run(target, func(t *testing.T) {
			s, err := Rules(scan, target)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"Runtime: Go", "gofmt", "go vet", "go test", "## Routes", "complexity 12", "## Packages"} {
				if !strings.Contains(s, want) {
					t.Fatalf("missing %s", want)
				}
			}
			if strings.HasPrefix(s, "---") != (target == "cursor") {
				t.Fatal("wrong frontmatter")
			}
		})
	}
	if _, err := Rules(scan, "unknown"); err == nil {
		t.Fatal("unknown target accepted")
	}
}

func TestContextCacheOperationsDescribeKnownAndUnknownKeys(t *testing.T) {
	g := testGraph()
	g.Node("fn::handler").Data["cacheOps"] = []map[string]any{
		{"kind": "read", "method": "Get", "key": "orders:count", "keyKind": "literal", "store": "redis", "tags": []string{"orders", "tenant"}, "ttl": 60},
		{"kind": "write", "method": "Put", "key": "", "keyKind": "computed"},
		{"kind": "invalidate", "method": "Flush", "key": "SHOULD_NOT_APPEAR", "keyKind": "none"},
	}
	scan := BuildScan(g, nil, nil)
	result, err := Context(scan, "fn::handler", "", 2000)
	if err != nil {
		t.Fatal(err)
	}
	s := str(result["markdown"])
	for _, want := range []string{"## Cache Operations", "read Get \"orders:count\"", "store=redis", "ttl=60s", "tags=orders,tenant", "write Put (computed key)", "invalidate Flush (in"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in %s", want, s)
		}
	}
	if strings.Contains(s, "SHOULD_NOT_APPEAR") {
		t.Fatal("keyless operation exported key")
	}
	delete(g.Node("fn::handler").Data, "cacheOps")
	result, _ = Context(BuildScan(g, nil, nil), "fn::handler", "", 2000)
	if strings.Contains(str(result["markdown"]), "## Cache Operations") {
		t.Fatal("empty cache section")
	}
}
func TestContextMissingAndDuplicateFiles(t *testing.T) {
	g := testGraph()
	g.Node("fn::handler").Data["file"] = "shared.go"
	g.Node("fn::Listener").Data["file"] = "shared.go"
	delete(g.Node("type::Event").Data, "file")
	scan := BuildScan(g, map[string]string{"shared.go": "UNIQUE_SOURCE_CONTENT"}, nil)
	result, err := Context(scan, "", "", 4000)
	if err != nil {
		t.Fatal(err)
	}
	s := str(result["markdown"])
	if strings.Count(s, "UNIQUE_SOURCE_CONTENT") != 1 {
		t.Fatal("file not emitted exactly once")
	}
	if strings.Contains(s, "### model::Order.go") {
		t.Fatal("missing file fabricated")
	}
}
func TestContextPackagesReserveBothEcosystems(t *testing.T) {
	g := Graph{Meta: map[string]any{"project": "packages"}, Nodes: []Node{testNode("fn::main", "service")}, Edges: []Edge{}}
	packages := []map[string]any{}
	for i := 0; i < 120; i++ {
		packages = append(packages, map[string]any{"name": fmt.Sprintf("vendor/package-with-a-longish-name-%d", i), "version": "v1", "ecosystem": "go"}, map[string]any{"name": fmt.Sprintf("@scope/frontend-package-with-a-longish-name-%d", i), "version": "v1", "ecosystem": "npm"})
	}
	g.Meta["packages"] = packages
	scan := BuildScan(g, map[string]string{"fn::main.go": "package main\n// FOCAL_SOURCE\n" + strings.Repeat("// filler\n", 1000)}, nil)
	for _, budget := range []int{100, 500, 2000} {
		t.Run(fmt.Sprint(budget), func(t *testing.T) {
			result, err := Context(scan, "fn::main", "", budget)
			if err != nil {
				t.Fatal(err)
			}
			text := str(result["markdown"])
			if result["budget"] != budget {
				t.Fatalf("changed requested budget: %v", result["budget"])
			}
			if budget >= 500 {
				if !strings.Contains(text, "FOCAL_SOURCE") || !strings.Contains(text, "source truncated") {
					t.Fatal("dependencies crowded out focal code", text)
				}
				if len(text) > budget*4 {
					t.Fatalf("%d bytes exceeds budget %d", len(text), budget*4)
				}
			}
			if budget == 2000 {
				for _, first := range []string{"- vendor/package-with-a-longish-name-0:", "- @scope/frontend-package-with-a-longish-name-0:"} {
					if !strings.Contains(text, first) {
						t.Fatalf("missing actual package row %s", first)
					}
				}
			}
			for _, ecosystem := range []string{"go", "npm"} {
				heading := "## Packages (" + ecosystem + ")"
				_, section, ok := strings.Cut(text, heading)
				if !ok {
					t.Fatalf("missing %s", heading)
				}
				section, _, _ = strings.Cut(section, "\n## ")
				shown := 0
				for _, line := range strings.Split(section, "\n") {
					if strings.HasPrefix(line, "- ") {
						shown++
					}
				}
				match := regexp.MustCompile(`… (?:all )?(\d+) packages omitted`).FindStringSubmatch(section)
				if len(match) != 2 {
					t.Fatal("missing precise omission count", section)
				}
				omitted, _ := strconv.Atoi(match[1])
				if shown+omitted != 120 {
					t.Fatalf("%s shown=%d omitted=%d", ecosystem, shown, omitted)
				}
				if budget == 100 && ecosystem == "npm" && (!strings.Contains(section, "all 120 packages omitted") || shown != 0) {
					t.Fatal("tiny budget must retain frontend omission summary", section)
				}
			}
		})
	}
}

func TestIntelligenceMissingScan(t *testing.T) {
	if _, err := Usages(nil, "x"); err == nil {
		t.Fatal("missing graph accepted")
	}
	if _, err := Context(nil, "", "", 500); err == nil {
		t.Fatal("missing context accepted")
	}
	if _, err := Rules(nil, "agents"); err == nil {
		t.Fatal("missing rules input accepted")
	}
}
func TestUsagesDistinctFilesAndFilelessCallers(t *testing.T) {
	g := testGraph()
	for _, id := range []string{"a", "b", "c", "d"} {
		n := testNode(id, "service")
		if id == "c" || id == "d" {
			delete(n.Data, "file")
		}
		g.Nodes = append(g.Nodes, n)
		g.Edges = append(g.Edges, testEdge(id, "fn::sibling", "calls"))
	}
	result, err := Usages(&g, "fn::sibling")
	if err != nil {
		t.Fatal(err)
	}
	if result["fileCount"] != 3 || result["usageCount"] != 5 || len(objects(result["files"])) != 5 {
		t.Fatal(result)
	}
}
