package scanner

import (
	"os"
	"strings"
	"testing"
)

func TestParenthesizedAssignmentsPreserveBindingIdentity(t *testing.T) {
	source, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/scannercontracts/assignment_values.go")
	if err != nil {
		t.Fatal(err)
	}
	scan := effectsScan(t, string(source), Options{})
	targets := []string{}
	for _, edge := range scan.Graph.Edges {
		if edge.Source == "fn::app/handlers.ParenthesizedFunctionAssignment" && edge.Type == "calls" {
			targets = append(targets, edge.Target)
		}
	}
	if len(targets) != 1 || targets[0] != "fn::app/handlers.AssignmentSecond" {
		t.Fatalf("assigned call targets=%v", targets)
	}
	calls := effectsRows(t, effectNode(t, scan, "ParenthesizedHTTPRequest"), "httpCalls")
	if len(calls) != 1 || calls[0]["url"] != "https://assignment.test/second" {
		t.Fatalf("compound assignment metadata=%v", calls)
	}
	swapped := map[string]int{}
	for _, edge := range scan.Graph.Edges {
		if edge.Source == "fn::app/handlers.ParenthesizedFunctionSwap" && edge.Type == "calls" {
			swapped[strings.TrimPrefix(edge.Target, "fn::app/handlers.")]++
		}
	}
	if swapped["AssignmentFirst"] != 1 || swapped["AssignmentSecond"] != 1 || len(swapped) != 2 {
		t.Fatalf("swap targets=%v", swapped)
	}
}
