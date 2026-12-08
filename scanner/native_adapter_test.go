package scanner_test

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestNativeAdapterResourceInflectionAndAPIConfiguration(t *testing.T) {
	files := map[string]string{
		"config/prefix.go": `package config;const Prefix="/v3";const Health="/ready"`,
		"routes.go": `package app
import("go.laravel.com";"go.laravel.com/routing";"go.laravel.com/web";"example.test/app/config";nativeconfig "go.laravel.com/config")
func Show(*web.Request)*web.Response{return nil}
func Web(r *routing.Router,_ *nativeconfig.Config){r.Resource("people",routing.Resource{Show:Show});r.Resource("categories",routing.Resource{Show:Show});r.Resource("blog-posts",routing.Resource{Show:Show});r.Resource("fish",routing.Resource{Show:Show})}
func API(r *routing.Router,_ *nativeconfig.Config){r.Get("/records",Show)}
func Options()laravel.Options{return laravel.Options{Routes:laravel.Routes{Web:Web,API:API,APIPrefix:config.Prefix,Health:config.Health}}}`}
	s := scanFiles(t, files)
	for _, uri := range []string{"/people/{person}", "/categories/{category}", "/blog-posts/{blog_post}", "/fish/{fish}", "/v3/records", "/ready"} {
		fixtureNode(t, s, "route::GET::"+uri)
	}
	files["config/prefix.go"] = `package config;const Prefix="";const Health="/ready"`
	s = scanFiles(t, files)
	fixtureNode(t, s, "route::GET::/api/records")
	files["routes.go"] = strings.Replace(files["routes.go"], "APIPrefix:config.Prefix", "APIPrefix:runtimePrefix()", 1) + `\nfunc runtimePrefix()string{return "runtime"}`
	files["routes.go"] = strings.ReplaceAll(files["routes.go"], `\n`, "\n")
	s = scanFiles(t, files)
	if s.Graph.Node("route::GET::/api/records") != nil {
		t.Fatal("computed API prefix silently defaulted")
	}
	for _, n := range s.Graph.Nodes {
		if n.Type == "route" && strings.Contains(n.ID, "dynamic-api-prefix") && n.Data["unresolved"] != true {
			t.Fatal("computed API route not marked unresolved", n)
		}
	}
	files["routes.go"] = strings.Replace(files["routes.go"], "Health:config.Health", "Health:runtimePrefix()", 1)
	s = scanFiles(t, files)
	if !hasDiagnostic(s, "dynamic-health-route") {
		t.Fatal("computed health route not diagnosed")
	}
	if !hasDiagnostic(s, "dynamic-api-prefix") {
		t.Fatal("computed API prefix not diagnosed")
	}
}

func TestNativeAdapterDatabaseExecutionsAndBuilders(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package app
import("context";"go.laravel.com/model";"go.laravel.com/db")
type Person struct{ID int64}
type Query = model.Builder[Person]
func Construct(){for range 2{_=model.Query[Person]().Select("id");_=db.Table("people").Select("id");_=model.Query[Person]().Chunk(context.Background(),10)}}
func Read(ctx context.Context,q *Query){for range 2{_,_=q.FindMany(ctx,[]int{1});_,_=model.Query[Person]().Sole(ctx);_,_=model.Query[Person]().CountDistinct(ctx,"id")}}
func Write(ctx context.Context,rows []Person){for range 2{_=model.CreateMany(ctx,rows)}}
func Typed(ctx context.Context,q *model.Builder[Person]){alias:=q;for range 2{_,_=alias.Get(ctx)}}
func Raw(ctx context.Context){_,_=db.Select[Person](ctx,"select id from people")}
func Iter(ctx context.Context){seq:=model.Query[Person]().Chunk(ctx,10);for _,err:=range seq{_=err}}
func RepeatIter(ctx context.Context){seq:=model.Query[Person]().Chunk(ctx,10);for range 2{for _,err:=range seq{_=err}}}
`})
	construct := fixtureNode(t, s, "fn::example.test/app.Construct")
	if len(dataList(t, construct, "dbQueries")) != 0 || construct.Data["hasN1"] == true {
		t.Fatal("builder construction treated as execution", construct.Data)
	}
	for name, want := range map[string]int{"Read": 3, "Write": 1, "Typed": 1, "Raw": 1, "Iter": 1, "RepeatIter": 1} {
		n := fixtureNode(t, s, "fn::example.test/app."+name)
		queries := dataList(t, n, "dbQueries")
		if len(queries) != want {
			t.Errorf("%s queries=%v want %d", name, queries, want)
		}
		if name != "Raw" && name != "Iter" && n.Data["hasN1"] != true {
			t.Errorf("%s lost loop warning", name)
		}
		for _, q := range queries {
			if name != "Raw" && (name != "CheckAliases" || q["operation"] == "Validate") && q["model"] != "example.test/app.Person" {
				t.Errorf("%s model=%v", name, q["model"])
			}
		}
	}
}

func TestNativeAdapterAuthorizationForms(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package app
import("context";"go.laravel.com/auth")
type User struct{}
func CanRead(context.Context,*User)error{return nil}
func Factory()auth.Ability[User]{return CanRead}
func Check(ctx context.Context,u *User){a:=CanRead;auth.Authorize(ctx,CanRead);auth.AuthorizeFor(ctx,u,a);auth.Can(ctx,a);auth.Allows(ctx,u,Factory());auth.Ability[User](CanRead).Allowed(ctx)}
`})
	fixtureEdge(t, s, "fn::example.test/app.Check", "fn::example.test/app.CanRead", "policy")
	fixtureEdge(t, s, "fn::example.test/app.Check", "fn::example.test/app.Factory", "policy")
	rows := dataList(t, fixtureNode(t, s, "fn::example.test/app.Check"), "authorization")
	if len(rows) != 5 {
		t.Fatalf("authorization sites=%v", rows)
	}
}

