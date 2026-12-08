package brain

import (
	"reflect"
	"strings"
	"testing"
)

func TestReachabilityEntriesWithoutNodeIDsAndNamedTargets(t *testing.T) {
	g := testGraph()
	inventory := []DeclaredSymbol{{FQCN: "fn::handler", Kind: "service"}, {FQCN: "type::Event", Kind: "event"}, {FQCN: "fn::sibling", Kind: "service"}, {FQCN: "only-name", Kind: "job"}}
	entries := []EntryPoint{{Kind: "route", Label: "entry", FQCN: "fn::handler"}, {Kind: "schedule", Label: "scheduled job", FQCN: "only-name"}}
	r := AnalyzeReachability(g, entries, inventory)
	if r.ClassesDeclared != 4 || r.ClassesReached != 3 || len(r.Unreached) != 1 || r.Unreached[0].FQCN != "fn::sibling" {
		t.Fatal(r)
	}
	if r.Unreached[0].UnfollowableReferences == nil {
		t.Fatal("caveats must be JSON array")
	}
}
func TestReachabilityGroupsAndSectionOrder(t *testing.T) {
	r := ReachabilityReport{EntryPoints: []EntryPoint{{Kind: "route", Label: "GET /"}}, Unreached: []DeclaredSymbol{{FQCN: "a", Kind: "service", UnfollowableReferences: []string{"config"}}, {FQCN: "b", Kind: "service", UnfollowableReferences: []string{"container-binding"}}, {FQCN: "c", Kind: "job", UnfollowableReferences: []string{}}, {FQCN: "d", Kind: "exception", UnfollowableReferences: []string{"dynamic-dispatch"}, TracerBlind: true}}}
	groups := r.Groups(false)
	if len(groups) != 2 || groups[0].Kind != "service" || len(groups[0].Symbols) != 2 || groups[1].Kind != "job" {
		t.Fatal(groups)
	}
	if g := r.Groups(true); len(g) != 1 || g[0].Kind != "exception" {
		t.Fatal(g)
	}
	tab := r.Tab(nil)
	for id, want := range map[string]string{
		"reachability::entry-points": "Entry points (1)", "reachability::entry-points::route": "Routes (1)",
		"reachability::unreached": "Nothing reaches these from an entry point (3)", "reachability::unreached::service": "Services (2)",
		"reachability::unfollowed": "Outside what the tracer follows (1)", "reachability::unfollowed::exception": "Exceptions (1)",
	} {
		if node := tab.Node(id); node == nil || node.Label != want {
			t.Fatalf("section %s=%v want %q", id, node, want)
		}
	}

	if err := tab.Validate(); err != nil {
		t.Fatal(err)
	}
	sections := []string{}
	for _, n := range tab.Nodes {
		if strings.HasPrefix(n.ID, "reachability::") && strings.Count(n.ID, "::") == 1 {
			sections = append(sections, n.ID)
		}
		if n.Type == "unreached_class" {
			if !strings.Contains(str(n.Data["note"]), "not about whether the code runs") || strings.Contains(str(n.Data["note"]), "dead") || n.Data["unfollowableReferences"] == nil {
				t.Fatal(n)
			}
		}
		if (n.Type == "unreached_group" || n.Type == "entry_point_group") && n.Data["kind"] != nil && n.Data["collapsedByDefault"] != true {
			t.Fatal("group expanded by default")
		}
		if n.Data["collapsedByDefault"] == true && n.Data["kind"] == nil {
			t.Fatal("root or member unexpectedly folded")
		}
		if n.Type == "unreached_class" {
			for _, symbol := range r.Unreached {
				if n.Data["fqcn"] == symbol.FQCN && !reflect.DeepEqual(n.Data["unfollowableReferences"], symbol.UnfollowableReferences) {
					t.Fatalf("caveat lost %v", n.Data)
				}
			}
		}
	}
	if !reflect.DeepEqual(sections, []string{"reachability::entry-points", "reachability::unreached", "reachability::unfollowed"}) {
		t.Fatal(sections)
	}
	empty := ReachabilityReport{}.Tab(nil)
	if len(empty.Nodes) != 0 || len(empty.Edges) != 0 {
		t.Fatal(empty)
	}
	only := ReachabilityReport{Unreached: []DeclaredSymbol{{FQCN: "a", Kind: "service", UnfollowableReferences: []string{}}}}.Tab(nil)
	if only.Node("reachability::entry-points") != nil || only.Node("reachability::unfollowed") != nil {
		t.Fatal("empty section present")
	}
}
func TestReachabilityCanBeDisabled(t *testing.T) {
	g := testGraph()
	g.Meta["reachabilityEnabled"] = false
	scan := BuildScan(g, nil, nil)
	if _, ok := scan.Tabs["reachability--inventory"]; ok {
		t.Fatal("disabled reachability produced a tab")
	}
}
func TestGraphIsolationAndOutsideTabs(t *testing.T) {
	g := testGraph()
	g.Nodes = append(g.Nodes, testNode("isolated", "service"))
	if got := g.IsolatedNodeCounts(); !reflect.DeepEqual(got, map[string]int{"service": 1}) {
		t.Fatal(got)
	}
	sub := g.Slice(g.Reachable([]string{"route"}, -1))
	counts := g.NodesOutsideTabs([]Graph{sub})
	if counts["model"] != 1 || counts["controller"] != 1 || counts["action"] != 1 || counts["service"] != 1 {
		t.Fatal(counts)
	}
	if len(g.NodesOutsideTabs([]Graph{g})) != 0 {
		t.Fatal("everything is already shown")
	}
	g.Nodes = g.Nodes[:len(g.Nodes)-1]
	if len(g.IsolatedNodeCounts()) != 0 {
		t.Fatal("wired graph reported isolated nodes")
	}
}
func TestMergeGraphsDeduplicatesAndRejectsConflicts(t *testing.T) {
	g := testGraph()
	a := g.Slice(map[string]bool{"route": true, "fn::handler": true})
	b := g.Slice(map[string]bool{"fn::handler": true, "model::Order": true})
	merged, err := MergeGraphs([]Graph{a, b, a})
	if err != nil || len(merged.Nodes) != 3 || len(merged.Edges) != 2 {
		t.Fatal(merged, err)
	}
	merged.Node("fn::handler").Data["changed"] = true
	if a.Node("fn::handler").Data["changed"] != nil {
		t.Fatal("merged data aliases input")
	}
	if _, err := MergeGraphs(nil); err == nil {
		t.Fatal("missing scan accepted")
	}
	b.Node("fn::handler").Label = "different"
	if _, err := MergeGraphs([]Graph{a, b}); err == nil {
		t.Fatal("conflicting shared node accepted")
	}
}
func TestScheduleRowsRetainMetadataOnlyForSchedules(t *testing.T) {
	g := testGraph()
	for _, id := range []string{"schedule-a", "schedule-b"} {
		n := testNode(id, "schedule")
		n.Data["schedule"] = map[string]any{"expression": "*/5 * * * *", "timezone": "UTC", "withoutOverlapping": true, "onOneServer": false}
		g.Nodes = append(g.Nodes, n)
	}
	scan := BuildScan(g, nil, nil)
	count := 0
	for _, entry := range objects(scan.Manifest["tabs"]) {
		if entry["category"] == "Schedule" {
			count++
			schedule, ok := entry["schedule"].(map[string]any)
			if !ok || schedule["expression"] != "*/5 * * * *" || schedule["timezone"] != "UTC" {
				t.Fatal(entry)
			}
			tab := scan.Tabs[str(entry["id"])]
			if len(tab.Nodes) != 1 {
				t.Fatal("schedule leaked other entry", tab)
			}
		} else if _, ok := entry["schedule"]; ok {
			t.Fatal("non-schedule row carries schedule")
		}
	}
	if count != 2 {
		t.Fatal("not one row per task", count)
	}
}

