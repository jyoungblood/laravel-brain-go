package scanner_test

import (
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestJSONFieldSelectionMatchesCompiledNativeFixture(t *testing.T) {
	definitions, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/serialization/serialization.go")
	if err != nil {
		t.Fatal(err)
	}
	s := scanFiles(t, map[string]string{
		"serialization/types.go": string(definitions),
		"handlers/show.go": `package handlers
import("go.laravel.com/web";"example.test/app/serialization")
func Depth()*web.Response{return web.JSON(serialization.Response{})}
func Ambiguity()*web.Response{return web.JSON(serialization.Ambiguous{})}
func Exported()*web.Response{return web.JSON(serialization.Exported{})}
func Named()*web.Response{return web.JSON(serialization.Named{})}`,
	})
	for name, want := range map[string][]string{
		"Response":  {"Clash", "Left", "Name", "Right"},
		"Ambiguous": {"Left", "Name", "Right"},
		"Exported":  {"Visible"},
		"Named":     {"nested"},
	} {
		node := fixtureNode(t, s, "type::example.test/app/serialization."+name)
		var got []string
		for _, row := range dataList(t, node, "payloadKeys") {
			got = append(got, row["key"].(string))
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s keys=%v want=%v", name, got, want)
		}
		if node.Data["serialization"].(map[string]any)["payloadUnknown"] != false {
			t.Errorf("%s known fields reported unknown", name)
		}
	}
}

func TestJSONResourcesComposeWithoutSelfLoops(t *testing.T) {
	s := scanFiles(t, map[string]string{"resources/resources.go": "package resources\ntype Author struct{ID int64 `json:\"id\"`; Secret string `json:\"-\"`}\ntype Article struct{Title string `json:\"title\"`;Author Author `json:\"author\"`;Next *Article `json:\"next,omitempty\"`}", "handlers/show.go": `package handlers
import("go.laravel.com/web";"example.test/app/resources")
func Show()*web.Response{return web.JSON(resources.Article{})}`})
	article := fixtureNode(t, s, "type::example.test/app/resources.Article")
	author := fixtureNode(t, s, "type::example.test/app/resources.Author")
	if !hasEdge(s, "fn::example.test/app/handlers.Show", article.ID, "uses-resource") || !hasEdge(s, article.ID, author.ID, "resource-to-resource") {
		t.Fatal("missing response composition")
	}
	for _, e := range s.Graph.Edges {
		if e.Source == e.Target && e.Type == "resource-to-resource" {
			t.Fatal("self-loop", e)
		}
	}
	rows := dataList(t, article, "payloadKeys")
	if len(rows) != 3 || rows[0]["key"] != "title" || rows[1]["key"] != "author" || rows[2]["conditional"] != true {
		t.Fatal(rows)
	}
	if len(dataList(t, author, "payloadKeys")) != 1 {
		t.Fatal(author.Data)
	}
}
func TestJSONMapPayloadOrderExpressionsAndUnknownBuilders(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import "go.laravel.com/web"
func Show(key string)*web.Response{return web.JSON(map[string]any{"id":1,"title":"hello",key:42})}
func Unknown()*web.Response{m:=map[string]any{};m["runtime"]=1;return web.JSON(m)}`})
	known := fixtureNode(t, s, "resource::response::fn::example.test/app.Show")
	rows := dataList(t, known, "payloadKeys")
	if len(rows) != 3 || rows[0]["key"] != "id" || rows[1]["value"] != `"hello"` || rows[2]["key"] != "key" || rows[2]["computed"] != true {
		t.Fatal(rows)
	}
	unknown := fixtureNode(t, s, "resource::response::fn::example.test/app.Unknown")
	if len(dataList(t, unknown, "payloadKeys")) != 0 || unknown.Data["serialization"].(map[string]any)["payloadUnknown"] != true {
		t.Fatal("computed payload guessed", unknown.Data)
	}
}
func TestCustomJSONSerializationRetainsItsExplicitBoundary(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("encoding/json";"go.laravel.com/web")
type Article struct{Internal string}
func(a Article)MarshalJSON()([]byte,error){return json.Marshal(map[string]any{"title":a.Internal})}
func Show()*web.Response{return web.JSON(Article{})}`})
	n := fixtureNode(t, s, "type::example.test/app.Article")
	rows := dataList(t, n, "payloadKeys")
	if n.Type != "resource" || len(rows) != 1 || rows[0]["key"] != "title" || rows[0]["value"] != "a.Internal" {
		t.Fatal(n.Data)
	}
	if !hasEdge(s, n.ID, "fn::example.test/app.Article.MarshalJSON", "serializes-with") {
		t.Fatal("custom marshaler edge absent")
	}
}

