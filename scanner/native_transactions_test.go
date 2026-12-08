package scanner_test

import (
	"context"
	"github.com/jyoungblood/laravel-brain-go/scanner"
	"os"
	"testing"
)

func TestNativeTransactionsFollowOnlyBoundContexts(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/db";"go.laravel.com/model")
type User struct{ID int64}
func Work(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{Inside(txctx);Outside(ctx);Pass(txctx,ctx);_,err:=model.Find[User](txctx,1);return err})}
func Inside(context.Context){}
func Outside(context.Context){}
func Pass(inside,outside context.Context){DeepInside(inside);DeepOutside(outside)}
func DeepInside(context.Context){}
func DeepOutside(context.Context){}
`})
	for _, name := range []string{"Inside", "Pass", "DeepInside"} {
		if len(dataList(t, fixtureNode(t, scan, "fn::example.test/app."+name), "regions")) != 1 {
			t.Errorf("%s lost transaction context", name)
		}
	}
	for _, name := range []string{"Outside", "DeepOutside"} {
		if len(dataList(t, fixtureNode(t, scan, "fn::example.test/app."+name), "regions")) != 0 {
			t.Errorf("%s inherited unrelated context", name)
		}
	}
	model := fixtureNode(t, scan, "model::example.test/app.User")
	if len(dataList(t, model, "regions")) != 1 {
		t.Fatal("model operation lost transaction membership")
	}
}

func TestNativeManualTransactionsAndCompensationAreContextBound(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/db")
func Commit(ctx context.Context)error{
 tx,err:=db.From(ctx).Begin(ctx);if err!=nil{return err};defer tx.Rollback(ctx)
 txctx:=tx.Context(ctx);Inside(txctx);Outside(ctx);if err:=tx.Commit(ctx);err!=nil{return err};After(txctx);return nil
}
func Rollback(ctx context.Context)error{
 tx,err:=db.From(ctx).Begin(ctx);if err!=nil{return err};txctx:=tx.Context(ctx);Before(txctx)
 if err:=Risk(txctx);err!=nil{tx.Rollback(ctx);Compensate(ctx);return err};return tx.Commit(ctx)
}
func Inside(context.Context){};func Outside(context.Context){};func After(context.Context){};func Before(context.Context){};func Risk(context.Context)error{return nil};func Compensate(context.Context){}
`})
	for _, name := range []string{"Inside", "Before", "Risk"} {
		regions := dataList(t, fixtureNode(t, scan, "fn::example.test/app."+name), "regions")
		if len(regions) != 1 || regions[0]["kind"] != "transaction" {
			t.Errorf("%s regions=%v", name, regions)
		}
	}
	for _, name := range []string{"Outside", "After"} {
		if len(dataList(t, fixtureNode(t, scan, "fn::example.test/app."+name), "regions")) != 0 {
			t.Errorf("%s wrongly transactional", name)
		}
	}
	compensation := dataList(t, fixtureNode(t, scan, "fn::example.test/app.Compensate"), "regions")
	if len(compensation) != 1 || compensation[0]["kind"] != "rollback" {
		t.Fatalf("compensation=%v", compensation)
	}
}

