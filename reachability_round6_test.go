package brain

import "testing"

func TestRound6ReachabilityReportsOwnNestedContainers(t *testing.T) {
	entries := []EntryPoint{{Kind: "route", Label: "Home", NodeIDs: []string{"route"}}}
	inventory := []DeclaredSymbol{{FQCN: "Unused", Kind: "service", UnfollowableReferences: []string{"source-evidence"}}}
	report := AnalyzeReachability(Graph{}, entries, inventory)
	report.EntryPoints[0].NodeIDs[0] = "changed"
	report.Unreached[0].UnfollowableReferences[0] = "changed"
	if entries[0].NodeIDs[0] != "route" || inventory[0].UnfollowableReferences[0] != "source-evidence" {
		t.Fatal("report aliases caller's nested evidence")
	}
}

func TestRound6ReachabilityTabOwnsNestedEvidence(t *testing.T) {
	report := ReachabilityReport{EntryPoints: []EntryPoint{{Kind: "route", Label: "Home", NodeIDs: []string{"route"}}}, Unreached: []DeclaredSymbol{{FQCN: "Unused", Kind: "service", UnfollowableReferences: []string{"source-evidence"}}}}
	tab := report.Tab(nil)
	for _, node := range tab.Nodes {
		if ids, ok := node.Data["nodeIds"].([]string); ok {
			ids[0] = "changed"
		}
		if refs, ok := node.Data["unfollowableReferences"].([]string); ok {
			refs[0] = "changed"
		}
	}
	if report.EntryPoints[0].NodeIDs[0] != "route" || report.Unreached[0].UnfollowableReferences[0] != "source-evidence" {
		t.Fatal("tab aliases report evidence")
	}
}

func TestRound6ReachabilityGroupsOwnNestedEvidence(t *testing.T) {
	report := ReachabilityReport{Unreached: []DeclaredSymbol{{FQCN: "Unused", Kind: "service", UnfollowableReferences: []string{"source-evidence"}}}}
	groups := report.Groups(false)
	groups[0].Symbols[0].UnfollowableReferences[0] = "changed"
	if report.Unreached[0].UnfollowableReferences[0] != "source-evidence" {
		t.Fatal("group aliases report evidence")
	}
}
