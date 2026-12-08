package scanner_test

import (
	"strings"
	"testing"
)

func TestNamedRouteGroupsAndHelpersPreserveInvocationContext(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("go.laravel.com/routing";"go.laravel.com/web")
func Handler(*web.Request)*web.Response{return nil}
func children(r *routing.Router){r.Get("/child",Handler)}
func helpers(r *routing.Router){r.Post("/post",Handler)}
func Web(r *routing.Router){r.Prefix("/a").Group(children);r.Prefix("/b").Group(children);helpers(r.Prefix("/c"))}`})
	uris := map[string]bool{}
	for _, n := range findKind(s, "route") {
		uris[n.Data["uri"].(string)] = true
	}
	if len(uris) != 3 || !uris["/a/child"] || !uris["/b/child"] || !uris["/c/post"] {
		t.Fatal(uris)
	}
}
func TestResourceAndSingletonUseNativeRegistrationRules(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("go.laravel.com/routing";"go.laravel.com/web")
func Handler(*web.Request)*web.Response{return nil}
func Web(r *routing.Router){r.Resource("people",routing.Resource{Show:Handler,Update:Handler,Destroy:nil,Parameter:"person"});r.Singleton("profile",routing.Singleton{Show:Handler,Update:Handler})}`})
	uris := map[string]bool{}
	for _, n := range findKind(s, "route") {
		uris[n.Data["uri"].(string)] = true
		if strings.Contains(n.Label, "DELETE") {
			t.Fatal("nil handlers must not register")
		}
	}
	if len(findKind(s, "route")) != 6 || !uris["/people/{person}"] || !uris["/profile"] {
		t.Fatal(uris)
	}
}
func TestUninvokedClosureIsNotReachable(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
func Work(){}
func Handler(){unused:=func(){Work()};_ = unused}
func Invokes(){run:=func(){Work()};run()}`})
	for _, e := range s.Graph.Edges {
		if e.Source == "fn::example.test/app.Handler" && e.Type != "declares" {
			t.Fatal("latent closure became executable", e)
		}
	}
	calls := false
	for _, e := range s.Graph.Edges {
		if e.Source == "fn::example.test/app.Invokes" && e.Type == "calls" {
			calls = true
		}
	}
	if !calls {
		t.Fatal("closure invocation missing")
	}
}
func TestFlowKeepsBranchesLoopsAndClosureBodies(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/cache";"go.laravel.com/db")
func Work(){}
func Handler(ctx context.Context,yes bool){if yes{Work()}else{Work()};for i:=0;i<2;i++{Work()};db.Transaction(ctx,func(ctx context.Context)error{cache.Forget(ctx,"inside");return nil});cache.Get[int](ctx,"first");cache.Forget(ctx,"second")}`})
	steps := dataList(t, fixtureNode(t, s, "fn::example.test/app.Handler"), "flowSteps")
	if len(steps) != 6 {
		t.Fatalf("steps %d: %v", len(steps), steps)
	}
	if steps[0]["type"] != "if" || len(steps[0]["then"].([]any)) != 1 || len(steps[0]["else"].([]any)) != 1 {
		t.Fatal(steps[0])
	}
	if steps[2]["type"] != "loop" || len(steps[2]["body"].([]any)) != 1 {
		t.Fatal(steps[2])
	}
	closure := steps[3]
	if closure["type"] != "loop" || len(closure["body"].([]any)) != 2 || strings.Contains(closure["label"].(string), "inside") {
		t.Fatal(closure)
	}
	if steps[4]["cache"].(map[string]any)["key"] != "first" || steps[5]["cache"].(map[string]any)["key"] != "second" {
		t.Fatal("same-line effects were mixed", steps)
	}
}
func TestInterfaceCandidatesPreserveSignatures(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
type Runner interface{Run([]string)error}
type Good struct{};func(Good)Run([]string)error{return nil}
type Wrong struct{};func(Wrong)Run(string)error{return nil}
func Handler(r Runner){r.Run(nil)}`})
	if !hasEdge(s, "fn::example.test/app.Handler", "fn::example.test/app.Good.Run", "possible-call") {
		t.Fatal("known candidate missing")
	}
	if hasEdge(s, "fn::example.test/app.Handler", "fn::example.test/app.Wrong.Run", "") {
		t.Fatal("mismatched method signature incorrectly implements interface")
	}
	if !hasDiagnostic(s, "interface-dispatch") {
		t.Fatal("runtime selection uncertainty missing")
	}
}
func TestBuilderAliasesAndTypedHTTPClients(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("context";"net/http";"go.laravel.com/httpclient";"time")
func Handler(ctx context.Context,c *http.Client){first:=httpclient.Timeout(time.Second);second:=first.Retry(2);second.Get(ctx,"https://a.test");c.Get("https://b.test")}`})
	calls := dataList(t, fixtureNode(t, s, "fn::example.test/app.Handler"), "httpCalls")
	if len(calls) != 2 || calls[0]["timeout"] != float64(1) || calls[0]["retryTimes"] != float64(2) || calls[1]["host"] != "b.test" {
		t.Fatal(calls)
	}
}
func TestLocalImportDeclaredPackageName(t *testing.T) {
	s := scanFiles(t, map[string]string{"unusualname/service.go": "package actual\nfunc Work(){}", "main.go": "package main\nimport \"example.test/app/unusualname\"\nfunc Handler(){actual.Work()}"})
	if !hasEdge(s, "fn::example.test/app.Handler", "fn::example.test/app/unusualname.Work", "calls") {
		t.Fatal("import's declared package name ignored")
	}
}
func TestMultipleInitFunctionsHaveDistinctIdentities(t *testing.T) {
	s := scanFiles(t, map[string]string{"a.go": "package main\nfunc init(){A()}\nfunc A(){}", "b.go": "package main\nfunc init(){B()}\nfunc B(){}"})
	count := 0
	for _, n := range s.Graph.Nodes {
		if n.Data["method"] == "init" {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("init functions %d", count)
	}
}
func TestPackageDependencyMetadata(t *testing.T) {
	s := scanFiles(t, map[string]string{"go.mod": "module example.test/app\ngo 1.27\nrequire go.laravel.com v0.2.0\nrequire (\n example.test/transitive v1.2.0 // indirect\n)\n", "main.go": "package main", "package.json": `{"dependencies":{"react":"19.2.5"},"devDependencies":{"vite":"8.0.10"}}`})
	packages := fixtureJSON(t, s.Graph.Meta["packages"])
	for _, want := range []string{"go.laravel.com", "v0.2.0", "react", "vite", `"indirect":true`, `"dev":true`} {
		if !strings.Contains(packages, want) {
			t.Errorf("missing %s from %s", want, packages)
		}
	}
}

func TestEmbeddedModelColumnsFollowFrameworkRules(t *testing.T) {
	s := scanFiles(t, map[string]string{"models/types.go": "package models\nimport \"time\"\ntype Base struct{ID int64; CreatedAt time.Time; Secret string `json:\"-\"`}\ntype Money struct{Amount int64; Currency string}\ntype Order struct{Base; Total Money `db:\",embed\"`; Ignored string `db:\"-\"`; Count int64 `model:\"count\"`; User *User `model:\"belongs_to\"`}\ntype User struct{ID int64}"})
	order := fixtureNode(t, s, "model::example.test/app/models.Order")
	columns := dataList(t, order, "fields")
	got := []string{}
	for _, column := range columns {
		got = append(got, column["name"].(string))
	}
	if strings.Join(got, ",") != "id,created_at,secret,total_amount,total_currency" {
		t.Fatal(got)
	}
	erd := order.Data["erd"].(map[string]any)
	if erd["timestamps"] != true || erd["primaryKey"] != "id" {
		t.Fatal(erd)
	}
	rels := dataList(t, order, "relationships")
	if len(rels) != 1 || rels[0]["type"] != "belongsTo" {
		t.Fatal(rels)
	}
}
func TestEnumAndInterfaceInventory(t *testing.T) {
	s := scanFiles(t, map[string]string{"jobs/types.go": `package jobs
type State string
const(Pending State="pending";Done State="done")
type Contract interface{Run()error}
type Job struct{}
func(Job)Run()error{return nil}`})
	state := fixtureNode(t, s, "type::example.test/app/jobs.State")
	contract := fixtureNode(t, s, "type::example.test/app/jobs.Contract")
	if state.Type != "enum" || len(dataList(t, state, "cases")) != 2 || contract.Type != "interface" {
		t.Fatal(state, contract)
	}
	if !hasEdge(s, "type::example.test/app/jobs.Job", contract.ID, "implements") {
		t.Fatal("interface declaration lost")
	}
}
func TestMiddlewareConfigurationIsAppliedByRouteGroup(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("go.laravel.com";"go.laravel.com/config";"go.laravel.com/routing";"go.laravel.com/web")
type Auth struct{};type Log struct{}
func Handler(*web.Request)*web.Response{return nil}
func Web(r *routing.Router){r.Get("/page",Handler)}
func API(r *routing.Router){r.Get("/items",Handler)}
func Options()laravel.Options{return laravel.Options{Middleware:func(m *laravel.Middleware,cfg *config.Config){m.Web.Append(Auth{});m.Global.Prepend(Log{})},Routes:laravel.Routes{Web:Web,API:API}}}`})
	web := fixtureNode(t, s, "route::GET::/page")
	api := fixtureNode(t, s, "route::GET::/api/items")
	if !strings.Contains(fixtureJSON(t, web.Data["middleware"]), "Auth") || strings.Contains(fixtureJSON(t, api.Data["middleware"]), "Auth") {
		t.Fatal(web.Data, api.Data)
	}
	if !strings.Contains(fixtureJSON(t, api.Data["middleware"]), "Log") {
		t.Fatal(api.Data)
	}
}
func TestMorphRegistrationAndAliasesAreNative(t *testing.T) {
	s := scanFiles(t, map[string]string{"models/models.go": "package models\ntype Parent interface{parent()}\ntype Post struct{ID int64};func(*Post)parent(){};func(Post)MorphName()string{return \"article\"}\ntype Video struct{ID int64};func(*Video)parent(){}\ntype Comment struct{ID int64; Parent Parent `model:\"morph_to\"`}", "main.go": `package main
import("go.laravel.com";"example.test/app/models")
func Options()laravel.Options{return laravel.Options{Morphs:[]any{models.Post{}}}}`})
	post := fixtureNode(t, s, "model::example.test/app/models.Post")
	if post.Data["erd"].(map[string]any)["morphAlias"] != "article" {
		t.Fatal(post.Data)
	}
	if !hasEdge(s, "model::example.test/app/models.Comment", post.ID, "model-relationship") {
		t.Fatal("registered morph missing")
	}
	if hasEdge(s, "model::example.test/app/models.Comment", "model::example.test/app/models.Video", "model-relationship") {
		t.Fatal("unregistered target invented")
	}
	if !hasDiagnostic(s, "unregistered-morph") {
		t.Fatal("missing registration uncertainty")
	}
}
func TestFlowDepthLimitAndReturnedCacheSemantics(t *testing.T) {
	inner := "return nil"
	for i := 0; i < 100; i++ {
		inner = "return Wrap(func()error{" + inner + "})"
	}
	s := scanFiles(t, map[string]string{"main.go": "package main\nimport(\"context\";\"go.laravel.com/cache\")\nfunc Wrap(f func()error)error{return f()}\nfunc Deep()error{" + inner + "}\nfunc Read(ctx context.Context)error{return cache.Forget(ctx,\"key\")}"})
	if !hasDiagnostic(s, "analysis-depth") {
		t.Fatal("nesting must be bounded explicitly")
	}
	steps := dataList(t, fixtureNode(t, s, "fn::example.test/app.Read"), "flowSteps")
	if steps[0]["type"] != "return" || steps[0]["cache"] == nil {
		t.Fatal(steps)
	}
}