func TestEntryPointInventoryNativeIDsQueuedListenersAndScheduledJobs(t *testing.T) {
	g := Graph{Meta: map[string]any{}, Nodes: []Node{}, Edges: []Edge{}}
	for _, kind := range []string{"route", "command", "channel", "schedule"} {
		n := testNode(kind+"::native-id", kind)
		n.Data["symbol"] = kind + "::synthetic"
		g.Nodes = append(g.Nodes, n)
	}
	job := testNode("type::jobs.Send", "job")
	job.Data["symbol"] = "jobs.Send"
	g.Nodes = append(g.Nodes, job)
	queued := testNode("fn::Queued", "listener")
	queued.Data["queued"] = true
	queued.Data["symbol"] = "Queued"
	g.Nodes = append(g.Nodes, queued, testNode("fn::Sync", "listener"))
	second := testNode("schedule::command", "schedule")
	second.Data["symbol"] = "command-name"
	g.Nodes = append(g.Nodes, second)
	g.Edges = append(g.Edges, Edge{ID: "scheduled-job", Source: "schedule::native-id", Target: job.ID, Type: "schedule-to-job"})
	report, _ := reachability(g, nil)
	ids := map[string]EntryPoint{}
	for _, e := range report.EntryPoints {
		if len(e.NodeIDs) != 1 {
			t.Fatal(e)
		}
		ids[e.NodeIDs[0]] = e
	}
	for _, kind := range []string{"route", "command", "channel", "schedule"} {
		if ids[kind+"::native-id"].Kind != kind {
			t.Fatal("entry lost native graph identity", ids)
		}
	}
	if ids["fn::Queued"].FQCN != "Queued" {
		t.Fatal("queued listener not entry")
	}
	if _, ok := ids["fn::Sync"]; ok {
		t.Fatal("synchronous listener became root")
	}
	if ids["schedule::native-id"].FQCN != "jobs.Send" || ids["schedule::command"].FQCN != "" {
		t.Fatal("schedule targets", ids)
	}
}

func TestNativeTracerBlindInventoryKinds(t *testing.T) {
	g := Graph{Meta: map[string]any{}}
	for _, kind := range []string{"service_provider", "exception", "interface", "service"} {
		n := testNode("type::"+kind, kind)
		n.Data["symbol"] = kind
		g.Nodes = append(g.Nodes, n)
	}
	report, _ := reachability(g, nil)
	if len(report.Unreached) != 4 {
		t.Fatal(report)
	}
	for _, item := range report.Unreached {
		if item.TracerBlind != (item.Kind != "service") {
			t.Fatalf("blind kind=%s flag=%v", item.Kind, item.TracerBlind)
		}
	}
}

func TestReachabilityReferenceEvidenceRequiresReachedImplementer(t *testing.T) {
	g := Graph{Nodes: []Node{testNode("Controller", "service"), testNode("Contract", "interface")}, Edges: []Edge{testEdge("Controller", "Contract", "implements")}}
	inventory := []DeclaredSymbol{{FQCN: "Contract", Kind: "interface", TracerBlind: true}}
	for _, reached := range []bool{false, true} {
		var entries []EntryPoint
		if reached {
			entries = []EntryPoint{{Kind: "route", NodeIDs: []string{"Controller"}}}
		}
		report := AnalyzeReachability(g, entries, inventory)
		want := []string{}
		if reached {
			want = []string{"inherited-by-reached-class"}
		}
		if len(report.Unreached) != 1 || !reflect.DeepEqual(report.Unreached[0].UnfollowableReferences, want) {
			t.Fatalf("reached=%v report=%v", reached, report)
		}
	}
}
