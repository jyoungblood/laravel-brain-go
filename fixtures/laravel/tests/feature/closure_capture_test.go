package feature_test

import (
	contracts "app/tests/feature/testdata/scannercontracts"
	"testing"
)

func TestNativeClosuresReadCapturedVariablesAtInvocation(t *testing.T) {
	if got := contracts.InvokeCapturedLater(); got != "second" {
		t.Fatalf("late capture=%q", got)
	}
	if got := contracts.InvokeCapturedStable(); got != "first" {
		t.Fatalf("stable capture=%q", got)
	}
	if got := contracts.InvokeCapturedThroughEarlierClosure(); got != "second" {
		t.Fatalf("nested writer=%q", got)
	}
	if got := contracts.InvokeCapturedWithShadow(); got != "first" {
		t.Fatalf("shadow capture=%q", got)
	}
	if got := contracts.InvokeCapturedThroughPointer(); got != "second" {
		t.Fatalf("pointer capture=%q", got)
	}
	if got := contracts.CaptureLoopValues(); len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Fatalf("loop captures=%v", got)
	}
	if got := contracts.InvokeCapturedReplacementClosure(); got != "second" {
		t.Fatalf("replacement closure=%q", got)
	}
	if got := contracts.InvokeCapturedThroughParenthesizedPointer(); got != "second" {
		t.Fatalf("parenthesized pointer=%q", got)
	}
	if got := contracts.InvokeCapturedParenthesizedAssignment(); got != "second" {
		t.Fatalf("parenthesized assignment=%q", got)
	}
}