func TestMorphDefaultsUnknownNamesAndUnregisteredTypes(t *testing.T) {
	s := scanFiles(t, map[string]string{"models/types.go": `package models
type BlogPost struct{ID int};type Dynamic struct{ID int};func(Dynamic)MorphName()string{return suffix()};func suffix()string{return "computed"}`})
	normal := fixtureNode(t, s, "model::example.test/app/models.BlogPost").Data["erd"].(map[string]any)
	unknown := fixtureNode(t, s, "model::example.test/app/models.Dynamic").Data["erd"].(map[string]any)
	if normal["morphAlias"] != "blog_post" || normal["morphRegistered"] != false {
		t.Fatal(normal)
	}
	if unknown["morphAlias"] != "" || !hasDiagnostic(s, "dynamic-morph-alias") {
		t.Fatal("computed name guessed", unknown)
	}
}

func TestRoutePrefixRootAndLocalHandlerExcludeBrainEndpoints(t *testing.T) {
	s := scanFiles(t, map[string]string{"routes/routes.go": `package routes
import("go.laravel.com/routing";"go.laravel.com/web")
func Index(*web.Request)*web.Response{return nil}
func Web(r *routing.Router){r.Prefix("/prefix/").Group(func(r *routing.Router){r.Get("/",Index)});r.Get("/_laravel-brain",Index);r.Get("/_laravel-brain/api",Index);r.Get("/_laravel-brainish",Index)}`})
	routes := findKind(s, "route")
	if len(routes) != 2 {
		t.Fatal(routes)
	}
	for _, id := range []string{"route::GET::/prefix", "route::GET::/_laravel-brainish"} {
		fixtureNode(t, s, id)
		if !hasEdge(s, id, "fn::example.test/app/routes.Index", "route-to-action") {
			t.Fatal("local package handler not resolved", id)
		}
	}
}
func TestNativeRedirectFallbackAndRawHandlersAcceptAllMethods(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package app
import("go.laravel.com/routing";"go.laravel.com/web";"net/http")
func Handler(*web.Request)*web.Response{return nil}
func Web(r *routing.Router,raw http.Handler){r.Redirect("/old","/new");r.PermanentRedirect("/before","/after");r.Prefix("/other").Fallback(Handler);r.Handle("/raw",raw);r.Handle("post   /only-post",raw)}`})
	counts := map[string]int{}
	for _, n := range findKind(s, "route") {
		uri := n.Data["uri"].(string)
		counts[uri]++
		if uri != "/only-post" && n.Data["acceptsAnyMethod"] != true {
			t.Fatal("wildcard lost", n)
		}
	}
	for _, uri := range []string{"/old", "/before", "/other/{fallback...}", "/raw"} {
		if counts[uri] != 6 {
			t.Fatal(counts)
		}
	}
	if counts["/only-post"] != 1 || fixtureNode(t, s, "route::POST::/only-post").Data["method"] != "POST" {
		t.Fatal(counts)
	}
}
