package scanner_test

import (
	"context"
	"github.com/jyoungblood/laravel-brain-go/scanner"
	"reflect"
	"testing"
)

func TestFlowLeafAssignmentAndQueryLoopBoundaries(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package app
import("context";"go.laravel.com/db";"go.laravel.com/cache";"time")
type Item struct{Value int};func Work(){};func Wrap(f func()){f()}
func Handler(ctx context.Context,items []Item){Work();x:=cache.Get[int](ctx,"assigned");_=x;Wrap(func(){db.Table("orders").Count(ctx)});Wrap(func(){for range items{db.Table("orders").Count(ctx)}});for _,item:=range items{Work();_=item.Value};db.Table("orders").Count(ctx)}
func Memo(ctx context.Context){cache.Remember[int](ctx,"memo",time.Minute,func(context.Context)(int,error){return 1,nil})}
`})
	steps := dataList(t, fixtureNode(t, s, "fn::example.test/app.Handler"), "flowSteps")
	if steps[0]["type"] != "call" || steps[0]["body"] != nil || steps[0]["cache"] != nil {
		t.Fatal("leaf is not a leaf", steps[0])
	}
	if steps[1]["type"] != "cache" || steps[1]["cache"].(map[string]any)["key"] != "assigned" {
		t.Fatal("assignment lost cache", steps[1])
	}
	if steps[3]["n1"] == true || steps[3]["body"].([]any)[0].(map[string]any)["n1"] == true {
		t.Fatal("single callback query flagged", steps[3])
	}
	if steps[4]["n1"] != true {
		t.Fatal("nested callback loop not flagged", steps[4])
	}
	if steps[5]["n1"] == true || steps[6]["n1"] == true {
		t.Fatal("ordinary collaborator/property or subsequent query flagged", steps[5:])
	}
	memo := dataList(t, fixtureNode(t, s, "fn::example.test/app.Memo"), "flowSteps")[0]
	if memo["cache"].(map[string]any)["key"] != "memo" || len(memo["body"].([]any)) != 1 {
		t.Fatal("callback body lost cache", memo)
	}
}
func TestFlowCacheTogglePreservesAllStatements(t *testing.T) {
	root := project(t, map[string]string{"main.go": `package app
import("context";"go.laravel.com/cache")
func Work(){};func Handler(ctx context.Context){Work();value:=cache.Get[int](ctx,"key");_=value;return}`})
	on, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	off, err := scanner.Scan(context.Background(), root, scanner.Options{DisableCacheOperations: true})
	if err != nil {
		t.Fatal(err)
	}
	left := dataList(t, fixtureNode(t, on, "fn::example.test/app.Handler"), "flowSteps")
	right := dataList(t, fixtureNode(t, off, "fn::example.test/app.Handler"), "flowSteps")
	if len(left) != 4 || len(right) != 4 {
		t.Fatal(left, right)
	}
	if left[1]["type"] != "cache" || right[1]["type"] != "assign" {
		t.Fatal(left, right)
	}
	for i := range left {
		if left[i]["label"] != right[i]["label"] || left[i]["line"] != right[i]["line"] || right[i]["cache"] != nil {
			t.Fatal(left, right)
		}
	}
	delete(left[1], "cache")
	left[1]["type"] = "assign"
	if !reflect.DeepEqual(left, right) {
		t.Fatal("toggle changed control flow", left, right)
	}
}

func TestFlowLockAndMemoChainsRetainCacheOrigin(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package app
import("context";"time";"go.laravel.com/cache")
type Other struct{};func(Other)Lock(string,time.Duration)Other{return Other{}};func(Other)Run(context.Context,func(context.Context)error){}
func Handler(ctx context.Context){cache.Lock("first",time.Second).Run(ctx,func(context.Context)error{return nil});cache.Lock("second",time.Second).BlockRun(ctx,time.Second,func(context.Context)error{return nil});cache.Memo().Get[int](ctx,"memo");Other{}.Lock("wrong",time.Second).Run(ctx,func(context.Context)error{return nil})}`})
	steps := dataList(t, fixtureNode(t, s, "fn::example.test/app.Handler"), "flowSteps")
	for i, key := range []string{"first", "second", "memo"} {
		m, ok := steps[i]["cache"].(map[string]any)
		if !ok || m["key"] != key {
			t.Fatal(steps)
		}
		if i < 2 && m["kind"] != "lock" {
			t.Fatal(m)
		}
	}
	if steps[3]["cache"] != nil {
		t.Fatal("non-cache chain matched", steps[3])
	}
}
