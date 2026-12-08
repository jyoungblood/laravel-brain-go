package scanner_test

import "testing"

func TestEmbeddedSelectorsUseNearestUnambiguousDeclaration(t *testing.T) {
	s := scanFiles(t, map[string]string{"base/base.go": `package base
type Service struct{};func(Service)Run(){};func(Service)private(){}
type Base struct{Service Service};func(Base)Serve(){};func(Base)Hidden(){}
`, "main.go": `package app
import "example.test/app/base"
type Middle struct{*base.Base};type Handler struct{Middle};type Override struct{Handler};func(Override)Serve(){}
type Other struct{};func(Other)Serve(){};type Ambiguous struct{Handler;Other}
type Left struct{Handler};type Right struct{Handler};type Diamond struct{Left;Right}
type Cycle struct{*Cycle}
func Call(h Handler,o Override,a Ambiguous,d Diamond,c Cycle,s base.Service){h.Serve();h.Service.Run();o.Serve();a.Hidden();d.Serve();c.Missing();s.private()}
`})
	caller := "fn::example.test/app.Call"
	for _, target := range []string{"fn::example.test/app/base.Base.Serve", "fn::example.test/app/base.Service.Run", "fn::example.test/app.Override.Serve", "fn::example.test/app/base.Base.Hidden"} {
		if !hasEdge(s, caller, target, "calls") {
			t.Error("missing", target)
		}
	}
	if hasEdge(s, caller, "fn::example.test/app/base.Service.private", "") {
		t.Fatal("private cross-package method resolved")
	}
	if !hasEdge(s, "type::example.test/app.Handler", "type::example.test/app.Middle", "embeds") {
		t.Fatal("embedding inventory absent")
	}
	// Isolate ambiguity: an unrelated valid call above must not mask a guessed edge.
	s = scanFiles(t, map[string]string{"main.go": `package app
type Base struct{};func(Base)Run(){};type Left struct{Base};type Right struct{Base};type Diamond struct{Left;Right};func Call(d Diamond){d.Run()}`})
	if hasEdge(s, "fn::example.test/app.Call", "fn::example.test/app.Base.Run", "") {
		t.Fatal("ambiguous diamond guessed")
	}
}
