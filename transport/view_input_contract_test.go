package transport

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestEmbeddedViewInputsRefreshAfterAddEditDeleteAndConfiguration(t *testing.T) {
	e := nativeSurfaceEngine(t, map[string]string{
		"main.go":        `package app;import "go.laravel.com/web";func Page()*web.Response{return web.View("pkg::page",nil)}`,
		"types/types.go": `package filesystem;import "embed";type Filesystem=embed.FS`,
		"assets/embed.go": `package assets;import "app/types"
//go:embed all:views
var files filesystem.Filesystem`,
		"assets/register.go":              `package assets;import("io/fs";"go.laravel.com");func Register(r *laravel.Registrar){views,_:=fs.Sub(files,"views");r.Views("pkg",views)}`,
		"assets/views/page.html":          `{{template "pkg::.parts.footer" .}}`,
		"assets/views/.parts/footer.html": "first",
	}, scanner.Options{})
	h := e.Handler("localhost:5175")
	for _, change := range []struct {
		name, body string
		remove     bool
	}{{"edit", "second", false}, {"delete", "", true}, {"add", "third", false}} {
		t.Run(change.name, func(t *testing.T) {
			before, err := e.InputFingerprint(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			file := "assets/views/.parts/footer.html"
			if change.remove {
				if err = os.Remove(filepath.Join(e.Project, file)); err != nil {
					t.Fatal(err)
				}
			} else {
				writeTestFile(t, e.Project, file, change.body)
			}
			after, err := e.InputFingerprint(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if before == after {
				t.Fatal("hidden embed input change was ignored")
			}
			fresh, err := e.Refresh(context.Background(), false)
			if err != nil {
				t.Fatal(err)
			}
			node := fresh.Graph.Node("view::pkg::.parts.footer")
			if change.remove {
				if node != nil {
					t.Fatal("deleted include retained")
				}
			} else {
				if node == nil || fresh.Sources[file] != change.body {
					t.Fatal("new hidden template not published")
				}
			}
			response := request(t, h, "GET", "api/source?path="+file, "", nil)
			if change.remove {
				if response.Code == 200 {
					t.Fatal("deleted selected source still exposed")
				}
			} else {
				if response.Code != 200 || decode(t, response)["content"] != change.body {
					t.Fatalf("hidden source=%d %s", response.Code, response.Body.String())
				}
			}
		})
	}
	// Reloading with an explicit exclusion must invalidate persisted scan state.
	opts := scanner.Options{Exclude: []string{"assets/views/.parts"}}
	cache := scanner.NewCache()
	reloaded, err := NewEngine(e.Project, e.SnapshotPath, func(ctx context.Context) (*brain.Scan, error) { return cache.Scan(ctx, e.Project, opts) })
	if err != nil {
		t.Fatal(err)
	}
	reloaded.DisableChurn = true
	reloaded.SourceFingerprint = func(ctx context.Context) (string, error) { return scanner.InputFingerprint(ctx, e.Project, opts) }
	fresh, err := reloaded.Refresh(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Graph.Node("view::pkg::.parts.footer") != nil {
		t.Fatal("persisted scan ignored updated source selection")
	}
	if response := request(t, reloaded.Handler("localhost:5175"), "GET", "api/source?path=assets/views/.parts/footer.html", "", nil); response.Code == 200 {
		t.Fatal("excluded template exposed after reload")
	}
}

func TestMethodFlowPreservesPrivatePackageAndAliasIdentity(t *testing.T) {
	e := nativeSurfaceEngine(t, map[string]string{
		"base/base.go":         `package base;type Base struct{};func(Base)Public()int{return 11};func(Base)private()int{return 12}`,
		"consumer/consumer.go": `package consumer;import "app/base";type Child struct{base.Base};type Alias=base.Base;type Local struct{};func(Local)private()int{return 13};type LocalChild struct{Local}`,
	}, scanner.Options{})
	for _, item := range []struct {
		owner, method, declaring string
		code                     int
	}{
		{"app/base.Base", "private", "app/base.Base", 200},
		{"app/consumer.Child", "Public", "app/base.Base", 200},
		{"app/consumer.Child", "private", "", 404},
		{"app/consumer.Alias", "Public", "app/base.Base", 200},
		{"app/consumer.Alias", "private", "", 404},
		{"app/consumer.LocalChild", "private", "app/consumer.Local", 200},
	} {
		t.Run(item.owner+"."+item.method, func(t *testing.T) {
			response := request(t, e.Handler("localhost:5175"), "GET", "api/method-flow?fqcn="+item.owner+"&method="+item.method, "", nil)
			if response.Code != item.code {
				t.Fatalf("flow=%d %s", response.Code, response.Body.String())
			}
			if item.code == 200 {
				body := decode(t, response)
				if body["declaringFqcn"] != item.declaring || len(body["flowSteps"].([]any)) == 0 {
					t.Fatal(body)
				}
			}
		})
	}
}
