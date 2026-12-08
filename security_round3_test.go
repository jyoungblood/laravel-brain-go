package brain

import (
	"encoding/json"
	"testing"
)

func TestReportReplacementMovesFindingBetweenSourceAndReportNode(t *testing.T) {
	graph := testGraph()
	handler := graph.Node("fn::handler")
	handler.Data["file"] = "handler.go"
	handler.Data["startLine"] = 2
	handler.Data["endLine"] = 4
	for _, line := range []int{3, 50, 3} {
		raw, _ := json.Marshal(map[string]any{"findings": []map[string]any{{"file": "handler.go", "line": line, "ruleId": "audit", "message": "review", "severity": "critical"}}})
		if _, err := ApplySecurityReport(&graph, raw, "audit.json"); err != nil {
			t.Fatal(err)
		}
		issues, risk := securityIssues(graph)
		if len(issues) != 1 || risk != "critical" {
			t.Fatalf("line%d findings=%v risk=%s", line, issues, risk)
		}
		external := 0
		for _, node := range graph.Nodes {
			if node.Data["externalReport"] == "audit.json" {
				external++
			}
		}
		if (external == 1) != (line == 50) {
			t.Fatalf("line%d external nodes=%d", line, external)
		}
		routeIssues, _ := securityIssues(Graph{Nodes: []Node{*graph.Node("route")}})
		if (len(routeIssues) == 1) != (line == 3) {
			t.Fatalf("line%d route retained stale or missing finding: %v", line, routeIssues)
		}
	}
}
