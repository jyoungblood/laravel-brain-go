package scanner_test

import (
	"os"
	"testing"
)

func TestRound7InterfaceAliasesEmbeddedMethodsAndNamedValues(t *testing.T) {
	source, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/scannercontracts/round7_interfaces.go")
	if err != nil {
		t.Fatal(err)
	}
	scan := scanFiles(t, map[string]string{"main.go": string(source)})
	for _, caller := range []string{"Round7InvokeAlias", "Round7InvokeEmbedded"} {
		t.Run(caller, func(t *testing.T) {
			for _, target := range []string{"Round7Named.Value", "Round7Base.Value"} {
				if !hasEdge(scan, "fn::example.test/app."+caller, "fn::example.test/app."+target, "possible-call") {
					t.Errorf("missing interface candidate %s", target)
				}
			}
			if hasEdge(scan, "fn::example.test/app."+caller, "fn::example.test/app.Round7Wrong.Value", "") {
				t.Error("wrong signature accepted as candidate")
			}
		})
	}
	for _, listener := range []string{"Round7AliasListener", "Round7EmbeddedListener"} {
		t.Run(listener, func(t *testing.T) {
			for _, event := range []string{"Round7Named", "Round7Promoted"} {
				if !hasEdge(scan, "type::example.test/app."+event, "fn::example.test/app."+listener, "event-to-listener") {
					t.Errorf("native interface event %s missing", event)
				}
			}
			if hasEdge(scan, "type::example.test/app.Round7Wrong", "fn::example.test/app."+listener, "event-to-listener") {
				t.Error("wrong signature delivered")
			}
		})
	}
}

func TestRound7InterfaceCandidatesRejectHiddenAndAmbiguousMethods(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
 type Contract interface {Work() string}
 type First struct{};func(First)Work()string{return "first"}
 type Second struct{};func(Second)Work()string{return "second"}
 type Ambiguous struct{First;Second}
 type Hidden struct{First;Work func()string}
 type WrongResult struct{};func(WrongResult)Work()int{return 0}
 func Invoke(value Contract)string{return value.Work()}
 `})
	for _, name := range []string{"Ambiguous", "Hidden", "WrongResult"} {
		if hasEdge(scan, "type::example.test/app."+name, "type::example.test/app.Contract", "implements") {
			t.Errorf("%s incorrectly implements interface", name)
		}
	}
	if hasEdge(scan, "fn::example.test/app.Invoke", "fn::example.test/app.WrongResult.Work", "") {
		t.Fatal("mismatched result became a candidate")
	}
	for _, target := range []string{"First.Work", "Second.Work"} {
		if !hasEdge(scan, "fn::example.test/app.Invoke", "fn::example.test/app."+target, "possible-call") {
			t.Errorf("legitimate %s disappeared", target)
		}
	}
}