func TestCustomJSONSerializationPreservesUnknownBranches(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("encoding/json";"go.laravel.com/web")
type Article struct{Known bool;Dynamic map[string]any}
func(a Article)MarshalJSON()([]byte,error){if a.Known{return json.Marshal(map[string]any{"known":true})};return json.Marshal(a.Dynamic)}
func Show()*web.Response{return web.JSON(Article{})}`})
	n := fixtureNode(t, s, "type::example.test/app.Article")
	rows := dataList(t, n, "payloadKeys")
	if len(rows) != 1 || rows[0]["key"] != "known" || n.Data["serialization"].(map[string]any)["payloadUnknown"] != true {
		t.Fatalf("partial known payload incorrectly reported complete: %v", n.Data)
	}
}
func TestServiceMemberMetadataIncludesPrivateAndUncalledMethods(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
type Service struct{}
func(Service)Build(value string)(string,error){return value,nil}
func(Service)Purge(){}
func(Service)format(value []string)string{return ""}
func Handler(s Service){s.Build("x")}`})
	n := fixtureNode(t, s, "type::example.test/app.Service")
	members := dataList(t, n, "members")
	if len(members) != 3 {
		t.Fatal(members)
	}
	byName := map[string]map[string]any{}
	for _, m := range members {
		byName[m["name"].(string)] = m
	}
	if byName["Build"]["invoked"] != true || byName["Purge"]["invoked"] != false || byName["format"]["visibility"] != "private" {
		t.Fatal(members)
	}
	if byName["Build"]["returnType"] != "(string, error)" || !strings.Contains(fixtureJSON(t, byName["format"]["params"]), "[]string") {
		t.Fatal(members)
	}
}

func TestResourceBranchesCollectionsQueriesAndOpaquePayloads(t *testing.T) {
	s := scanFiles(t, map[string]string{"resources/types.go": `package resources
import("encoding/json";"context";"go.laravel.com/model")
type Article struct{ID int;Private bool};type Hidden struct{}
func(a Article)MarshalJSON()([]byte,error){if a.Private{return json.Marshal(map[string]any{"id":a.ID,"secret":true})};return json.Marshal(map[string]any{"id":a.ID,"public":true})}
func(Hidden)MarshalJSON()([]byte,error){m:=map[string]any{};m["secret"]=true;return json.Marshal(m)}
func Read(ctx context.Context){model.Query[Article]().Count(ctx)}
`, "handlers/show.go": `package handlers
import("context";"go.laravel.com/web";"example.test/app/resources")
func Show(ctx context.Context)*web.Response{resources.Read(ctx);return web.JSON([]resources.Article{{}})}
func Again()*web.Response{return web.Created(&resources.Article{})}
func Hidden()*web.Response{return web.JSON(resources.Hidden{})}
func Missing()*web.Response{return web.JSON(External{})}
`})
	article := fixtureNode(t, s, "model::example.test/app/resources.Article")
	rows := dataList(t, article, "payloadKeys")
	if len(rows) != 4 || rows[0]["key"] != "id" || rows[1]["key"] != "secret" || rows[2]["key"] != "id" || rows[3]["key"] != "public" {
		t.Fatal(rows)
	}
	for _, fn := range []string{"Show", "Again"} {
		if !hasEdge(s, "fn::example.test/app/handlers."+fn, article.ID, "uses-resource") {
			t.Error("missing collection/pointer resource", fn)
		}
	}
	if !hasEdge(s, "fn::example.test/app/resources.Read", article.ID, "uses-model") {
		t.Fatal("query adjacent to serialization missing")
	}
	hidden := fixtureNode(t, s, "type::example.test/app/resources.Hidden")
	if len(dataList(t, hidden, "payloadKeys")) != 0 || hidden.Data["serialization"].(map[string]any)["payloadUnknown"] != true {
		t.Fatal(hidden.Data)
	}
	missing := fixtureNode(t, s, "resource::response::fn::example.test/app/handlers.Missing")
	if len(dataList(t, missing, "payloadKeys")) != 0 || missing.Data["serialization"].(map[string]any)["payloadUnknown"] != true {
		t.Fatal(missing.Data)
	}
}

func TestJSONPointerEmbeddingAndReceiverDependentSerialization(t *testing.T) {
	definitions, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/serialization/serialization.go")
	if err != nil {
		t.Fatal(err)
	}
	s := scanFiles(t, map[string]string{"serialization/types.go": string(definitions), "handlers.go": `package app
 import("go.laravel.com/web";"example.test/app/serialization")
 func Optional()*web.Response{return web.JSON(serialization.OptionalEmbedding{})}
 func Value()*web.Response{return web.JSON(serialization.PointerPayload{})}
 func Pointer()*web.Response{return web.JSON(&serialization.PointerPayload{})}
 func NotMarshaler()*web.Response{return web.JSON(serialization.NamedLikeMarshaler{})}
func Text()*web.Response{return web.JSON(serialization.TextPayload{})}
 `})
	n := fixtureNode(t, s, "type::example.test/app/serialization.OptionalEmbedding")
	for _, row := range dataList(t, n, "payloadKeys") {
		if row["conditional"] != true {
			t.Errorf("nil embedded pointer falsely required: %v", row)
		}
	}
	pointer := fixtureNode(t, s, "type::example.test/app/serialization.PointerPayload")
	metadata := pointer.Data["serialization"].(map[string]any)
	if metadata["receiverDependent"] != true || metadata["payloadUnknown"] != true {
		t.Errorf("shared value/pointer type claims one certain serialization: %v", pointer.Data)
	}
	text := fixtureNode(t, s, "type::example.test/app/serialization.TextPayload")
	if len(dataList(t, text, "payloadKeys")) != 0 || text.Data["serialization"].(map[string]any)["customMethod"] != "MarshalText" {
		t.Errorf("text marshaler treated as object fields: %v", text.Data)
	}
	normal := fixtureNode(t, s, "type::example.test/app/serialization.NamedLikeMarshaler")
	rows := dataList(t, normal, "payloadKeys")
	if len(rows) != 1 || rows[0]["key"] != "Public" || normal.Data["serialization"].(map[string]any)["custom"] == true {
		t.Errorf("wrong-signature method treated as json.Marshaler: %v", normal.Data)
	}
}
