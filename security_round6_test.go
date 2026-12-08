package brain

import (
	"encoding/json"
	"testing"
)

func TestRound6ReportPathsRespectProducerEncoding(t *testing.T) {
	for _, format := range []string{"findings", "semgrep", "sarif"} {
		t.Run(format, func(t *testing.T) {
			graph := Graph{Nodes: []Node{
				{ID: "literal", Type: "action", Data: map[string]any{"file": "100%20risk.go", "startLine": 1, "endLine": 10}},
				{ID: "decoded", Type: "action", Data: map[string]any{"file": "100 risk.go", "startLine": 1, "endLine": 10}},
			}}
			var report string
			want := "literal"
			switch format {
			case "findings":
				report = `{"findings":[{"file":"100%20risk.go","line":2,"ruleId":"risk","message":"finding"}]}`
			case "semgrep":
				report = `{"results":[{"path":"100%20risk.go","start":{"line":2},"check_id":"risk","extra":{"message":"finding"}}]}`
			case "sarif":
				report = `{"runs":[{"results":[{"ruleId":"risk","message":{"text":"finding"},"locations":[{"physicalLocation":{"artifactLocation":{"uri":"100%20risk.go"},"region":{"startLine":2}}}]}]}]}`
				want = "decoded"
			}
			if _, err := ApplySecurityReport(&graph, []byte(report), format); err != nil {
				t.Fatal(err)
			}
			for _, node := range graph.Nodes {
				raw, _ := json.Marshal(node.Data["security"])
				security, _ := node.Data["security"].(map[string]any)
				count := len(objects(security["issues"]))
				if (node.ID == want) != (count == 1) {
					t.Errorf("%s security=%s; finding belongs to %s", node.ID, raw, want)
				}
			}
		})
	}
}