func TestNativeNamedConnectionsAndDomainTransactions(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/db")
func Named(ctx context.Context)error{tenant:=db.Connection(ctx,"tenant");return db.Transaction(tenant,func(tx context.Context)error{Inside(tx);return nil})}
type Domain struct{};func(Domain)Transaction(ctx context.Context,fn func(context.Context)error)error{return fn(ctx)}
func Other(ctx context.Context){Domain{}.Transaction(ctx,func(ctx context.Context)error{Outside(ctx);return nil})}
func Inside(context.Context){};func Outside(context.Context){}
`})
	if len(dataList(t, fixtureNode(t, scan, "fn::example.test/app.Inside"), "regions")) != 1 {
		t.Fatal("named context lost transaction")
	}
	if len(dataList(t, fixtureNode(t, scan, "fn::example.test/app.Outside"), "regions")) != 0 {
		t.Fatal("domain transaction mistaken for framework")
	}
}

func TestNativeTransactionRegionOrderingAndMultipleKinds(t *testing.T) {
	root := project(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/db")
func A(ctx context.Context)error{return db.Transaction(ctx,func(ctx context.Context)error{Shared(ctx);return nil})}
func B(ctx context.Context)error{tx,err:=db.From(ctx).Begin(ctx);if err!=nil{return err};tx.Rollback(ctx);Shared(ctx);return nil}
func Shared(context.Context){}
`})
	var first string
	for i := 0; i < 12; i++ {
		scan, err := scanner.Scan(context.Background(), root, scanner.Options{})
		if err != nil {
			t.Fatal(err)
		}
		regions := dataList(t, fixtureNode(t, scan, "fn::example.test/app.Shared"), "regions")
		if len(regions) != 2 {
			t.Fatalf("regions=%v", regions)
		}
		kinds := map[string]bool{}
		ids := map[string]bool{}
		for _, r := range regions {
			kinds[r["kind"].(string)] = true
			ids[r["id"].(string)] = true
		}
		if !kinds["transaction"] || !kinds["rollback"] || len(ids) != 2 {
			t.Fatalf("mismatched region identities=%v", regions)
		}
		value := fixtureJSON(t, regions)
		if i == 0 {
			first = value
		} else if first != value {
			t.Fatal("traversal order changed region metadata")
		}
	}
}

func TestNativeRollbackWinsOnlyWithinItsOwnSpan(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/db")
func Work(ctx context.Context)error{tx,err:=db.From(ctx).Begin(ctx);if err!=nil{return err};Shared(tx.Context(ctx));tx.Rollback(ctx);Shared(ctx);return nil}
func Other(ctx context.Context)error{return db.Transaction(ctx,func(tx context.Context)error{Shared(tx);return nil})}
func Shared(context.Context){}
`})
	regions := dataList(t, fixtureNode(t, scan, "fn::example.test/app.Shared"), "regions")
	if len(regions) != 2 {
		t.Fatalf("same span stamped twice or lost another span: %v", regions)
	}
	kinds := map[string]int{}
	for _, r := range regions {
		kinds[r["kind"].(string)]++
	}
	if kinds["rollback"] != 1 || kinds["transaction"] != 1 {
		t.Fatalf("rollback leaked across span identity: %v", regions)
	}
}

func TestNativeTransactionsRespectImmediateAndDeferredExecution(t *testing.T) {
	scan := scanFiles(t, map[string]string{
		"events/events.go": `package events;type Changed struct{}`,
		"jobs/jobs.go": `package jobs
import "context"
type Sync struct{};func(Sync)Handle(ctx context.Context)error{SyncWork(ctx);return nil};func SyncWork(context.Context){}
type Async struct{};func(Async)Handle(ctx context.Context)error{AsyncWork(ctx);return nil};func AsyncWork(context.Context){}
`,
		"main.go": `package main
import("context";l "go.laravel.com";"go.laravel.com/db";"go.laravel.com/event";"go.laravel.com/queue";"example.test/app/events";"example.test/app/jobs")
var Listeners=[]l.Listener{l.ListenAtDispatch(Immediate),l.Listen(Deferred)}
func Immediate(ctx context.Context,e events.Changed)error{ImmediateWork(ctx);return nil};func ImmediateWork(context.Context){}
func Deferred(ctx context.Context,e events.Changed)error{DeferredWork(ctx);return nil};func DeferredWork(context.Context){}
func Work(ctx context.Context)error{return db.TransactionWithAttempts(ctx,3,Callback)}
func Callback(ctx context.Context)error{event.Dispatch(ctx,events.Changed{});queue.DispatchSync(ctx,jobs.Sync{});queue.Dispatch(ctx,jobs.Async{});return nil}
`})
	for _, id := range []string{"fn::example.test/app.Callback", "fn::example.test/app.Immediate", "fn::example.test/app.ImmediateWork", "fn::example.test/app/jobs.Sync.Handle", "fn::example.test/app/jobs.SyncWork"} {
		if len(dataList(t, fixtureNode(t, scan, id), "regions")) != 1 {
			t.Errorf("immediate invocation lost transaction: %s", id)
		}
	}
	for _, id := range []string{"fn::example.test/app.Deferred", "fn::example.test/app.DeferredWork", "fn::example.test/app/jobs.Async.Handle", "fn::example.test/app/jobs.AsyncWork"} {
		if len(dataList(t, fixtureNode(t, scan, id), "regions")) != 0 {
			t.Errorf("deferred invocation inherited transaction: %s", id)
		}
	}
}

func TestNativeTransactionsIncludeExecutedFluentAndInferredModels(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/db";"go.laravel.com/model")
type Created struct{ID int64};type Read struct{ID int64};type Passed struct{ID int64};type Outside struct{ID int64};type Built struct{ID int64}
func Work(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{
 created:=Created{};_ = model.Create(txctx,&created)
 _,_=model.Query[Read]().Get(txctx)
 Use(txctx,model.Query[Passed]())
 _,_=model.Query[Outside]().Get(ctx)
 _ = model.Query[Built]().Select("id")
 return nil
})}
func Use(ctx context.Context,q *model.Builder[Passed]){_,_=q.Get(ctx)}`})
	for _, name := range []string{"Created", "Read", "Passed"} {
		n := fixtureNode(t, scan, "model::example.test/app."+name)
		if len(dataList(t, n, "regions")) != 1 {
			t.Errorf("%s lost transaction: %#v", name, n.Data["regions"])
		}
	}
	for _, name := range []string{"Outside", "Built"} {
		n := fixtureNode(t, scan, "model::example.test/app."+name)
		if len(dataList(t, n, "regions")) != 0 {
			t.Errorf("%s acquired false transaction: %#v", name, n.Data["regions"])
		}
	}
}

