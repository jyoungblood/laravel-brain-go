package scanner_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestActionClassificationConfigurationAndEntryMethods(t *testing.T) {
	root := project(t, map[string]string{"actions/actions.go": `package actions
type Create struct{};func(Create)Handle(){}
type Multiple struct{};func(Multiple)Handle(){};func(Multiple)Execute(){}
type Private struct{};func(Private)handle(){};func(Private)Invoke(){}`, "actions/nested/nested.go": "package nested\ntype Refund struct{};func(Refund)Execute(){}", "services/service.go": "package services\ntype Plain struct{}", "handlers/handler.go": `package handlers
import "example.test/app/actions"
func Handler(){actions.Create{}.Handle()}`})
	on, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findKind(on, "action_class")) != 4 {
		t.Fatalf("actions %v", findKind(on, "action_class"))
	}
	if fixtureNode(t, on, "type::example.test/app/actions.Create").Data["entryMethod"] != "Handle" || fixtureNode(t, on, "type::example.test/app/actions.Private").Data["entryMethod"] != "Invoke" {
		t.Fatal("entry selection")
	}
	if fixtureNode(t, on, "type::example.test/app/actions.Multiple").Data["entryMethod"] != nil {
		t.Fatal("ambiguous entry guessed")
	}
	if fixtureNode(t, on, "type::example.test/app/services.Plain").Type != "service" {
		t.Fatal("outside root reclassified")
	}
	off, err := scanner.Scan(context.Background(), root, scanner.Options{DisableActions: true})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := scanner.Scan(context.Background(), root, scanner.Options{ActionDirectories: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(findKind(off, "action_class")) != 0 || !reflect.DeepEqual(off.Graph.Nodes, empty.Graph.Nodes) {
		t.Fatal("disabled actions differs from empty configured roots")
	}
	if fixtureNode(t, off, "fn::example.test/app/handlers.Handler").Type != "action" {
		t.Fatal("controller action changed")
	}
	for _, e := range on.Graph.Edges {
		if e.Source == "fn::example.test/app/handlers.Handler" && e.Target == "fn::example.test/app/actions.Create.Handle" && e.Label != "runs" {
			t.Fatal("action invocation label", e)
		}
	}
}
func TestActionRootsCanUsePackageGlobs(t *testing.T) {
	root := project(t, map[string]string{"modules/billing/operations/job.go": "package operations\ntype Charge struct{};func(Charge)Execute(){}", "modules/shipping/operations/job.go": "package operations\ntype Ship struct{};func(Ship)Handle(){}", "operations/other.go": "package operations\ntype Other struct{}"})
	s, err := scanner.Scan(context.Background(), root, scanner.Options{ActionDirectories: []string{"modules/*/operations"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(findKind(s, "action_class")) != 2 {
		t.Fatal(findKind(s, "action_class"))
	}
	if fixtureNode(t, s, "type::example.test/app/operations.Other").Type != "service" {
		t.Fatal("root containment not anchored")
	}
}
func TestSourceDirectoriesAreAnchoredDeduplicatedAndFresh(t *testing.T) {
	root := project(t, map[string]string{"modules/a/code/a.go": "package code\nfunc A(){}", "modules/b/code/b.go": "package code\nfunc B(){}", "notmodules/a/code/bad.go": "package bad\nfunc Wrong(){}", "main.go": "package main"})
	opts := scanner.Options{SourceDirectories: []string{"modules/*/code", "modules/a", "missing", filepath.Join(root, "modules/a/code")}}
	s, err := scanner.Scan(context.Background(), root, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Graph.Nodes) != 2 {
		t.Fatal(s.Graph.Nodes)
	}
	if err := os.MkdirAll(filepath.Join(root, "modules/c/code"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "modules/c/code/c.go"), []byte("package code\nfunc C(){}"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err = scanner.Scan(context.Background(), root, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Graph.Nodes) != 3 {
		t.Fatal("new directory not discovered", s.Graph.Nodes)
	}
	empty, err := scanner.Scan(context.Background(), root, scanner.Options{SourceDirectories: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Graph.Nodes) != 0 {
		t.Fatal(empty.Graph.Nodes)
	}
}
func TestInProjectLocalModulesAreFollowedWithoutExecutingCode(t *testing.T) {
	root := project(t, map[string]string{"go.mod": "module example.test/app\ngo 1.27\nrequire example.test/billing v0.0.0\nreplace example.test/billing => \"./local packages/billing\"\n", "main.go": "package main\nimport \"example.test/billing\"\nfunc Handler(){billing.Charge()}\nfunc init(){panic(\"must not execute\")}", "local packages/billing/go.mod": "module example.test/billing\ngo 1.27\n", "local packages/billing/billing.go": "package billing\nfunc Charge(){}", "unrelated/go.mod": "module unrelated", "unrelated/bad.go": "not valid Go"})
	s, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasEdge(s, "fn::example.test/app.Handler", "fn::example.test/billing.Charge", "calls") {
		t.Fatal("local module dependency lost")
	}
	if !hasDiagnostic(s, "nested-module") {
		t.Fatal("unrelated module not excluded")
	}
}
func TestServiceProviderCanBeDisabled(t *testing.T) {
	root := project(t, map[string]string{"providers/provider.go": `package providers
import "go.laravel.com"
type Provider struct{};func(Provider)Register(r *laravel.Registrar)error{return nil}`})
	on, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	off, err := scanner.Scan(context.Background(), root, scanner.Options{DisableServiceProviders: true})
	if err != nil {
		t.Fatal(err)
	}
	if fixtureNode(t, on, "type::example.test/app/providers.Provider").Type != "service_provider" || fixtureNode(t, off, "type::example.test/app/providers.Provider").Type != "service" {
		t.Fatal("provider flag ignored")
	}
}

func TestTypedPackageServicesResolveWithoutStringBindings(t *testing.T) {
	root := project(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com")
type Client struct{};func(*Client)Charge(){}
type Provider struct{Client *Client}
func(p *Provider)Register(r *laravel.Registrar)error{r.Services(p.Client);return nil}
func Handler(ctx context.Context){laravel.ServicesOf[*Client](ctx).Charge()}`})
	s, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasEdge(s, "fn::example.test/app.Handler", "fn::example.test/app.Client.Charge", "calls") {
		t.Fatal("typed service lookup lost")
	}
	provider := fixtureNode(t, s, "type::example.test/app.Provider")
	bindings := dataList(t, provider, "bindings")
	if len(bindings) != 1 || bindings[0]["concrete"] != "example.test/app.Client" || provider.Data["provider"].(map[string]any)["deferred"] != false {
		t.Fatal(provider.Data)
	}
	disabled, err := scanner.Scan(context.Background(), root, scanner.Options{DisableServiceProviders: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(dataList(t, fixtureNode(t, disabled, provider.ID), "bindings")) != 1 {
		t.Fatal("provider annotation switch erased explicit typed registration")
	}
}

func TestReplacedModuleSymlinkRetainsCanonicalActionClassification(t *testing.T) {
	root := project(t, map[string]string{"go.mod": "module example.test/app\ngo 1.27\nreplace example.test/billing => ./vendor/acme/billing\n", "packages/billing/go.mod": "module example.test/billing\ngo 1.27\n", "packages/billing/actions/charge.go": "package actions\ntype Charge struct{};func(Charge)Handle(){}", "main.go": "package app\nimport \"example.test/billing/actions\"\nfunc Call(){actions.Charge{}.Handle()}"})
	if err := os.MkdirAll(filepath.Join(root, "vendor/acme"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "packages/billing"), filepath.Join(root, "vendor/acme/billing")); err != nil {
		t.Fatal(err)
	}
	s, err := scanner.Scan(context.Background(), root, scanner.Options{ActionDirectories: []string{"packages/*/actions"}})
	if err != nil {
		t.Fatal(err)
	}
	actions := findKind(s, "action_class")
	if len(actions) != 1 || actions[0].ID != "type::example.test/billing/actions.Charge" || actions[0].Data["entryMethod"] != "Handle" {
		t.Fatal(actions)
	}
	if !hasEdge(s, "fn::example.test/app.Call", "fn::example.test/billing/actions.Charge.Handle", "calls") {
		t.Fatal("symlink-replaced import lost")
	}
}

func TestActionsRespectNativeKindsAndEmptyRoots(t *testing.T) {
	s := scanFiles(t, map[string]string{"actions/types.go": `package actions
import("context";"go.laravel.com/queue";"go.laravel.com/validation")
type Job struct{};func(Job)Handle(context.Context)error{return nil};func(Job)JobOptions()queue.Options{return queue.Options{}}
type Form struct{Name string};func(f *Form)Rules()validation.Rules{return validation.Rules{&f.Name:validation.Required}}
`, "main.go": `package app
import("go.laravel.com";"example.test/app/actions")
var options=laravel.Options{Jobs:[]any{actions.Job{}}}`})
	if fixtureNode(t, s, "type::example.test/app/actions.Job").Type != "job" || fixtureNode(t, s, "type::example.test/app/actions.Form").Type != "validation_request" {
		t.Fatal("actions overrode native kind")
	}
	root := project(t, map[string]string{"actions/constants.go": "package actions\nconst Version=1"})
	empty, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findKind(empty, "action_class")) != 0 {
		t.Fatal(empty.Graph.Nodes)
	}
	files, err := scanner.Scan(context.Background(), root, scanner.Options{SourceDirectories: []string{"actions/constants.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(files.Graph.Nodes) != 0 || len(files.Sources) != 1 {
		t.Fatal("file accepted as directory", files.Sources)
	}
}
