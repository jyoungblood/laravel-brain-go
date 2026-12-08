package scanner_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestScannedEdgeOccurrencesKeepStableContentIdentity(t *testing.T) {
	root := project(t, map[string]string{
		"app.go":             `package app;import "example.test/app/service";func Start(){service.Work();service.Work()}`,
		"service/service.go": `package service;func Work(){Next()};func Next(){}`,
	})
	cache := scanner.NewCache()
	before, err := cache.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	again, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before.Graph.Edges, again.Graph.Edges) {
		t.Fatal("independent scans changed edge IDs")
	}
	count := 0
	ids := map[string]bool{}
	for _, edge := range before.Graph.Edges {
		if ids[edge.ID] || !strings.HasPrefix(edge.ID, "edge::") {
			t.Fatalf("nonunique content ID %v", edge)
		}
		ids[edge.ID] = true
		if edge.Source == "fn::example.test/app.Start" && edge.Target == "fn::example.test/app/service.Work" {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("two physical calls collapsed into %d edges", count)
	}
	// Inserting a third identical call changes one edge ID, not all later IDs.
	if err := os.WriteFile(filepath.Join(root, "app.go"), []byte("package app\nimport \"example.test/app/service\"\nfunc Start(){\nservice.Work()\nservice.Work()\nservice.Work()\n}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	after, err := cache.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	cold, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after.Graph.Edges, cold.Graph.Edges) {
		t.Fatal("cached AST and cold edge identity differ")
	}
	afterIDs := map[string]bool{}
	for _, edge := range after.Graph.Edges {
		afterIDs[edge.ID] = true
	}
	if len(after.Graph.Edges) != len(before.Graph.Edges)+1 {
		t.Fatalf("new call must add exactly one edge: before=%d after=%d", len(before.Graph.Edges), len(after.Graph.Edges))
	}
	for id := range ids {
		if !afterIDs[id] {
			t.Fatalf("existing edge identity lost %s", id)
		}
	}
	usage, err := brain.Usages(&after.Graph, "fn::example.test/app/service.Work")
	if err != nil {
		t.Fatal(err)
	}
	if usage["usageCount"] != 1 {
		t.Fatalf("duplicate edges inflated caller usages %v", usage)
	}
}

func TestDistinctFrameworkCallsitesRetainRepeatedEdges(t *testing.T) {
	scan := scanFiles(t, map[string]string{"app.go": `package app
import("context";"go.laravel.com/event";"go.laravel.com/mail";"go.laravel.com/web")
type Happened struct{}
type Letter struct{}
func(Letter)Build()mail.Message{return mail.Message{Text:"hello"}}
func Run(ctx context.Context){event.Dispatch(ctx,Happened{});event.Dispatch(ctx,Happened{});mail.Send(ctx,Letter{});mail.Send(ctx,Letter{});web.View("page",nil);web.View("page",nil)}
`, "resources/views/page.html": "page"})
	for _, target := range []string{"type::example.test/app.Happened", "type::example.test/app.Letter", "view::page"} {
		count := 0
		for _, edge := range scan.Graph.Edges {
			if edge.Source == "fn::example.test/app.Run" && edge.Target == target {
				count++
			}
		}
		if count != 2 {
			t.Fatalf("repeated effect target %s has %d edges", target, count)
		}
	}
	// Synthetic provider/member/dispatch metadata is emitted once per relation.
	builds := 0
	for _, edge := range scan.Graph.Edges {
		if edge.Type == "builds-message" {
			builds++
		}
	}
	if builds != 1 {
		t.Fatalf("repeated call duplicated synthetic build edge %d", builds)
	}
}

func TestRepeatedRouteGroupRegistrationsKeepCallsiteIdentity(t *testing.T) {
	scan := scanFiles(t, map[string]string{"app.go": `package app
import("go.laravel.com/routing";"go.laravel.com/web")
func Routes(r *routing.Router){r.Prefix("/one").Group(Register);r.Prefix("/two").Group(Register)}
func Register(r *routing.Router){r.Get("/page",Page);Work()}
func Page()*web.Response{return web.JSON(nil)}
func Work(){}`})
	registrations, calls := 0, 0
	for _, edge := range scan.Graph.Edges {
		if edge.Source == "fn::example.test/app.Routes" && edge.Target == "fn::example.test/app.Register" {
			registrations++
		}
		if edge.Source == "fn::example.test/app.Register" && edge.Target == "fn::example.test/app.Work" {
			calls++
		}
	}
	if registrations != 2 || calls != 1 {
		t.Fatalf("distinct group registrations=%d want2; repeated helper analysis calls=%d want1", registrations, calls)
	}
	if len(findKind(scan, "route")) != 2 {
		t.Fatalf("route expansion=%d", len(findKind(scan, "route")))
	}
}
