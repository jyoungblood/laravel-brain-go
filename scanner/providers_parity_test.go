package scanner_test

import (
	"context"
	"github.com/jyoungblood/laravel-brain-go/scanner"
	"testing"
)

func TestNativeProviderDiscoveryRespectsSelectedPackages(t *testing.T) {
	files := map[string]string{"packages/shop/deep/provider.go": `package shop
import "go.laravel.com"
type Client struct{}
type Provider struct{}
func(*Provider)Register(r *laravel.Registrar)error{r.Services(&Client{});return nil}`,
		"main.go": `package main;func Main(){}`}
	root := project(t, files)
	for _, selected := range []bool{false, true} {
		roots := []string{"app"}
		if selected {
			roots = []string{"packages/*"}
		}
		s, err := scanner.Scan(context.Background(), root, scanner.Options{SourceDirectories: roots})
		if err != nil {
			t.Fatal(err)
		}
		id := "type::example.test/app/packages/shop/deep.Provider"
		n := s.Graph.Node(id)
		if !selected {
			if n != nil {
				t.Fatal("excluded provider discovered")
			}
			continue
		}
		if n == nil {
			t.Fatal("nested package provider absent")
		}
		fixtureEdge(t, s, id, "type::example.test/app/packages/shop/deep.Client", "provider-binding")
		rows := dataList(t, *n, "bindings")
		if len(rows) != 1 || rows[0]["abstract"] != rows[0]["concrete"] || rows[0]["lifetime"] != "application" {
			t.Fatalf("typed binding=%v", rows)
		}
	}
}

func TestNativeProviderRejectsUnresolvedAndUnrelatedRegistrations(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import "go.laravel.com"
type Client struct{}
type Other struct{}
func(*Other)Services(...any){}
type Provider struct{}
func(*Provider)Register(r *laravel.Registrar)error{
 other:=&Other{};other.Services(&Client{})
 callable:=r.Services;_ = callable
 var unknown any;r.Services(unknown)
 r.Services("cache.store")
 return nil
}`})
	n := fixtureNode(t, s, "type::example.test/app.Provider")
	if len(dataList(t, n, "bindings")) != 0 {
		t.Fatal("unresolved registration invented binding")
	}
	if !hasDiagnostic(s, "unresolved-service-registration") {
		t.Fatal("unknown value/string registration not disclosed")
	}
	for _, e := range s.Graph.Edges {
		if e.Type == "provider-binding" {
			t.Fatalf("false provider edge %v", e)
		}
	}
}
