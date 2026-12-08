package scanner

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestLocalTypesRespectLexicalDeclarations(t *testing.T) {
	source, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/scannercontracts/local_types.go")
	if err != nil {
		t.Fatal(err)
	}
	scan := effectsScan(t, string(source), Options{})
	for _, edge := range scan.Graph.Edges {
		if edge.Source == "fn::app/handlers.LocalTypeShadowsPackage" && edge.Target == "fn::app/handlers.LocalTypeService.Work" {
			t.Error("local type inherited unrelated package method")
		}
	}
	for _, name := range []string{"LocalAliasUsesDeclaredType", "LocalDefinedTypePromotesEmbeddedMethod", "LocalAliasShadowsBuiltin"} {
		found := false
		for _, edge := range scan.Graph.Edges {
			found = found || edge.Source == "fn::app/handlers."+name && edge.Target == "fn::app/handlers.LocalTypeOther.Work" && edge.Type == "calls"
		}
		if !found {
			t.Errorf("%s lost declared method target", name)
		}
	}
}

func TestLocalTypeAliasShadowsImportedPackage(t *testing.T) {
	source, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/scannercontracts/local_types.go")
	if err != nil {
		t.Fatal(err)
	}
	scan := effectsScan(t, string(source), Options{})
	owner := "fn::app/handlers.LocalAliasShadowsImport"
	node := effectNode(t, scan, "LocalAliasShadowsImport")
	if calls := effectsRows(t, node, "httpCalls"); len(calls) != 0 {
		t.Errorf("local type alias invented native HTTP effects: %v", calls)
	}
	found := false
	for _, edge := range scan.Graph.Edges {
		found = found || edge.Source == owner && edge.Target == "fn::app/handlers.LocalTypeOther.Get" && edge.Type == "calls"
	}
	if !found {
		t.Error("local type alias lost method expression target")
	}
}

func TestLocalTypeDeclarationsRemainDistinctAcrossCachedBuilds(t *testing.T) {
	root := effectsProject(t, map[string]string{
		"types.go":         `package app;type First struct{};func(First)Work(){};type Second struct{};func(Second)Work(){}`,
		"choice_linux.go":  `package app;type Choice=First`,
		"choice_darwin.go": `package app;type Choice=Second`,
		"caller.go":        `package app;func Selected(){type Alias=Choice;Alias{}.Work()};func Other(){type Alias=Second;Alias{}.Work()}`,
	})
	cache := NewCache()
	for _, os := range []string{"linux", "darwin", "linux"} {
		opts := Options{GOOS: os, GOARCH: "amd64"}
		scan, err := cache.Scan(context.Background(), root, opts)
		if err != nil {
			t.Fatal(err)
		}
		assertCold(t, root, opts, scan)
		want := "First"
		if os == "darwin" {
			want = "Second"
		}
		for owner, target := range map[string]string{"Selected": want, "Other": "Second"} {
			actual := []string{}
			for _, edge := range scan.Graph.Edges {
				if edge.Source == "fn::app."+owner && edge.Type == "calls" && strings.HasSuffix(edge.Target, ".Work") {
					actual = append(actual, edge.Target)
				}
			}
			if len(actual) != 1 || actual[0] != "fn::app."+target+".Work" {
				t.Fatalf("%s %s targets=%v", os, owner, actual)
			}
		}
	}
}