func TestNativeAdapterCompiledSourceContract(t *testing.T) {
	source, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/scannercontracts/contracts.go")
	if err != nil {
		t.Fatal(err)
	}
	root := project(t, map[string]string{"contracts.go": string(source)})
	scan, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	type route struct {
		Method string `json:"method"`
		URI    string `json:"uri"`
		Name   string `json:"name"`
		Domain string `json:"domain"`
	}
	rows := []route{}
	for _, n := range scan.Graph.Nodes {
		if n.Type != "route" || n.Data["frameworkGenerated"] == true {
			continue
		}
		rows = append(rows, route{n.Data["method"].(string), n.Data["uri"].(string), n.Data["name"].(string), n.Data["domain"].(string)})
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].Method+rows[i].URI+rows[i].Domain < rows[j].Method+rows[j].URI+rows[j].Domain
	})
	raw, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/scannercontracts/routes.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected []route
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rows, expected) {
		t.Fatalf("scanner/native route catalogue differs:\n%#v\n%#v", rows, expected)
	}
	fixtureNode(t, scan, "route::GET::/ready")
	for _, uri := range []string{"/fluent", "/stored"} {
		n := fixtureNode(t, scan, "route::GET::"+uri)
		for _, mw := range n.Data["middleware"].([]string) {
			if strings.Contains(mw, "Guard") {
				t.Fatal("excluded compiled middleware retained", n)
			}
		}
	}
	for name, count := range map[string]int{"Construct": 0, "Write": 1, "Read": 3, "Typed": 1, "Raw": 1, "Iterate": 1, "DirectIterator": 1, "ReturnedBuilder": 1, "Repository.FieldBuilder": 1, "MethodAlias": 1, "CheckAliases": 3} {
		n := fixtureNode(t, scan, "fn::example.test/app."+name)
		queries := dataList(t, n, "dbQueries")
		if len(queries) != count {
			t.Errorf("compiled %s queries=%v want%d", name, queries, count)
		}
		for _, q := range queries {
			if name != "Raw" && (name != "CheckAliases" || q["operation"] == "Validate") && q["model"] != "example.test/app.Person" {
				t.Errorf("%s model lost: %v", name, q)
			}
		}
	}
	fixtureEdge(t, scan, "fn::example.test/app.Authorize", "fn::example.test/app.CanRead", "policy")
	fixtureEdge(t, scan, "fn::example.test/app.Allows", "fn::example.test/app.Factory", "policy")
}

func TestNativeAdapterDynamicRouteConfigurationIsExplicit(t *testing.T) {
	s := scanFiles(t, map[string]string{"routes.go": `package app
 import("go.laravel.com/routing";"go.laravel.com/web")
 func Handler(*web.Request)*web.Response{return nil}
 func Prefix()string{return "/configured"}
 func Routes(r *routing.Router){r.Prefix(Prefix()).Domain(Prefix()).Get("/path",Handler).Name(Prefix())}
 `})
	found := false
	for _, n := range s.Graph.Nodes {
		if n.Type == "route" {
			found = true
			if n.Data["unresolved"] != true || !strings.Contains(n.ID, "dynamic-prefix") || !strings.Contains(n.ID, "dynamic-domain") {
				t.Fatal(n)
			}
		}
	}
	if !found || !hasDiagnostic(s, "dynamic-route-configuration") {
		t.Fatal("missing dynamic route facts")
	}
}

func TestNativeAdapterStoredRoutesAndWithout(t *testing.T) {
	s := scanFiles(t, map[string]string{"routes.go": `package app
 import("go.laravel.com/routing";"go.laravel.com/web")
 type Guard struct{Value string};func(Guard)Handle(r *web.Request,next web.Next)*web.Response{return next(r)}
 func Handler(*web.Request)*web.Response{return nil}
 func Routes(r *routing.Router){r.Name("group.").Middleware(Guard{}).Get("/fluent",Handler).Name("first").Name("last").Without(Guard{});stored:=r.Name("group.").Get("/stored",Handler);alias:=stored;alias.Name("old");stored.Name("new");alias.Without(Guard{});stored.Middleware(Guard{});var declared=r.Get("/declared",Handler);declared.Name("declared")}
 `})
	for uri, name := range map[string]string{"/fluent": "group.last", "/stored": "group.new", "/declared": "declared"} {
		n := fixtureNode(t, s, "route::GET::"+uri)
		if n.Data["name"] != name {
			t.Errorf("%s name=%v want%s", uri, n.Data["name"], name)
		}
		if got := n.Data["middleware"].([]string); len(got) != 0 {
			t.Errorf("%s middleware=%v", uri, got)
		}
	}
}

func TestNativeAdapterTypedDatabaseAliases(t *testing.T) {
	s := scanFiles(t, map[string]string{"query.go": `package app
 import("context";"go.laravel.com/model";"go.laravel.com/db";"go.laravel.com/validation")
 type Person struct{ID int64};type Rule[T any]=model.UniqueRule[T];type Schema=db.SchemaBuilder;type Migration=db.Migrator
 func Check(ctx context.Context,rule Rule[Person],s *Schema,m *Migration){_=rule.Validate(ctx,validation.Field{});_,_=s.HasTable(ctx,"people");_,_=m.Status(ctx)}
 `})
	queries := dataList(t, fixtureNode(t, s, "fn::example.test/app.Check"), "dbQueries")
	if len(queries) != 3 {
		t.Fatalf("typed database operations=%v", queries)
	}
	if queries[0]["model"] != "example.test/app.Person" {
		t.Fatalf("generic alias model=%v", queries[0])
	}
}
