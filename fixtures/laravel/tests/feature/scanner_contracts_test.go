package feature_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"testing"

	"app/bootstrap"
	contracts "app/tests/feature/testdata/scannercontracts"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/model"
)

type adapterRoute struct {
	Method string `json:"method"`
	URI    string `json:"uri"`
	Name   string `json:"name"`
	Domain string `json:"domain"`
}

func TestScannerNativeRouteCatalogue(t *testing.T) {
	opts := bootstrap.Options()
	opts.Routes = contracts.RoutesOptions()
	opts.Env = config.NewEnv(map[string]string{"APP_ENV": "testing", "APP_BASE_PATH": t.TempDir(), "APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "OTEL_SDK_DISABLED": "true"})
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	response := httptest.NewRecorder()
	app.ServeHTTP(response, httptest.NewRequest("GET", contracts.HealthPath, nil))
	if response.Code != 200 {
		t.Fatalf("constant health route status=%d", response.Code)
	}
	rows := []adapterRoute{}
	for _, r := range app.Routes() {
		if r.URI == "/fluent" || r.URI == "/stored" {
			for _, middleware := range r.Middleware {
				if strings.Contains(middleware, "Guard") {
					t.Fatalf("excluded middleware remains: %v", r)
				}
			}
		}
		for _, method := range r.Methods {
			if method != "HEAD" {
				rows = append(rows, adapterRoute{method, r.URI, r.Name, r.Domain})
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].Method+rows[i].URI+rows[i].Domain < rows[j].Method+rows[j].URI+rows[j].Domain
	})
	_, file, _, _ := runtime.Caller(0)
	name := filepath.Join(filepath.Dir(file), "testdata/scannercontracts/routes.json")
	raw, err := os.ReadFile(name)
	if err != nil {
		data, _ := json.MarshalIndent(rows, "", "  ")
		t.Fatalf("oracle missing: %v\n%s", err, data)
	}
	var expected []adapterRoute
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	// The application declarations are unchanged. Starting in v0.3 the
	// runtime also lists mounted disks and the generated API fallback.
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "go.laravel.com" && (strings.HasPrefix(dep.Version, "v0.3.") || strings.HasPrefix(dep.Version, "v0.4.")) {
				expected = append(expected,
					adapterRoute{"GET", "/v3/{fallback...}", "", ""},
					adapterRoute{"GET", "/storage/{path...}", "storage.public", ""},
					adapterRoute{"PUT", "/storage/{path...}", "storage.public", ""},
					adapterRoute{"GET", "/storage/private/local/{path...}", "storage.local", ""},
					adapterRoute{"PUT", "/storage/private/local/{path...}", "storage.local", ""},
				)
			}
		}
	}
	sort.Slice(expected, func(i, j int) bool {
		return expected[i].Method+expected[i].URI+expected[i].Domain < expected[j].Method+expected[j].URI+expected[j].Domain
	})
	if !reflect.DeepEqual(rows, expected) {
		data, _ := json.MarshalIndent(rows, "", "  ")
		t.Fatalf("runtime route catalogue differs:\n%s", data)
	}
}

func TestScannerNativeDatabaseExecutionBoundaries(t *testing.T) {
	app := newApp(t)
	queries := []string{}
	conn, err := db.Open(db.Config{URL: "sqlite::memory:", Listener: func(_ context.Context, q db.ExecutedQuery) { queries = append(queries, q.SQL) }}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx := conn.Context(app.Context())
	if _, err = db.Exec(ctx, "create table people (id integer primary key autoincrement, name text not null)"); err != nil {
		t.Fatal(err)
	}
	queries = nil
	contracts.Construct(ctx)
	if len(queries) != 0 {
		t.Fatalf("builders executed SQL: %v", queries)
	}
	checks := []struct {
		name string
		run  func() error
	}{
		{"CreateMany", func() error { return contracts.Write(ctx) }},
		{"FindMany Sole CountDistinct", func() error { return contracts.Read(ctx, model.Query[contracts.Person]()) }},
		{"typed builder", func() error { return contracts.Typed(ctx, model.Query[contracts.Person]()) }},
		{"raw select", func() error { return contracts.Raw(ctx) }},
		{"saved iterator", func() error { return contracts.Iterate(ctx) }},
		{"direct iterator", func() error { return contracts.DirectIterator(ctx) }},
		{"returned builder", func() error { return contracts.ReturnedBuilder(ctx) }},
		{"field builder", func() error { return (contracts.Repository{Query: model.Query[contracts.Person]()}).FieldBuilder(ctx) }},
		{"method alias", func() error { return contracts.MethodAlias(ctx, model.Query[contracts.Person]()) }},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			queries = nil
			if err := check.run(); err != nil {
				t.Fatal(err)
			}
			if len(queries) == 0 {
				t.Fatal("native API emitted no SQL")
			}
			for _, query := range queries {
				if !strings.Contains(strings.ToLower(query), "people") && query != "begin" && query != "commit" {
					t.Fatalf("unexpected table SQL=%s", query)
				}
			}
		})
	}
	if err = contracts.Authorize(ctx, &contracts.User{ID: 1}); err != nil {
		t.Fatal(err)
	}
	if err = contracts.Authorize(ctx, &contracts.User{ID: 2}); err == nil {
		t.Fatal("direct ability failed to reject")
	}
	if allowed, err := contracts.Allows(ctx, &contracts.User{ID: 1}); err != nil || !allowed {
		t.Fatal(allowed, err)
	}
}

func TestScannerNativeAPIPrefixDefaults(t *testing.T) {
	opts := bootstrap.Options()
	opts.Routes = contracts.RoutesOptions()
	opts.Routes.APIPrefix = ""
	opts.Env = config.NewEnv(map[string]string{"APP_ENV": "testing", "APP_BASE_PATH": t.TempDir(), "APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "OTEL_SDK_DISABLED": "true"})
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	found := false
	for _, route := range app.Routes() {
		if route.URI == "/api/records" {
			found = true
		}
		if route.URI == "/records" {
			t.Fatal("empty API prefix should use default")
		}
	}
	if !found {
		t.Fatal("default API route missing")
	}
}

func TestScannerNativeTransactionIteratorContexts(t *testing.T) {
	app := newApp(t)
	reads := 0
	outside := []string{}
	conn, err := db.Open(db.Config{URL: "sqlite::memory:", Listener: func(ctx context.Context, query db.ExecutedQuery) {
		if strings.HasPrefix(strings.ToLower(query.SQL), "select") {
			reads++
			if !db.InTransaction(ctx) {
				outside = append(outside, query.SQL)
			}
		}
	}}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx := conn.Context(app.Context())
	if _, err = db.Exec(ctx, "create table people (id integer primary key, name text not null)"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "insert into people (id,name) values(1,'A')"); err != nil {
		t.Fatal(err)
	}
	if err = contracts.TransactionIteratorContexts(ctx); err != nil {
		t.Fatal(err)
	}
	if reads != 9 || len(outside) != 0 {
		t.Fatalf("transaction reads=%d outside=%v", reads, outside)
	}
}
