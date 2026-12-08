package scanner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/format"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func writeCacheFile(t *testing.T, root, path, body string) {
	t.Helper()
	full := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}
func cacheProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeCacheFile(t, root, "go.mod", "module app\n\ngo 1.27\n")
	writeCacheFile(t, root, "services/publisher.go", `package services
func Run() int { return 1 }
func Log() int { return 2 }
`)
	writeCacheFile(t, root, "handlers/controller.go", `package handlers
import "app/services"
func Index() int { return services.Run() }
`)
	writeCacheFile(t, root, "handlers/other.go", `package handlers
import "app/services"
func Other() int { return services.Log() }
`)
	return root
}
func graphBytes(t *testing.T, g brain.Graph) string {
	t.Helper()
	b, err := json.Marshal(struct {
		Nodes []brain.Node
		Edges []brain.Edge
	}{g.Nodes, g.Edges})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func assertCold(t *testing.T, root string, opts Options, scan *brain.Scan) {
	t.Helper()
	cold, err := Scan(context.Background(), root, opts)
	if err != nil {
		t.Fatal(err)
	}
	if graphBytes(t, cold.Graph) != graphBytes(t, scan.Graph) {
		t.Fatalf("cached result diverged from cold scan\ncached: %s\ncold: %s", graphBytes(t, scan.Graph), graphBytes(t, cold.Graph))
	}
}
func TestCachedSyntaxReusesUnchangedFilesAndMatchesCold(t *testing.T) {
	root := cacheProject(t)
	cache := NewCache()
	ctx := context.Background()
	first, err := cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	analysis := first.Manifest["analysis"].(map[string]any)
	if analysis["mode"] != "full" || analysis["parsedFiles"] != 3 || analysis["reusedFiles"] != 0 {
		t.Fatalf("first %v", analysis)
	}
	oldSyntax := cache.syntax["handlers/other.go"].tree
	writeCacheFile(t, root, "handlers/controller.go", `package handlers
import "app/services"
func Index() int { x:=41+1;_ = x;return services.Run() }
`)
	second, err := cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	analysis = second.Manifest["analysis"].(map[string]any)
	if analysis["mode"] != "incremental" || analysis["parsedFiles"] != 1 || analysis["reusedFiles"] != 2 || analysis["graphRecomputed"] != true {
		t.Fatalf("body edit %v", analysis)
	}
	if oldSyntax != cache.syntax["handlers/other.go"].tree {
		t.Fatal("unchanged AST reparsed")
	}
	assertCold(t, root, Options{}, second)
	unchanged, err := cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	analysis = unchanged.Manifest["analysis"].(map[string]any)
	if analysis["mode"] != "unchanged" || analysis["parsedFiles"] != 0 || analysis["reusedFiles"] != 3 {
		t.Fatalf("unchanged %v", analysis)
	}
	cache.Reset()
	cold, err := cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if cold.Manifest["analysis"].(map[string]any)["parsedFiles"] != 3 {
		t.Fatal("reset did not discard cache")
	}
}
func TestCachedStructuralEditsRebuildGlobalResolution(t *testing.T) {
	root := cacheProject(t)
	cache := NewCache()
	ctx := context.Background()
	old, err := cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	writeCacheFile(t, root, "handlers/controller.go", `package handlers
import "app/services"
func Index() int { return services.Log() }
`)
	fresh, err := cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Manifest["analysis"].(map[string]any)["mode"] != "full" {
		t.Fatal("call graph change reported scoped")
	}
	if edgeSignature(old.Graph) == edgeSignature(fresh.Graph) {
		t.Fatal("moved call not observed")
	}
	assertCold(t, root, Options{}, fresh)
	// The unchanged caller must be resolved again when a callee declaration disappears.
	writeCacheFile(t, root, "services/publisher.go", "package services\nfunc Run() int {return 3}\n")
	fresh, err = cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	assertCold(t, root, Options{}, fresh)
	for _, edge := range fresh.Graph.Edges {
		if edge.Target == "fn::app/services.Log" {
			t.Fatal("deleted callee left stale edge")
		}
	}
}
func TestCacheContentIdentityConfigurationAndDeletion(t *testing.T) {
	root := cacheProject(t)
	cache := NewCache()
	ctx := context.Background()
	if _, err := cache.Scan(ctx, root, Options{}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "handlers/controller.go")
	st, _ := os.Stat(file)
	bytes, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.ReplaceAll(string(bytes), "Run()", "Log()")
	writeCacheFile(t, root, "handlers/controller.go", changed)
	_ = os.Chtimes(file, st.ModTime(), st.ModTime())
	scan, err := cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	assertCold(t, root, Options{}, scan)
	if scan.Manifest["analysis"].(map[string]any)["parsedFiles"] != 1 {
		t.Fatal("same-size same-mtime edit missed")
	}
	writeCacheFile(t, root, "handlers/dev.go", "//go:build braindev\n\npackage handlers\nfunc Dev(){}\n")
	opts := Options{BuildTags: []string{"braindev"}}
	scan, err = cache.Scan(ctx, root, opts)
	if err != nil {
		t.Fatal(err)
	}
	assertCold(t, root, opts, scan)
	if cache.syntax["handlers/dev.go"].tree == nil {
		t.Fatal("tag selection not invalidated")
	}
	_ = os.Remove(filepath.Join(root, "handlers/dev.go"))
	scan, err = cache.Scan(ctx, root, opts)
	if err != nil {
		t.Fatal(err)
	}
	assertCold(t, root, opts, scan)
	if _, ok := cache.syntax["handlers/dev.go"]; ok {
		t.Fatal("deleted syntax retained")
	}
	opts.Exclude = []string{"services"}
	scan, err = cache.Scan(ctx, root, opts)
	if err != nil {
		t.Fatal(err)
	}
	assertCold(t, root, opts, scan)
}
func TestCacheFailureRetainsBaselineAndRepairs(t *testing.T) {
	root := cacheProject(t)
	cache := NewCache()
	ctx := context.Background()
	before, err := cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	writeCacheFile(t, root, "services/publisher.go", "package services\nfunc Broken(\n")
	if _, err = cache.Scan(ctx, root, Options{}); err == nil {
		t.Fatal("invalid syntax cached")
	}
	if graphBytes(t, cache.previous.Graph) != graphBytes(t, before.Graph) {
		t.Fatal("failed scan changed baseline")
	}
	writeCacheFile(t, root, "services/publisher.go", "package services\nfunc Run() int{return Log()}\nfunc Log()int{return 2}\n")
	fresh, err := cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	assertCold(t, root, Options{}, fresh)
}
func TestScopedRebuildGuardsAndCanonicalPaths(t *testing.T) {
	for _, scenario := range []string{"body", "moved", "canonical", "missing", "outside", "empty", "unreached", "service-added-call", "service-body", "repaired"} {
		t.Run(scenario, func(t *testing.T) {
			root := cacheProject(t)
			cache := NewCache()
			ctx := context.Background()
			old, err := cache.Scan(ctx, root, Options{})
			if err != nil {
				t.Fatal(err)
			}
			scope := []string{"handlers/controller.go"}
			wantReject := false
			switch scenario {
			case "body":
				writeCacheFile(t, root, scope[0], "package handlers\nimport \"app/services\"\nfunc Index()int{x:=1;_ = x;return services.Run()}\n")
			case "moved", "canonical":
				writeCacheFile(t, root, scope[0], "package handlers\nimport \"app/services\"\nfunc Index()int{return services.Log()}\n")
				wantReject = true
				if scenario == "canonical" {
					link := filepath.Join(t.TempDir(), "project")
					if err = os.Symlink(root, link); err != nil {
						t.Fatal(err)
					}
					scope = []string{filepath.Join(root, "handlers/controller.go")}
					root = link
				}
			case "missing":
				scope = []string{"gone.go"}
				wantReject = true
			case "outside":
				outside := t.TempDir()
				writeCacheFile(t, outside, "outside.go", "package outside")
				scope = []string{filepath.Join(outside, "outside.go")}
				wantReject = true
			case "empty":
				scope = nil
				wantReject = true
			case "unreached":
				writeCacheFile(t, root, "unreached/type.go", "package unreached\ntype Unreached struct{Name string}\n")
				old, err = cache.Scan(ctx, root, Options{})
				if err != nil {
					t.Fatal(err)
				}
				scope = []string{"unreached/type.go"}
				writeCacheFile(t, root, scope[0], "package unreached\ntype Unreached struct{Title string}\n")
			case "service-added-call", "repaired":
				scope = []string{"services/publisher.go"}
				writeCacheFile(t, root, scope[0], "package services\nfunc Run()int{return Log()}\nfunc Log()int{return 2}\n")
				wantReject = true
			case "service-body":
				scope = []string{"services/publisher.go"}
				writeCacheFile(t, root, scope[0], "package services\nfunc Run()int{doubled:=1+1;return doubled}\nfunc Log()int{return 2}\n")
			}
			fresh, err := cache.Scoped(ctx, root, Options{}, scope, old)
			if wantReject {
				if !errors.Is(err, ErrScopedNotApplicable) {
					t.Fatalf("expected scoped rejection, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			assertCold(t, root, Options{}, fresh)
		})
	}
}
func TestMergeVerifiedEscapingNodesBodyChangesAndOrder(t *testing.T) {
	root := cacheProject(t)
	ctx := context.Background()
	old, err := Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	writeCacheFile(t, root, "jobs/job.go", "package jobs\nfunc Handle(){}\n")
	writeCacheFile(t, root, "handlers/controller.go", "package handlers\nimport \"app/jobs\"\nfunc Index()int{x:=1;jobs.Handle();return x}\n")
	fresh, err := Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(fresh.Graph.Nodes) <= len(old.Graph.Nodes) {
		t.Fatal("fixture did not add cross-file target")
	}
	merged := MergeVerified(old.Graph, fresh.Graph)
	if graphBytes(t, merged) != graphBytes(t, fresh.Graph) {
		t.Fatal("merge lost nodes, metadata, edges or order")
	}
	for i, n := range merged.Nodes {
		if n.ID != fresh.Graph.Nodes[i].ID {
			t.Fatal("node ordering changed")
		}
	}
	// The merge really preserves equal node maps, not just equal IDs.
	for _, n := range old.Graph.Nodes {
		if n.ID == "fn::app/handlers.Other" {
			for _, m := range merged.Nodes {
				if m.ID == n.ID && reflect.ValueOf(m.Data).Pointer() != reflect.ValueOf(n.Data).Pointer() {
					t.Fatal("unchanged node value not reused")
				}
			}
		}
	}
}
func TestCacheConcurrentCalls(t *testing.T) {
	root := cacheProject(t)
	cache := NewCache()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			scan, err := cache.Scan(context.Background(), root, Options{})
			if err != nil {
				t.Error(err)
				return
			}
			if len(scan.Graph.Nodes) == 0 {
				t.Error("empty graph")
			}
		}()
	}
	wg.Wait()
}

func TestCacheCustomPackagesAndConfigurationInvalidate(t *testing.T) {
	root := cacheProject(t)
	writeCacheFile(t, root, "packages/shop/src/ledger.go", "package ledger\nfunc Post()int{return 1}\n")
	writeCacheFile(t, root, "config/app.go", "package config\nconst Name=\"Shop\"\n")
	cache := NewCache()
	ctx := context.Background()
	if _, err := cache.Scan(ctx, root, Options{}); err != nil {
		t.Fatal(err)
	}
	writeCacheFile(t, root, "packages/shop/src/ledger.go", "package ledger\nfunc Post()int{x:=1+1;return x}\n")
	scan, err := cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	analysis := scan.Manifest["analysis"].(map[string]any)
	if analysis["mode"] != "incremental" || analysis["parsedFiles"] != 1 || analysis["reusedFiles"] != 4 {
		t.Fatalf("custom package %v", analysis)
	}
	assertCold(t, root, Options{}, scan)
	writeCacheFile(t, root, "config/app.go", "package config\nconst Name=\"Updated\"\n")
	scan, err = cache.Scan(ctx, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if scan.Manifest["analysis"].(map[string]any)["mode"] != "full" {
		t.Fatal("configuration edit not full")
	}
	assertCold(t, root, Options{}, scan)
}
func TestScopedRejectsExcludedFileAndPreservesBaseline(t *testing.T) {
	root := cacheProject(t)
	cache := NewCache()
	ctx := context.Background()
	opts := Options{Exclude: []string{"handlers"}}
	previous, err := cache.Scan(ctx, root, opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cache.Scoped(ctx, root, opts, []string{"handlers/controller.go"}, previous); !errors.Is(err, ErrScopedNotApplicable) {
		t.Fatalf("excluded source accepted: %v", err)
	}
	if graphBytes(t, previous.Graph) != graphBytes(t, cache.previous.Graph) {
		t.Fatal("rejected scope replaced baseline")
	}
}

func TestCachedASTResolutionIsAdditiveAndRootIsolated(t *testing.T) {
	firstRoot := cacheProject(t)
	cache := NewCache()
	ctx := context.Background()
	first, err := cache.Scan(ctx, firstRoot, Options{})
	if err != nil {
		t.Fatal(err)
	}
	syntax := cache.syntax["handlers/controller.go"]
	render := func(entry cachedSyntax) string {
		var text bytes.Buffer
		set := token.NewFileSet()
		set.AddExistingFiles(entry.file)
		if err := format.Node(&text, set, entry.tree); err != nil {
			t.Fatal(err)
		}
		return text.String()
	}
	before := render(syntax)
	second, err := cache.Scan(ctx, firstRoot, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if before != render(cache.syntax["handlers/controller.go"]) || syntax.tree != cache.syntax["handlers/controller.go"].tree {
		t.Fatal("resolving names mutated or replaced unchanged syntax")
	}
	if graphBytes(t, first.Graph) != graphBytes(t, second.Graph) {
		t.Fatal("reuse changed graph")
	}
	secondRoot := cacheProject(t)
	writeCacheFile(t, secondRoot, "services/publisher.go", "package services\nfunc Different(){}\n")
	next, err := cache.Scan(ctx, secondRoot, Options{SourceDirectories: []string{"services"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Graph.Nodes) != 1 || next.Graph.Nodes[0].ID != "fn::app/services.Different" {
		t.Fatal("prior root or source selection leaked", next.Graph.Nodes)
	}
	if _, ok := cache.syntax["handlers/controller.go"]; ok {
		t.Fatal("excluded syntax from previous root retained")
	}
	again, err := cache.Scan(ctx, firstRoot, Options{SourceDirectories: []string{"handlers"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Graph.Nodes) != 2 {
		t.Fatal("source patterns crossed roots", again.Graph.Nodes)
	}
}

func TestCachedSourceIndexNestedMissesAndNewFiles(t *testing.T) {
	root := cacheProject(t)
	cache := NewCache()
	ctx := context.Background()
	writeCacheFile(t, root, "custom/nested/deep.go", "package nested\nfunc Deep(){}\n")
	opts := Options{SourceDirectories: []string{"custom", "does-not-exist"}}
	first, err := cache.Scan(ctx, root, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Graph.Nodes) != 1 || first.Graph.Nodes[0].Data["file"] != "custom/nested/deep.go" {
		t.Fatal("nested source missing", first.Graph.Nodes)
	}
	if first.Graph.Node("fn::app/custom.Absent") != nil {
		t.Fatal("missing symbol should be nil")
	}
	writeCacheFile(t, root, "custom/late.go", "package custom\nfunc Late(){}\n")
	if first.Graph.Node("fn::app/custom.Late") != nil {
		t.Fatal("published source index changed underneath caller")
	}
	cache.Reset()
	fresh, err := cache.Scan(ctx, root, opts)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Graph.Node("fn::app/custom.Late") == nil || len(fresh.Graph.Nodes) != 2 {
		t.Fatal("new source absent after reset", fresh.Graph.Nodes)
	}
	missing, err := cache.Scan(ctx, root, Options{SourceDirectories: []string{"does-not-exist"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing.Graph.Nodes) != 0 {
		t.Fatal("missing source root exposed unrelated files")
	}
}
func TestSamePackageSiblingResolutionDoesNotRewriteSyntax(t *testing.T) {
	root := effectsProject(t, map[string]string{"services/first.go": "package services\nfunc First(){Second()}\n", "services/second.go": "package services\nfunc Second(){}\n"})
	cache := NewCache()
	scan, err := cache.Scan(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	matched := false
	for _, edge := range scan.Graph.Edges {
		if edge.Source == "fn::app/services.First" && edge.Target == "fn::app/services.Second" {
			matched = true
		}
	}
	if !matched {
		t.Fatal("sibling call not qualified against current package")
	}
	tree := cache.syntax["services/first.go"].tree
	called := false
	ast.Inspect(tree, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			if name, ok := call.Fun.(*ast.Ident); ok && name.Name == "Second" {
				called = true
			}
		}
		return true
	})
	if !called {
		t.Fatal("resolution rewrote source call name")
	}
}