func TestNativeTransactionLazyQueryConsumptionKeepsContext(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/db";"go.laravel.com/model")
type Read struct{ID int64};type Outside struct{ID int64};type Built struct{ID int64}
func Work(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{
 seq:=model.Query[Read]().Chunk(txctx,10);alias:=seq;for _,err:=range alias{if err!=nil{return err}}
 for _,err:=range model.Query[Outside]().Chunk(ctx,10){if err!=nil{return err}}
 _ = model.Query[Built]().Chunk(txctx,10)
 return nil
})}`})
	if len(dataList(t, fixtureNode(t, scan, "model::example.test/app.Read"), "regions")) != 1 {
		t.Fatal("consumed query lost transaction")
	}
	for _, name := range []string{"Outside", "Built"} {
		if len(dataList(t, fixtureNode(t, scan, "model::example.test/app."+name), "regions")) != 0 {
			t.Fatalf("%s wrongly transactional", name)
		}
	}
}

func TestNativeTransactionMembershipOnCompiledApplicationModels(t *testing.T) {
	scan, err := scanner.Scan(context.Background(), "../fixtures/laravel", scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(dataList(t, fixtureNode(t, scan, "model::app/models.Order"), "regions")) != 1 {
		t.Fatal("real transaction creation lost its model")
	}
}

func TestNativeTransactionExplicitIteratorAndCapturedYield(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
 import("context";"go.laravel.com/db";"go.laravel.com/model")
 type Explicit struct{ID int64};type Direct struct{ID int64};type Yield struct{ID int64};type Outside struct{ID int64};type Inert struct{ID int64};type YieldOutside struct{ID int64}
 func Work(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{
 seq:=model.Query[Explicit]().Chunk(txctx,10);alias:=seq
 yield:=func([]Explicit,error)bool{_,_=model.Query[Yield]().Get(txctx);_,_=model.Query[YieldOutside]().Get(ctx);return false}
 alias(yield)
 model.Query[Direct]().Chunk(txctx,10)(func([]Direct,error)bool{return false})
 outer:=model.Query[Outside]().Chunk(ctx,10);outer(func([]Outside,error)bool{return false})
 _=model.Query[Inert]().Chunk(txctx,10)
 return nil
 })}`})
	for _, name := range []string{"Explicit", "Direct", "Yield"} {
		if regions := dataList(t, fixtureNode(t, scan, "model::example.test/app."+name), "regions"); len(regions) != 1 {
			t.Errorf("%s lost transaction: %v", name, regions)
		}
	}
	for _, name := range []string{"Outside", "Inert", "YieldOutside"} {
		if regions := dataList(t, fixtureNode(t, scan, "model::example.test/app."+name), "regions"); len(regions) != 0 {
			t.Errorf("%s acquired transaction: %v", name, regions)
		}
	}
}

