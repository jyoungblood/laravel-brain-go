package brain_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestRound7ContextResolvesExactNativeRouteBeforeCaseFoldedMatch(t *testing.T) {
	root := t.TempDir()
	for name, source := range map[string]string{"go.mod": "module example.test/routes\n\ngo 1.27\n", "routes.go": `package routes
import("net/http";"go.laravel.com/routing")
func Register(route *routing.Router) {
 route.Handle("GET /Case", http.HandlerFunc(Upper))
 route.Handle("GET /case", http.HandlerFunc(Lower))
}
func Upper(w http.ResponseWriter,r *http.Request) {}
func Lower(w http.ResponseWriter,r *http.Request) {}
`} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	scan, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, node := range scan.Graph.Nodes {
		if node.Type == "route" {
			ids[node.Label] = node.ID
		}
	}
	if len(ids) != 2 {
		t.Fatalf("native route discovery=%v", ids)
	}
	for _, query := range []string{"GET /Case", "GET /case", "/Case", "/case"} {
		result, err := brain.Context(scan, "", query, 1000)
		if err != nil {
			t.Fatal(err)
		}
		label := query
		if query[0] == '/' {
			label = "GET " + query
		}
		if result["nodeId"] != ids[label] {
			t.Errorf("query %q selected %v, want %v", query, result["nodeId"], ids[label])
		}
	}
	if _, err := brain.Context(scan, "", "/CASE", 1000); err == nil {
		t.Error("ambiguous case-folded path selected an arbitrary route")
	}
}
