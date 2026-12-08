package scanner_test

import (
	"os"
	"testing"
)

func TestTransactionContextAssignmentsRespectGoBindingSemantics(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
import("context";"go.laravel.com/db")
func Swap(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{txctx,ctx=ctx,txctx;SwapInside(ctx);SwapOutside(txctx);return nil})}
func Block(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{{txctx=ctx};AfterBlock(txctx);return nil})}
func Shadow(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{{txctx:=ctx;ShadowInside(txctx)};AfterShadow(txctx);return nil})}
func ZeroShadow(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{{var txctx context.Context;ZeroInside(txctx)};AfterZero(txctx);return nil})}
func Branch(ctx context.Context,choose bool)error{return db.Transaction(ctx,func(txctx context.Context)error{if choose{txctx=ctx};AfterBranch(txctx);return nil})}
func SameBranch(ctx context.Context,choose bool)error{return db.Transaction(ctx,func(txctx context.Context)error{var selected context.Context;if choose{selected=txctx}else{selected=txctx};AfterSame(selected);return nil})}
func SwapInside(context.Context){};func SwapOutside(context.Context){};func AfterBlock(context.Context){};func ShadowInside(context.Context){};func AfterShadow(context.Context){};func ZeroInside(context.Context){};func AfterZero(context.Context){};func AfterBranch(context.Context){};func AfterSame(context.Context){}
`})
	for _, test := range []struct {
		name          string
		transactional bool
	}{
		{"SwapInside", true}, {"SwapOutside", false}, {"AfterBlock", false}, {"ShadowInside", false}, {"AfterShadow", true}, {"ZeroInside", false}, {"AfterZero", true}, {"AfterBranch", false}, {"AfterSame", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			regions := dataList(t, fixtureNode(t, scan, "fn::example.test/app."+test.name), "regions")
			if (len(regions) > 0) != test.transactional {
				t.Fatalf("transaction evidence=%v want membership %v", regions, test.transactional)
			}
		})
	}
}

func TestAssignmentsCaptureParallelFunctionsAndStringValues(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
import "go.laravel.com/web"
func A(){};func B(){}
func Swap(){first,second:=A,B;first,second=second,first;first();second()}
func Alias(){name:="first";alias:=name;name="second";_=name;web.View(alias,nil)}
func Concat(){name:="first";alias:=name+"-suffix";name="second";_=name;web.View(alias,nil)}
func Decl(){name:="first";var alias=name+"-suffix";name="second";_=name;web.View(alias,nil)}
`, "resources/views/first.html": "first", "resources/views/first-suffix.html": "first suffix", "resources/views/second.html": "second", "resources/views/second-suffix.html": "second suffix"})
	for _, target := range []string{"A", "B"} {
		if !hasEdge(scan, "fn::example.test/app.Swap", "fn::example.test/app."+target, "calls") {
			t.Errorf("parallel swap lost %s", target)
		}
	}
	for _, item := range []struct{ fn, target string }{{"Alias", "first"}, {"Concat", "first-suffix"}, {"Decl", "first-suffix"}} {
		if !hasEdge(scan, "fn::example.test/app."+item.fn, "view::"+item.target, "renders") {
			t.Errorf("%s lost captured string", item.fn)
		}
		if hasEdge(scan, "fn::example.test/app."+item.fn, "view::second", "renders") || hasEdge(scan, "fn::example.test/app."+item.fn, "view::second-suffix", "renders") {
			t.Errorf("%s re-evaluated assigned value", item.fn)
		}
	}
}

func TestCompoundStringAssignmentRetainsPrefix(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app;import "go.laravel.com/web";func Page(){name:="first";name+="-suffix";web.View(name,nil)}`, "resources/views/first-suffix.html": "yes", "resources/views/-suffix.html": "wrong"})
	if !hasEdge(scan, "fn::example.test/app.Page", "view::first-suffix", "renders") {
		t.Fatal("compound string assignment lost prefix")
	}
	if hasEdge(scan, "fn::example.test/app.Page", "view::-suffix", "renders") {
		t.Fatal("compound assignment replaced value")
	}
}

func TestTransactionBindingsMatchCompiledNativeSource(t *testing.T) {
	source, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/scannercontracts/transaction_bindings.go")
	if err != nil {
		t.Fatal(err)
	}
	scan := scanFiles(t, map[string]string{"bindings.go": string(source)})
	for _, test := range []struct {
		name          string
		transactional bool
	}{
		{"SwapInside", true}, {"SwapOutside", false}, {"AfterBlock", false}, {"ShadowInside", false}, {"AfterShadow", true}, {"ZeroInside", false}, {"AfterZero", true}, {"AfterBranch", false}, {"AfterSame", true}, {"Immediate", true}, {"Parameter", true}, {"StoredOriginal", true}, {"StoredReplacement", false}, {"AfterClosure", false}, {"InsideSelect", true}, {"AfterSelect", false}, {"InsideType", true}, {"AfterType", false}, {"Parentheses", true}, {"ConditionalClosure", false}, {"DeferredClosure", false}, {"AfterYield", false},
	} {
		regions := dataList(t, fixtureNode(t, scan, "fn::example.test/app.Binding"+test.name), "regions")
		if (len(regions) > 0) != test.transactional {
			t.Errorf("native Binding%s=%v want %v", test.name, regions, test.transactional)
		}
	}
}

func TestTransactionsFollowSelectAndTypeSwitchBindings(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
import("context";"go.laravel.com/db")
func Select(ctx context.Context,ch chan int)error{return db.Transaction(ctx,func(txctx context.Context)error{select{case <-ch:InsideSelect(txctx);txctx=ctx;default:txctx=ctx};AfterSelect(txctx);return nil})}
func Types(ctx context.Context,value any)error{return db.Transaction(ctx,func(txctx context.Context)error{switch value.(type){case int:InsideType(txctx);txctx=ctx;default:txctx=ctx};AfterType(txctx);return nil})}
func InsideSelect(context.Context){};func AfterSelect(context.Context){};func InsideType(context.Context){};func AfterType(context.Context){}
`})
	for _, name := range []string{"InsideSelect", "InsideType"} {
		if len(dataList(t, fixtureNode(t, scan, "fn::example.test/app."+name), "regions")) != 1 {
			t.Errorf("%s lost transaction", name)
		}
	}
	for _, name := range []string{"AfterSelect", "AfterType"} {
		if regions := dataList(t, fixtureNode(t, scan, "fn::example.test/app."+name), "regions"); len(regions) != 0 {
			t.Errorf("%s retained transaction %v", name, regions)
		}
	}
}

