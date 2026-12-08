package brain

import "testing"

func TestSecurityReportReplacementRetainsOtherReportsAndRemovesStaleNodes(t *testing.T) {
	g := testGraph()
	g.Node("fn::handler").Data["file"] = "handler.go"
	g.Node("fn::handler").Data["startLine"] = 1
	g.Node("fn::handler").Data["endLine"] = 10
	report := []byte(`{"findings":[{"file":"handler.go","line":5,"ruleId":"unsafe","message":"review","severity":"high"},{"file":"unmatched.go","ruleId":"dependency","message":"review","severity":"medium"}]}`)
	for _, label := range []string{"a.json", "b.json"} {
		if _, err := ApplySecurityReport(&g, report, label); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ApplySecurityReport(&g, []byte(`{"findings":[]}`), "a.json"); err != nil {
		t.Fatal(err)
	}
	for _, node := range g.Nodes {
		if node.Data["externalReport"] == "a.json" {
			t.Error("empty replacement retained obsolete external-report node")
		}
		sec, _ := node.Data["security"].(map[string]any)
		for _, issue := range objects(sec["issues"]) {
			if issue["report"] == "a.json" {
				t.Error("empty replacement retained obsolete finding")
			}
		}
	}
	if g.Node("fn::handler").Data["security"].(map[string]any)["riskLevel"] != "high" {
		t.Fatal("replacement removed other report's finding")
	}
	if _, err := ApplySecurityReport(&g, []byte(`{"findings":[]}`), "b.json"); err != nil {
		t.Fatal(err)
	}
	if issues, _ := securityIssues(g); len(issues) != 0 {
		t.Fatalf("clean reports retained stale findings: %v", issues)
	}
	if err := g.Validate(); err != nil {
		t.Fatal(err)
	}
}
