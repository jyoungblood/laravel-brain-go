package scanner_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func project(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	filesCopy := map[string]string{"go.mod": "module example.test/app\n\ngo 1.25\n"}
	for k, v := range files {
		filesCopy[k] = v
	}
	for name, content := range filesCopy {
		full := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
func scanFiles(t *testing.T, files map[string]string) *brain.Scan {
	t.Helper()
	s, err := scanner.Scan(context.Background(), project(t, files), scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Graph.Validate(); err != nil {
		t.Fatal(err)
	}
	return s
}
func findKind(s *brain.Scan, kind string) []brain.Node {
	var out []brain.Node
	for _, n := range s.Graph.Nodes {
		if n.Type == kind {
			out = append(out, n)
		}
	}
	return out
}
func hasEdge(s *brain.Scan, from, to, kind string) bool {
	for _, e := range s.Graph.Edges {
		if e.Source == from && e.Target == to && (kind == "" || e.Type == kind) {
			return true
		}
	}
	return false
}
func dataList(t *testing.T, n brain.Node, key string) []map[string]any {
	t.Helper()
	raw, _ := json.Marshal(n.Data[key])
	var result []map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}
func hasDiagnostic(s *brain.Scan, code string) bool {
	for _, d := range s.Diagnostics {
		if d["code"] == code {
			return true
		}
	}
	return false
}
func TestSourceSelection(t *testing.T) {
	files := map[string]string{"main.go": "package main\nfunc Main(){}", "main_test.go": "not valid Go", "vendor/bad.go": "not valid Go", "node_modules/bad.go": "not valid Go", "nested/go.mod": "module nested", "nested/bad.go": "not valid Go", "testdata/bad.go": "not valid Go", "extra.go": "//go:build extra\n\npackage main\nfunc Extra(){}", "platform_windows.go": "package main\nfunc Windows(){}", "skip/no.go": "package skip\nfunc Skip(){}"}
	root := project(t, files)
	s, err := scanner.Scan(context.Background(), root, scanner.Options{GOOS: "linux", GOARCH: "amd64", Exclude: []string{"skip"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Sources) != 2 {
		t.Fatalf("sources: %v", s.Sources)
	}
	if !hasDiagnostic(s, "nested-module") {
		t.Fatal("nested module boundary must be explicit")
	}
	s, err = scanner.Scan(context.Background(), root, scanner.Options{GOOS: "windows", BuildTags: []string{"extra"}, Exclude: []string{"skip"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"extra.go", "platform_windows.go"} {
		if _, ok := s.Sources[name]; !ok {
			t.Errorf("missing selected %s", name)
		}
	}
}
func TestScanErrorsRetainCallerControl(t *testing.T) {
	t.Run("syntax", func(t *testing.T) {
		_, err := scanner.Scan(context.Background(), project(t, map[string]string{"main.go": "package main\nfunc broken("}), scanner.Options{})
		if err == nil || !strings.Contains(err.Error(), "parse main.go") {
			t.Fatalf("%v", err)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := scanner.Scan(ctx, t.TempDir(), scanner.Options{})
		if err != context.Canceled {
			t.Fatalf("%v", err)
		}
	})
	t.Run("file-limit", func(t *testing.T) {
		_, err := scanner.Scan(context.Background(), project(t, map[string]string{"main.go": "package main\nfunc Main(){}"}), scanner.Options{MaxFileBytes: 3})
		if err == nil {
			t.Fatal("must reject oversized source")
		}
	})
	t.Run("missing-module", func(t *testing.T) {
		_, err := scanner.Scan(context.Background(), t.TempDir(), scanner.Options{})
		if err == nil {
			t.Fatal("must require selected module")
		}
	})
}
func TestSymlinksNeverEscapeProject(t *testing.T) {
	outside := project(t, map[string]string{"secret.go": "package secret\nfunc Secret(){}"})
	root := project(t, map[string]string{"main.go": "package main\nfunc Main(){}"})
	if err := os.Symlink(filepath.Join(outside, "secret.go"), filepath.Join(root, "linked.go")); err != nil {
		t.Fatal(err)
	}
	s, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Sources["linked.go"]; ok {
		t.Fatal("followed symlink")
	}
	if !hasDiagnostic(s, "symlink-skipped") {
		t.Fatal("missing boundary diagnostic")
	}
}
func TestScanDeterminism(t *testing.T) {
	root := project(t, map[string]string{"main.go": "package main\nfunc B(){A()}\nfunc A(){}"})
	a, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Graph.Nodes, b.Graph.Nodes) || !reflect.DeepEqual(a.Graph.Edges, b.Graph.Edges) || !reflect.DeepEqual(a.Sources, b.Sources) {
		t.Fatal("same source changed graph ordering or content")
	}
}
func TestRouteAliasesGroupsNamesAndMiddleware(t *testing.T) {
	s := scanFiles(t, map[string]string{"routes/routes.go": `package routes
import (rt "go.laravel.com/routing"; "go.laravel.com/web"; "go.laravel.com/auth")
func Handler(r *web.Request)*web.Response{return nil}
func Web(router *rt.Router){router.Prefix("/admin").Name("admin.").Middleware(auth.Require()).Group(func(group *rt.Router){group.Get("/users", Handler).Name("users");group.Prefix("/nested").Post("/users",Handler)})}
`})
	routes := findKind(s, "route")
	if len(routes) != 2 {
		t.Fatalf("routes: %v", routes)
	}
	for _, n := range routes {
		if n.Data["uri"] == "/admin/users" {
			if n.Data["name"] != "admin.users" {
				t.Fatalf("name: %v", n.Data)
			}
		}
		if !hasEdge(s, n.ID, "fn::example.test/app/routes.Handler", "route-to-action") {
			t.Error("missing handler edge")
		}
		if !strings.Contains(fixtureJSON(t, n.Data["middleware"]), "auth.Require") {
			t.Errorf("missing middleware %v", n.Data)
		}
	}
}
func TestRouteMetadataAndUnknowns(t *testing.T) {
	s := scanFiles(t, map[string]string{"routes.go": `package main
import("go.laravel.com/routing"; "go.laravel.com/web"; "net/http")
func Handler(r *web.Request)*web.Response{return nil}
func Register(r *routing.Router,p string){r.Match([]string{http.MethodGet,http.MethodPost},"/search",Handler);r.Get(p,Handler);r.Get("/same",Handler);r.Get("/same",Handler);if p!=""{r.Get("/conditional",Handler)}}`})
	if !hasDiagnostic(s, "dynamic-route") || !hasDiagnostic(s, "duplicate-route") {
		t.Fatalf("diagnostics: %v", s.Diagnostics)
	}
	for _, n := range findKind(s, "route") {
		if n.Data["method"] == nil {
			t.Fatal("viewer method missing")
		}
		if n.Data["uri"] == "/conditional" && n.Data["conditional"] != true {
			t.Fatal("conditional route must not be unconditional")
		}
		if n.Data["uri"] == "/search" && (fixtureJSON(t, n.Data["httpMethods"]) != `["GET"]` && fixtureJSON(t, n.Data["httpMethods"]) != `["POST"]`) {
			t.Fatal(n.Data)
		}
	}
}
func TestImportShadowingAndScopeDoNotInventEffects(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("context";c "go.laravel.com/cache")
type Local struct{};func(Local)Get(context.Context,string){}
func Handler(ctx context.Context){c.Get[int](ctx,"first");{c:=Local{};c.Get(ctx,"not-cache")};c.Get[int](ctx,"last")}`})
	n := fixtureNode(t, s, "fn::example.test/app.Handler")
	ops := dataList(t, n, "cacheOps")
	if len(ops) != 2 || ops[0]["key"] != "first" || ops[1]["key"] != "last" {
		t.Fatalf("ops: %v", ops)
	}
}
func TestCrossPackageCallsAndInjectedFields(t *testing.T) {
	s := scanFiles(t, map[string]string{"services/services.go": `package services
import "context"
type Orders struct{};func(*Orders)Place(context.Context)error{return nil}
type Services struct{Orders *Orders}
func From(context.Context)*Services{return nil}`, "handlers/orders.go": `package handlers
import("context"; service "example.test/app/services")
func Store(ctx context.Context)error{return service.From(ctx).Orders.Place(ctx)}`})
	if !hasEdge(s, "fn::example.test/app/handlers.Store", "fn::example.test/app/services.Orders.Place", "calls") {
		t.Fatal("injected service field call lost")
	}
}
func TestCacheOperationContracts(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("context";"time";"go.laravel.com/cache")
func Handler(ctx context.Context,key string){cache.Get[int](ctx,"literal");cache.Put(ctx,"write",1,2*time.Minute);cache.Forget(ctx,key);cache.Flush(ctx);cache.Lock("lock",time.Second);cache.Use("redis").Put(ctx,"x",2,time.Hour);cache.Get[int](ctx,"prefix:"+key)}`})
	ops := dataList(t, fixtureNode(t, s, "fn::example.test/app.Handler"), "cacheOps")
	if len(ops) != 7 {
		t.Fatalf("%v", ops)
	}
	expect := []struct{ kind, keykind string }{{"read", "literal"}, {"write", "literal"}, {"invalidate", "computed"}, {"invalidate", "none"}, {"lock", "literal"}, {"write", "literal"}, {"read", "constructed"}}
	for i, e := range expect {
		if ops[i]["kind"] != e.kind || ops[i]["keyKind"] != e.keykind {
			t.Errorf("%d: %v", i, ops[i])
		}
	}
	if ops[1]["ttl"] != float64(120) || ops[5]["store"] != "redis" || ops[2]["key"] != "" {
		t.Fatal(ops)
	}
}
func TestModelTagsAndOperations(t *testing.T) {
	s := scanFiles(t, map[string]string{"models/model.go": "package models\nimport \"time\"\ntype User struct {ID int64; Posts []Post `model:\"has_many\"`}\ntype Post struct {ID string; UserID int64; CreatedAt time.Time; User *User `model:\"belongs_to,foreign_key=user_id\"`; Secret string `json:\"-\" db:\"secret_value\"`}\nfunc(Post)TableName()string{return \"articles\"}", "handlers/show.go": `package handlers
import("context";"go.laravel.com/model";"example.test/app/models")
func Show(ctx context.Context){model.Query[models.Post]().With("user").Get(ctx);for i:=0;i<2;i++{model.Find[models.User](ctx,i)}}`})
	post := fixtureNode(t, s, "model::example.test/app/models.Post")
	erd := post.Data["erd"].(map[string]any)
	if erd["table"] != "articles" || erd["incrementing"] != false || erd["timestamps"] != true {
		t.Fatal(erd)
	}
	if !hasEdge(s, post.ID, "model::example.test/app/models.User", "model-relationship") {
		t.Fatal("missing relationship")
	}
	n := fixtureNode(t, s, "fn::example.test/app/handlers.Show")
	if len(dataList(t, n, "dbQueries")) != 2 || n.Data["hasN1"] != true {
		t.Fatal(n.Data)
	}
}
func TestHTTPLiteralDynamicAndBuilderMetadata(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("context";"time";"go.laravel.com/httpclient")
func Handler(ctx context.Context,dynamic string){httpclient.Timeout(2*time.Second).Retry(3).Get(ctx,"https://api.example.test/orders");httpclient.Post(ctx,dynamic);httpclient.BaseURL("https://api.example.test/").Get(ctx,"items")}`})
	calls := dataList(t, fixtureNode(t, s, "fn::example.test/app.Handler"), "httpCalls")
	if len(calls) != 3 {
		t.Fatal(calls)
	}
	if calls[0]["host"] != "api.example.test" || calls[0]["timeout"] != float64(2) || calls[0]["retryTimes"] != float64(3) {
		t.Fatal(calls[0])
	}
	if calls[1]["urlSource"] != "dynamic" || calls[1]["url"] != "" {
		t.Fatal(calls[1])
	}
	if calls[2]["url"] != "https://api.example.test/items" {
		t.Fatal(calls[2])
	}
}
func TestDynamicDispatchIsNeverSilentlyEmpty(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/event";"go.laravel.com/queue")
func Handler(ctx context.Context,e any,j any){event.Dispatch(ctx,e);queue.Dispatch(ctx,j)}`})
	if !hasDiagnostic(s, "unresolved-dispatch") {
		t.Fatal("uncertain dispatch hidden")
	}
	if fixtureNode(t, s, "fn::example.test/app.Handler").Data["unresolvedDispatch"] != true {
		t.Fatal("viewer uncertainty missing")
	}
}
func TestTransactionsDoNotLeakToOtherClosures(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/db")
func Handler(ctx context.Context){db.Transaction(ctx,func(ctx context.Context)error{return Work()});fn:=func()error{return Work()};_ = fn}
func Work()error{return nil}`})
	count := 0
	for _, n := range s.Graph.Nodes {
		if n.Data["method"] == "closure" {
			regions := dataList(t, n, "regions")
			if len(regions) > 0 {
				count++
				if regions[0]["kind"] != "transaction" {
					t.Fatal(regions)
				}
			}
		}
	}
	if count != 1 {
		t.Fatalf("transaction closures %d", count)
	}
	for _, region := range dataList(t, fixtureNode(t, s, "fn::example.test/app.Work"), "regions") {
		owner, _ := region["owner"].(string)
		if !strings.Contains(owner, "closure@") {
			t.Fatalf("shared definition region has no invocation owner: %#v", region)
		}
	}
}
func TestSecurityUsesRequestOriginAndBoundParameters(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("go.laravel.com/web";"go.laravel.com/httpclient";"go.laravel.com/db")
func Unsafe(r *web.Request){input:=r.Query("url");httpclient.Get(r,input);db.Table("users").WhereRaw("email = '"+input+"'").Get(r)}
func Safe(r *web.Request){db.Table("users").WhereRaw("email = ?",r.Query("email")).Get(r)}`})
	unsafe := fixtureNode(t, s, "fn::example.test/app.Unsafe")
	if !strings.Contains(fixtureJSON(t, unsafe.Data["security"]), "ssrf") || !strings.Contains(fixtureJSON(t, unsafe.Data["security"]), "sql-injection") {
		t.Fatal(unsafe.Data)
	}
	safe := fixtureNode(t, s, "fn::example.test/app.Safe")
	if strings.Contains(fixtureJSON(t, safe.Data["security"]), "sql-injection") {
		t.Fatal("bound parameter false alarm")
	}
}

func TestModuleManifestCannotEscapeProject(t *testing.T) {
	root := t.TempDir()
	outside := project(t, map[string]string{})
	if err := os.Symlink(filepath.Join(outside, "go.mod"), filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}
	_, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err == nil {
		t.Fatal("read external symlinked manifest")
	}
}
func TestCyclicUnresolvedGlobalsDoNotCrashScanner(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": "package main\nvar first=second\nvar second=first\nfunc Handler(){first()}"})
	if fixtureNode(t, s, "fn::example.test/app.Handler").ID == "" {
		t.Fatal("lost syntax-valid source")
	}
}
