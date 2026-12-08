package scanner_test

import "testing"

func TestConditionalAssignmentsPreservePossibleCalls(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package app
func A(){};func B(){};func C(){}
func If(v bool){fn:=A;if v{fn=B};fn()}
func Else(v bool){fn:=A;if v{fn=B}else{fn=C};fn()}
func Loop(v bool){fn:=A;for v{fn=B};fn()}
func Range(v []int){fn:=A;for range v{fn=B};fn()}
func Switch(v int){fn:=A;switch v{case 1:fn=B;case 2:fn=C};fn()}
func Select(ch chan int){fn:=A;select{case <-ch:fn=B;default:fn=C};fn()}
func Shadow(v bool){fn:=A;if v{fn:=B;fn()};fn()}
func Closure(){fn:=A;unused:=func(){fn=B};_=unused;fn()}
func Alias(v bool){fn:=A;if v{fn=B};other:=fn;other()}
`})
	for _, tc := range []struct {
		name    string
		targets []string
	}{{"If", []string{"A", "B"}}, {"Else", []string{"B", "C"}}, {"Loop", []string{"A", "B"}}, {"Range", []string{"A", "B"}}, {"Switch", []string{"A", "B", "C"}}, {"Select", []string{"B", "C"}}, {"Alias", []string{"A", "B"}}} {
		for _, target := range tc.targets {
			if !hasEdge(s, "fn::example.test/app."+tc.name, "fn::example.test/app."+target, "possible-call") {
				t.Errorf("%s missing possible %s", tc.name, target)
			}
		}
		for _, target := range []string{"A", "B", "C"} {
			if hasEdge(s, "fn::example.test/app."+tc.name, "fn::example.test/app."+target, "calls") {
				t.Errorf("%s guesses definite %s", tc.name, target)
			}
		}
	}
	if !hasEdge(s, "fn::example.test/app.Shadow", "fn::example.test/app.A", "calls") || !hasEdge(s, "fn::example.test/app.Shadow", "fn::example.test/app.B", "calls") {
		t.Fatal("branch shadow leaked")
	}
	if !hasEdge(s, "fn::example.test/app.Closure", "fn::example.test/app.A", "calls") || hasEdge(s, "fn::example.test/app.Closure", "fn::example.test/app.B", "") {
		t.Fatal("uninvoked closure mutated parent binding")
	}
	if !hasDiagnostic(s, "conditional-binding") {
		t.Fatal("uncertainty omitted")
	}
}

func TestConditionalConcreteReceiversDoNotGuessLastAssignment(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package app
type Runner interface{Run()};type First struct{};func(First)Run(){}
type Second struct{};func(Second)Run(){}
func Call(v bool){var x Runner=First{};if v{x=Second{}};x.Run()}
`})
	for _, typ := range []string{"First", "Second"} {
		if !hasEdge(s, "fn::example.test/app.Call", "fn::example.test/app."+typ+".Run", "possible-call") {
			t.Fatal("missing", typ)
		}
		if hasEdge(s, "fn::example.test/app.Call", "fn::example.test/app."+typ+".Run", "calls") {
			t.Fatal("guessed", typ)
		}
	}
}
