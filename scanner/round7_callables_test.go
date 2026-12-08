package scanner_test

import (
	"os"
	"testing"
)

func TestRound7CallableValuesPreserveGoInvocationSemantics(t *testing.T) {
	source, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/scannercontracts/round7_callables.go")
	if err != nil {
		t.Fatal(err)
	}
	scan := scanFiles(t, map[string]string{"main.go": string(source), "helpers.go": "package scannercontracts;func CapturedFirst()string{return \"first\"};func CapturedSecond()string{return \"second\"}"})
	for _, name := range []string{"Round7LiteralVar", "Round7ParenthesizedLiteral", "Round7ParenthesizedImmediate", "Round7FutureParenthesizedClosure"} {
		t.Run(name, func(t *testing.T) {
			target := "CapturedSecond"
			if name == "Round7LiteralVar" {
				target = "CapturedFirst"
			}
			reachable := scan.Graph.Reachable([]string{"fn::example.test/app." + name}, -1)
			if !reachable["fn::example.test/app."+target] {
				t.Fatal("invoked closure missing from executable graph")
			}
		})
	}
	for _, name := range []string{"Round7PointerCall", "Round7PointerDereference"} {
		t.Run(name, func(t *testing.T) {
			if hasEdge(scan, "fn::example.test/app."+name, "fn::example.test/app.CapturedFirst", "calls") {
				t.Fatal("pointer-mutated callable frozen to its original function")
			}
		})
	}
	if scan.Graph.Reachable([]string{"fn::example.test/app.Round7UnusedLiteral"}, -1)["fn::example.test/app.CapturedSecond"] {
		t.Error("unused declared closure became executable")
	}
	if !hasEdge(scan, "fn::example.test/app.Round7CopiedBeforePointerWrite", "fn::example.test/app.CapturedFirst", "calls") {
		t.Fatal("independent copied callable lost its known target")
	}
}

func TestRound7CrossFileGlobalCallablePointersRemainUncertain(t *testing.T) {
	scan := scanFiles(t, map[string]string{
		"global.go": "package app;func First(){};func Second(){};var Selected=First",
		"calls.go":  "package app;func Invoke(){pointer:=&Selected;*pointer=Second;Selected();(*pointer)()}",
	})
	if hasEdge(scan, "fn::example.test/app.Invoke", "fn::example.test/app.First", "calls") {
		t.Fatal("mutable package callable became definite")
	}
}

func TestRound7AddressedConcreteReceiverKeepsItsStaticType(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
 import "net/http"
 func Invoke(){client:=http.Client{};pointer:=&client;pointer.Get("https://known.example/test")}
 `})
	if hasDiagnostic(scan, "indirect-callable") {
		t.Fatal("concrete http.Client mislabeled as a mutable function")
	}
	calls := dataList(t, fixtureNode(t, scan, "fn::example.test/app.Invoke"), "httpCalls")
	if len(calls) != 1 || calls[0]["host"] != "known.example" {
		t.Fatalf("taking concrete receiver address lost HTTP call: %v", calls)
	}
}