func TestNativeTransactionContextDerivationsRetainValues(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
 import("context";"time";"go.laravel.com/db";"go.laravel.com/model")
 type Cancel struct{ID int64};type Deadline struct{ID int64};type Timeout struct{ID int64};type Detached struct{ID int64};type Outside struct{ID int64}
 func Work(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{
 cancelctx,cancel:=context.WithCancelCause(txctx);defer cancel(nil);_=model.Create(cancelctx,&Cancel{})
 deadlinetx,deadlinecancel:=context.WithDeadlineCause(txctx,time.Now().Add(time.Hour),nil);defer deadlinecancel();_=model.Create(deadlinetx,&Deadline{})
 timeouttx,timeoutcancel:=context.WithTimeoutCause(txctx,time.Hour,nil);defer timeoutcancel();_=model.Create(timeouttx,&Timeout{})
 detached:=context.WithoutCancel(txctx);_=model.Create(detached,&Detached{})
 outer:=context.WithoutCancel(ctx);_=model.Create(outer,&Outside{})
 return nil
 })}`})
	for _, name := range []string{"Cancel", "Deadline", "Timeout", "Detached"} {
		if regions := dataList(t, fixtureNode(t, scan, "model::example.test/app."+name), "regions"); len(regions) != 1 {
			t.Errorf("%s lost transaction: %v", name, regions)
		}
	}
	if regions := dataList(t, fixtureNode(t, scan, "model::example.test/app.Outside"), "regions"); len(regions) != 0 {
		t.Fatalf("outside derived context acquired transaction: %v", regions)
	}
}

func TestNativeTransactionIteratorCapturesConstructionContextAndMapsSynchronously(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
 import("context";"go.laravel.com/db";"go.laravel.com/model")
 type Captured struct{ID int64};type Swapped struct{ID int64};type Mapped struct{ID int64};type InertMap struct{ID int64}
 func Work(ctx context.Context)error{return db.Transaction(ctx,func(txctx context.Context)error{
 current:=txctx;captured:=model.Query[Captured]().Chunk(current,10);current=ctx;captured(func([]Captured,error)bool{return false})
 outer:=ctx;swapped:=model.Query[Swapped]().Chunk(outer,10);outer=txctx;swapped(func([]Swapped,error)bool{return false})
 mapped:=db.Table("people").ChunkFunc[Mapped](txctx,10,func(mappedctx context.Context,q *db.Query)([]Mapped,error){return model.Query[Mapped]().Get(mappedctx)})
 for _,err:=range mapped{_=err}
 _=db.Table("people").ChunkFunc[InertMap](txctx,10,func(mappedctx context.Context,q *db.Query)([]InertMap,error){return model.Query[InertMap]().Get(mappedctx)})
 return nil
 })}`})
	for _, name := range []string{"Captured", "Mapped"} {
		if regions := dataList(t, fixtureNode(t, scan, "model::example.test/app."+name), "regions"); len(regions) != 1 {
			t.Errorf("%s lost transaction: %v", name, regions)
		}
	}
	for _, name := range []string{"Swapped", "InertMap"} {
		if regions := dataList(t, fixtureNode(t, scan, "model::example.test/app."+name), "regions"); len(regions) != 0 {
			t.Errorf("%s acquired transaction: %v", name, regions)
		}
	}
}

func TestNativeTransactionIteratorContextsOnCompiledSource(t *testing.T) {
	source, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/scannercontracts/transaction_contexts.go")
	if err != nil {
		t.Fatal(err)
	}
	scan := scanFiles(t, map[string]string{"contracts.go": string(source)})
	for _, name := range []string{"TxExplicit", "TxDirect", "TxYield", "TxCancel", "TxDeadline", "TxTimeout", "TxDetached", "TxMapped", "TxNamedMap"} {
		if regions := dataList(t, fixtureNode(t, scan, "model::example.test/app."+name), "regions"); len(regions) != 1 {
			t.Errorf("compiled %s lost transaction: %v", name, regions)
		}
	}
}
