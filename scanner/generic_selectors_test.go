package scanner_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestGenericSelectorsMatchCompiledGoSource(t *testing.T) {
	source, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/scannercontracts/generic_selectors.go")
	if err != nil {
		t.Fatal(err)
	}
	scan := scanFiles(t, map[string]string{"generic.go": string(source)})
	for _, name := range []string{"GenericSelectedCall", "AliasSelectedCall", "EmbeddedSelectedCall", "GenericFieldSelectedCall", "GenericParameterCall", "RenamedGenericReceiverCall", "ExplicitGenericFunctionCall", "DefinedGenericFieldCall", "AliasDepthCall", "DefinedEmbeddedCall", "GenericSliceReturnCall"} {
		t.Run(name, func(t *testing.T) {
			if !hasEdge(scan, "fn::example.test/app."+name, "fn::example.test/app.SelectorService.Run", "calls") {
				t.Fatal("statically bound concrete generic selector target missing")
			}
		})
	}
	for _, name := range []string{"UnknownGenericCall", "UnknownDirectGenericCall", "UnknownSliceGenericCall", "UnknownPointerGenericCall", "UnknownArrayGenericCall", "UnknownMapGenericCall", "UnknownAssertionGenericCall", "UnknownReturnGenericCall"} {
		if hasEdge(scan, "fn::example.test/app."+name, "fn::example.test/app.T.Run", "calls") {
			t.Errorf("%s guessed unrelated package type", name)
		}
	}
	if hasEdge(scan, "fn::example.test/app.AliasDepthCall", "fn::example.test/app.FarService.Run", "calls") {
		t.Error("alias added a false embedding depth")
	}
	targets, _ := fixtureNode(t, scan, "type::example.test/app.DefinedLayer").Data["methodTargets"].(map[string]string)
	if targets["Run"] != "fn::example.test/app.SelectorService.Run" {
		t.Errorf("defined type lost promoted viewer method target: %v", targets)
	}
	if targets["Own"] != "" {
		t.Errorf("defined type inherited underlying type method: %v", targets)
	}
}

func TestGenericAliasChangesRecomputeCachedSelectorTargets(t *testing.T) {
	root := project(t, map[string]string{
		"types.go": `package app
type First struct{};func(First)Run(){}
type Second struct{};func(Second)Run(){}
type Box[T any]struct{Value T}
func(b Box[T])Read()T{return b.Value}
`,
		"alias.go": "package app;type Selected = Box[First]",
		"call.go":  "package app;func Call(box Selected){box.Read().Run()}",
	})
	cache := scanner.NewCache()
	for _, selected := range []string{"First", "Second", "First"} {
		if err := os.WriteFile(filepath.Join(root, "alias.go"), []byte("package app;type Selected = Box["+selected+"]"), 0600); err != nil {
			t.Fatal(err)
		}
		cached, err := cache.Scan(context.Background(), root, scanner.Options{})
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := scanner.Scan(context.Background(), root, scanner.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, candidate := range []string{"First", "Second"} {
			from, target := "fn::example.test/app.Call", "fn::example.test/app."+candidate+".Run"
			want := candidate == selected
			if hasEdge(cached, from, target, "calls") != want || hasEdge(fresh, from, target, "calls") != want {
				t.Fatalf("selected %s: cached/fresh target %s mismatch", selected, candidate)
			}
		}
	}
}
