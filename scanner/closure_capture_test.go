package scanner_test

import (
	"os"
	"strings"
	"testing"
)

func TestClosuresDoNotFreezeMutableFunctionCaptures(t *testing.T) {
	source, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/scannercontracts/closure_capture.go")
	if err != nil {
		t.Fatal(err)
	}
	scan := scanFiles(t, map[string]string{"capture.go": string(source)})
	checked := map[string]bool{}
	for _, node := range scan.Graph.Nodes {
		if !strings.Contains(node.ID, "closure@") {
			continue
		}
		owner := ""
		for _, edge := range scan.Graph.Edges {
			if edge.Target == node.ID && edge.Type == "declares" {
				owner = edge.Source
			}
		}
		switch owner {
		case "fn::example.test/app.InvokeCapturedLater", "fn::example.test/app.InvokeCapturedThroughEarlierClosure", "fn::example.test/app.InvokeCapturedParenthesizedAssignment":
			// The mutation-only closure does not itself call either function.
			if !strings.Contains(strings.Split(scan.Sources["capture.go"], "\n")[node.Data["startLine"].(int)-1], "return selected()") {
				continue
			}
			checked[owner] = true
			if hasEdge(scan, node.ID, "fn::example.test/app.CapturedFirst", "calls") {
				t.Error("mutable closure capture frozen to old function")
			}
			if !hasEdge(scan, node.ID, "fn::example.test/app.CapturedSecond", "") {
				t.Error("actual later target missing from capture candidates")
			}
		case "fn::example.test/app.InvokeCapturedStable", "fn::example.test/app.InvokeCapturedWithShadow":
			checked[owner] = true
			if !hasEdge(scan, node.ID, "fn::example.test/app.CapturedFirst", "calls") {
				t.Error("stable closure target lost")
			}
		case "fn::example.test/app.InvokeCapturedThroughPointer", "fn::example.test/app.InvokeCapturedThroughParenthesizedPointer":
			checked[owner] = true
			if hasEdge(scan, node.ID, "fn::example.test/app.CapturedFirst", "calls") {
				t.Error("address-taken capture frozen despite indirect mutation")
			}
		}
	}
	for _, node := range scan.Graph.Nodes {
		if !strings.Contains(node.ID, "closure@") {
			continue
		}
		line := strings.Split(string(source), "\n")[node.Data["startLine"].(int)-1]
		if strings.Contains(line, "callbacks = append") {
			checked["loop"] = true
			if !hasEdge(scan, node.ID, "fn::example.test/app.CapturedSecond", "") || hasEdge(scan, node.ID, "fn::example.test/app.CapturedFirst", "calls") {
				t.Error("loop post assignment lost later iteration capture")
			}
		}
	}
	if len(checked) != 8 {
		t.Fatalf("expected eight distinct capture bodies, checked %v", checked)
	}
	if !hasDiagnostic(scan, "mutable-closure-capture") {
		t.Error("capture uncertainty not reported")
	}
	if reached := scan.Graph.Reachable([]string{"fn::example.test/app.InvokeCapturedReplacementClosure"}, -1); !reached["fn::example.test/app.CapturedSecond"] {
		t.Error("captured closure replacement omitted from executable candidates")
	}
}
