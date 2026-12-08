package scanner_test

import "testing"

func TestNativeTypeInventoryPriorities(t *testing.T) {
	s := scanFiles(t, map[string]string{"jobs/types.go": "package jobs\ntype Job struct{};type Contract interface{Run()};type Alias=Job", "providers/provider.go": "package providers\nimport \"go.laravel.com\"\ntype Package struct{};func(Package)Register(*laravel.Registrar)error{return nil}", "handlers/middleware/auth.go": "package middleware\ntype Auth struct{}", "handlers/resources/resource.go": "package resources\ntype DTO struct{}", "handlers/handler.go": "package handlers\nfunc Show(){}", "support/error.go": "package support\ntype Failure struct{};func(Failure)Error()string{return \"failed\"}"})
	for _, tc := range []struct{ id, kind, surface string }{{"type::example.test/app/jobs.Job", "job", "struct"}, {"type::example.test/app/jobs.Contract", "interface", "interface"}, {"type::example.test/app/jobs.Alias", "service", "alias"}, {"type::example.test/app/providers.Package", "service_provider", "struct"}, {"type::example.test/app/handlers/middleware.Auth", "middleware", "struct"}, {"type::example.test/app/handlers/resources.DTO", "resource", "struct"}, {"type::example.test/app/support.Failure", "exception", "struct"}} {
		n := fixtureNode(t, s, tc.id)
		if n.Type != tc.kind || n.Data["surface"] != tc.surface {
			t.Error(tc, n)
		}
	}
	if fixtureNode(t, s, "fn::example.test/app/handlers.Show").Type != "action" {
		t.Fatal("handler action lost")
	}
}
func TestSamePackageAndImportedDependenciesResolveEqually(t *testing.T) {
	s := scanFiles(t, map[string]string{"services/service.go": `package services
type Plain struct{};func(Plain)Work(){}
type Container struct{Dependency *Plain};func(c Container)Run(){c.Dependency.Work()}
func Same(){Plain{}.Work()};func Local(){p:=Plain{};p.Work()};func Method(p *Plain){p.Work()};type Command struct{};func(Command)Handle(p *Plain){p.Work()}
`, "handlers/handler.go": `package handlers
import renamed "example.test/app/services"
func Imported(){renamed.Plain{}.Work()};func Method(p *renamed.Plain){p.Work()}
`})
	target := "fn::example.test/app/services.Plain.Work"
	for _, from := range []string{"services.Same", "services.Local", "services.Container.Run", "services.Method", "services.Command.Handle", "handlers.Imported", "handlers.Method"} {
		if !hasEdge(s, "fn::example.test/app/"+from, target, "calls") {
			t.Error("missing typed dependency", from)
		}
	}
}

func TestModelDiscoveryDoesNotFollowShadowedImportNames(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package app
import "go.laravel.com/model"
type Actual struct{ID int};type Plain struct{ID int};type Parameter struct{ID int}
type Fake struct{};func(Fake)Query[T any](){}
func Registered(){model.Query[Actual]()}
func Local(){model:=Fake{};model.Query[Plain]()}
func Argument(model Fake){model.Query[Parameter]()}
`})
	if fixtureNode(t, s, "model::example.test/app.Actual").Type != "model" {
		t.Fatal("real import missed")
	}
	for _, name := range []string{"Plain", "Parameter"} {
		if fixtureNode(t, s, "type::example.test/app."+name).Type != "service" {
			t.Fatal("shadowed alias promoted", name)
		}
	}
}
