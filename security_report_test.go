package brain

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestExternalReportFormatsAndAttribution(t *testing.T) {
	for _, tt := range []struct{ name, report string }{
		{"findings", `{"findings":[{"file":"handlers/a.go","line":5,"ruleId":"unsafe","message":"danger","severity":"high"}]}`},
		{"sarif", `{"version":"2.1.0","runs":[{"results":[{"ruleId":"unsafe","message":{"text":"danger"},"level":"error","locations":[{"physicalLocation":{"artifactLocation":{"uri":"handlers%2Fa.go"},"region":{"startLine":5}}}]}]}]}`},
		{"semgrep", `{"results":[{"path":"handlers/a.go","start":{"line":5},"check_id":"unsafe","extra":{"message":"danger","severity":"ERROR"}}]}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := testGraph()
			g.Node("fn::handler").Data["file"] = "handlers/a.go"
			g.Node("fn::handler").Data["startLine"] = 3
			g.Node("fn::handler").Data["endLine"] = 7
			g.Node("type::owner").Data["file"] = "handlers/a.go"
			g.Node("type::owner").Data["startLine"] = 1
			g.Node("type::owner").Data["endLine"] = 100
			count, err := ApplySecurityReport(&g, []byte(tt.report), "report.json")
			if err != nil || count != 1 {
				t.Fatal(count, err)
			}
			sec := g.Node("fn::handler").Data["security"].(map[string]any)
			if sec["riskLevel"] != "high" || len(objects(sec["issues"])) != 1 {
				t.Fatal(sec)
			}
			if g.Node("type::owner").Data["security"] != nil {
				t.Fatal("finding attached to broad owner instead of narrow method")
			}
			route := g.Node("route").Data["security"].(map[string]any)
			if route["riskLevel"] != "high" {
				t.Fatal(route)
			}
			if _, err := ApplySecurityReport(&g, []byte(tt.report), "report.json"); err != nil {
				t.Fatal(err)
			}
			sec = g.Node("fn::handler").Data["security"].(map[string]any)
			if len(objects(sec["issues"])) != 1 {
				t.Fatal("duplicate finding")
			}
		})
	}
}
func TestExternalReportsFailAtomically(t *testing.T) {
	for _, report := range []string{`{}`, `null`, `{"findings":null}`, `{"findings":{}}`, `{"findings":[{"ruleId":"x"}]}`, `{"errors":["failed"],"results":[]}`, `{"runs":[{"results":[],"invocations":[{"executionSuccessful":false}]}]}`, `{"runs":[{"results":[],"invocations":[{"toolConfigurationNotifications":[{"level":"error"}]}]}]}`, `{"runs":[{}]}`} {
		g := testGraph()
		before, _ := json.Marshal(g)
		if _, err := ApplySecurityReport(&g, []byte(report), "bad.json"); err == nil {
			t.Fatalf("accepted %s", report)
		}
		after, _ := json.Marshal(g)
		if !reflect.DeepEqual(before, after) {
			t.Fatal("invalid report changed graph")
		}
	}
}
func TestExternalReportUnmatchedPathsRemainReportFindings(t *testing.T) {
	for _, file := range []string{"../../secrets.go", "file:///private/secrets.go", "/tmp/secrets.go", "..%2fescape.go", "unscanned.go"} {
		g := testGraph()
		report, _ := json.Marshal(map[string]any{"findings": []map[string]any{{"file": file, "ruleId": "audit", "message": "review", "severity": "critical"}}})
		n, err := ApplySecurityReport(&g, report, "audit.json")
		if err != nil || n != 1 {
			t.Fatal(err)
		}
		found := false
		for _, node := range g.Nodes {
			if node.Data["externalReport"] == "audit.json" {
				found = true
				if node.Data["file"] != nil {
					t.Fatal("unmatched source exposed")
				}
			}
		}
		if !found {
			t.Fatal("finding disappeared")
		}
	}
}