func TestTransactionsFollowInvokedClosuresButNotStoredBodies(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
import("context";"go.laravel.com/db")
func Work(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{
 func(){Immediate(txctx)}()
 func(passed context.Context){Parameter(passed)}(txctx)
 stored:=func(){Stored(txctx)};stored()
 unused:=func(){Unused(txctx)};_=unused
 func(){txctx=ctx}();AfterMutation(txctx)
 return nil
})}
func Immediate(context.Context){};func Parameter(context.Context){};func Stored(context.Context){};func Unused(context.Context){};func AfterMutation(context.Context){}
`})
	for _, name := range []string{"Immediate", "Parameter", "Stored"} {
		if len(dataList(t, fixtureNode(t, scan, "fn::example.test/app."+name), "regions")) != 1 {
			t.Errorf("synchronous %s lost transaction", name)
		}
	}
	for _, name := range []string{"Unused", "AfterMutation"} {
		if regions := dataList(t, fixtureNode(t, scan, "fn::example.test/app."+name), "regions"); len(regions) != 0 {
			t.Errorf("%s acquired stale transaction %v", name, regions)
		}
	}
}

func TestStoredClosureAliasKeepsFunctionValue(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
import("context";"go.laravel.com/db")
func Work(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{
 current:=func(){Original(txctx)};saved:=current;current=func(){Replacement(txctx)};_=current;saved();return nil
})}
func Original(context.Context){};func Replacement(context.Context){}
`})
	if len(dataList(t, fixtureNode(t, scan, "fn::example.test/app.Original"), "regions")) != 1 {
		t.Error("copied closure lost original function")
	}
	if regions := dataList(t, fixtureNode(t, scan, "fn::example.test/app.Replacement"), "regions"); len(regions) != 0 {
		t.Errorf("copied closure reevaluated replacement %v", regions)
	}
}

func TestTransactionExpressionsAndClosureExitStates(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
import("context";"go.laravel.com/db")
func Work(ctx context.Context,choose bool)error{return db.Transaction(ctx,func(txctx context.Context)error{
 WithParens((txctx)); current:=txctx
 func(){if choose{current=ctx;return}}();AfterConditionalClosure(current)
 current=txctx;func(){if choose{current=ctx;return};current=ctx}();AfterAllExits(current)
 return nil
})}
func WithParens(context.Context){};func AfterConditionalClosure(context.Context){};func AfterAllExits(context.Context){}
`})
	for _, item := range []struct {
		name string
		want bool
	}{{"WithParens", true}, {"AfterConditionalClosure", false}, {"AfterAllExits", false}} {
		regions := dataList(t, fixtureNode(t, scan, "fn::example.test/app."+item.name), "regions")
		if (len(regions) > 0) != item.want {
			t.Errorf("%s regions=%v want membership %v", item.name, regions, item.want)
		}
	}
}

func TestClosureDeferredCleanupEndsAtInvocationExit(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
import("context";"go.laravel.com/db")
func Work(ctx context.Context){tx,_:=db.From(ctx).Begin(ctx);func(){defer tx.Rollback(ctx);BeforeCleanup(tx.Context(ctx))}();AfterCleanup(tx.Context(ctx))}
func Outer(ctx context.Context){tx,_:=db.From(ctx).Begin(ctx);defer tx.Rollback(ctx);BeforeOuterCleanup(tx.Context(ctx))}
func BeforeCleanup(context.Context){};func AfterCleanup(context.Context){};func BeforeOuterCleanup(context.Context){}
`})
	for _, item := range []struct {
		name string
		want bool
	}{{"BeforeCleanup", true}, {"AfterCleanup", false}, {"BeforeOuterCleanup", true}} {
		regions := dataList(t, fixtureNode(t, scan, "fn::example.test/app."+item.name), "regions")
		if (len(regions) > 0) != item.want {
			t.Errorf("%s regions=%v want membership %v", item.name, regions, item.want)
		}
	}
}

func TestIteratorCallbackWritesMakeLaterContextUncertain(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
import("context";"go.laravel.com/db";"go.laravel.com/model")
type User struct{ID int64}
func Work(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{
 current:=txctx
 seq:=model.Query[User]().Chunk(txctx,10)
 seq(func(rows []User,err error)bool{current=ctx;return false})
 AfterYield(current)
 return nil
})}
func AfterYield(context.Context){}
`})
	if regions := dataList(t, fixtureNode(t, scan, "fn::example.test/app.AfterYield"), "regions"); len(regions) != 0 {
		t.Fatalf("iterator may mutate captured context: %v", regions)
	}
}
