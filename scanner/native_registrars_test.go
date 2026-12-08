package scanner_test

import (
	"context"
	"github.com/jyoungblood/laravel-brain-go/scanner"
	"testing"
)

func TestNativeConfiguredChannelRegistrarsPreserveBuiltins(t *testing.T) {
	root := project(t, map[string]string{"routes/channels.go": `package routes
import("go.laravel.com/routing";"go.laravel.com/web";tenant "example.test/tenant/channels")
type User struct{ID int64}
func Channels(c *routing.Channels){c.Private("orders.{order}",authorize);tenant.Register("tenant.orders.{order}",authorize);other.Register("unconfigured",authorize)}
func authorize(*web.Request,*User)(bool,error){return true,nil}
`})
	plain, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(findKind(plain, "channel")) != 1 {
		t.Fatal("unconfigured wrapper treated as channel registration")
	}
	configured, err := scanner.Scan(context.Background(), root, scanner.Options{ChannelRegistrars: []string{"example.test/tenant/channels.Register"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(findKind(configured, "channel")) != 2 {
		t.Fatalf("configured channels=%v", findKind(configured, "channel"))
	}
	for _, name := range []string{"orders.{order}", "tenant.orders.{order}"} {
		fixtureEdge(t, configured, "channel::"+name, "fn::example.test/app/routes.authorize", "channel-to-action")
	}
}

func TestNativeConfiguredDispatchHelpersPreserveUncertainty(t *testing.T) {
	root := project(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/queue";helper "example.test/tools/queue")
type Known struct{};func(Known)Handle(context.Context)error{return nil}
func KnownOnly(ctx context.Context){queue.Dispatch(ctx,Known{});queue.DispatchSync(ctx,Known{})}
func NativeUnknown(ctx context.Context,job any){queue.Dispatch(ctx,job);queue.Dispatch(ctx,Known{})}
func Custom(ctx context.Context,job any){helper.WithRetries(ctx,Known{});helper.WithRetries(ctx,job)}
type Domain struct{};func(Domain)Dispatch(...any){}
func Unrelated(ctx context.Context){Domain{}.Dispatch("event-name");queue.Dispatch()}
`})
	plain, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if fixtureNode(t, plain, "fn::example.test/app.Custom").Data["unresolvedDispatch"] == true || hasEdge(plain, "fn::example.test/app.Custom", "type::example.test/app.Known", "dispatches") {
		t.Fatal("unconfigured helper interpreted as dispatch")
	}
	configured, err := scanner.Scan(context.Background(), root, scanner.Options{DispatchHelpers: []string{"example.test/tools/queue.WithRetries"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"NativeUnknown", "Custom"} {
		node := fixtureNode(t, configured, "fn::example.test/app."+name)
		if node.Data["unresolvedDispatch"] != true {
			t.Errorf("%s unknown dispatch missing", name)
		}
		fixtureEdge(t, configured, node.ID, "type::example.test/app.Known", "dispatches")
	}
	for _, name := range []string{"KnownOnly", "Unrelated"} {
		if fixtureNode(t, configured, "fn::example.test/app."+name).Data["unresolvedDispatch"] == true {
			t.Errorf("%s falsely unresolved", name)
		}
	}
	fixtureEdge(t, configured, "fn::example.test/app.KnownOnly", "type::example.test/app.Known", "dispatches")
	for _, edge := range configured.Graph.Edges {
		if edge.Target == "" || edge.Type == "unresolved-dispatch" {
			t.Fatal("uncertainty emitted as a real dependency")
		}
	}
}

func TestNativeCommandDeclarationsUseNameDescriptionAndRun(t *testing.T) {
	scan := scanFiles(t, map[string]string{"tools/command.go": `package tools
import("context";l "go.laravel.com";"go.laravel.com/console";"go.laravel.com/schedule")
type SyncOrders struct{Signature string}
func(SyncOrders)Name()string{return "shop:sync-orders"}
func(SyncOrders)Description()string{return "Pull orders from the storefront"}
func(SyncOrders)Run(context.Context,*console.Console)error{return nil}
var commands=[]l.Command{SyncOrders{Signature:"not-the-framework-contract"}}
func Options()l.Options{return l.Options{Commands:commands}}
type Reconcile struct{};func(Reconcile)Handle(context.Context)error{return nil}
func Schedule(ctx context.Context,s *schedule.Schedule){s.Command("shop:sync-orders --since=today").DailyAt("05:30").WithoutOverlapping();s.Job(Reconcile{}).Hourly()}
`})
	command := fixtureNode(t, scan, "type::example.test/app/tools.SyncOrders")
	if command.Type != "command" || command.Data["signature"] != "shop:sync-orders" || command.Data["description"] != "Pull orders from the storefront" {
		t.Fatalf("command=%v", command)
	}
	fixtureEdge(t, scan, command.ID, "fn::example.test/app/tools.SyncOrders.Run", "command-to-action")
	tasks := findKind(scan, "schedule")
	if len(tasks) != 2 {
		t.Fatal("schedule outside conventional directory lost")
	}
	for _, task := range tasks {
		metadata := task.Data["schedule"].(map[string]any)
		if metadata["type"] == "command" {
			fixtureEdge(t, scan, task.ID, command.ID, "schedule-to-command")
			if metadata["cadence"] != "30 5 * * *" || fixtureJSON(t, metadata["modifiers"]) != `["WithoutOverlapping"]` {
				t.Fatalf("cadence lost time/guard: %v", metadata)
			}
		} else {
			fixtureEdge(t, scan, task.ID, "type::example.test/app/tools.Reconcile", "schedule-to-job")
			if metadata["target"] != "example.test/app/tools.Reconcile" || metadata["cadence"] != "0 * * * *" || fixtureJSON(t, metadata["modifiers"]) != "[]" {
				t.Fatalf("scheduled job=%v", metadata)
			}
		}
	}
}

func TestNativeQueueDeferralAndEventTiming(t *testing.T) {
	scan := scanFiles(t, map[string]string{
		"events/events.go": `package events
type Orphan struct{};func(Orphan)AtDispatch()bool{return true}
type Deferred struct{};type Immediate struct{};type Mixed struct{};type Forced struct{};func(Forced)AtDispatch()bool{return true}
`,
		"listeners/listeners.go": `package listeners
import("context";l "go.laravel.com";"example.test/app/events")
type Job struct{};func(Job)Handle(context.Context)error{return nil}
var All=[]l.Listener{l.Listen(After),l.ListenQueued(Queued),l.ListenAtDispatch(Now),l.ListenQueued(MixedQueued),l.ListenAtDispatch(MixedNow),l.Listen(Forced)}
func After(context.Context,events.Deferred)error{return nil}
func Queued(events.Deferred)Job{return Job{}}
func Now(context.Context,events.Immediate)error{return nil}
func MixedQueued(events.Mixed)Job{return Job{}}
func MixedNow(context.Context,events.Mixed)error{return nil}
func Forced(context.Context,events.Forced)error{return nil}
`})
	for name, want := range map[string]bool{"Orphan": false, "Deferred": false, "Immediate": true, "Mixed": true, "Forced": true} {
		event := fixtureNode(t, scan, "type::example.test/app/events."+name).Data["event"].(map[string]any)
		if event["observableBeforeCommit"] != want {
			t.Errorf("%s observable=%v want %v", name, event["observableBeforeCommit"], want)
		}
	}
	queued := fixtureNode(t, scan, "fn::example.test/app/listeners.Queued").Data["listener"].(map[string]any)
	if queued["queued"] != true || queued["deferred"] != true {
		t.Fatalf("queue bypassed commit: %v", queued)
	}
	sync := fixtureNode(t, scan, "fn::example.test/app/listeners.Now").Data["listener"].(map[string]any)
	if sync["queued"] != false || sync["deferred"] != false {
		t.Fatalf("immediate listener timing=%v", sync)
	}
}

func TestNativeDispatchVerbsResolveEveryJob(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package main
import("context";q "go.laravel.com/queue")
type Async struct{};func(Async)Handle(context.Context)error{return nil}
type Sync struct{};func(Sync)Handle(context.Context)error{return nil}
type Chain struct{};func(Chain)Handle(context.Context)error{return nil}
type Batch struct{};func(Batch)Handle(context.Context)error{return nil}
func Work(ctx context.Context){q.Dispatch(ctx,Async{});q.From(ctx).DispatchSync(ctx,Sync{});q.NewChain(Chain{}).Dispatch(ctx);q.NewBatch(Batch{}).Dispatch(ctx)}
`})
	for _, name := range []string{"Async", "Sync", "Chain", "Batch"} {
		fixtureEdge(t, scan, "fn::example.test/app.Work", "type::example.test/app."+name, "dispatches")
	}
	if fixtureNode(t, scan, "fn::example.test/app.Work").Data["unresolvedDispatch"] == true {
		t.Fatal("all known dispatches unexpectedly unresolved")
	}
}

func TestNativeComputedEventTimingDoesNotInventCommitPromises(t *testing.T) {
	scan := scanFiles(t, map[string]string{
		"events/events.go": `package events;type Changed struct{Immediate bool};func(e Changed)AtDispatch()bool{return e.Immediate}`,
		"listeners/listeners.go": `package listeners
import("context";l "go.laravel.com";"example.test/app/events")
var All=[]l.Listener{l.Listen(Observe)}
func Observe(context.Context,events.Changed)error{return nil}
`})
	event := fixtureNode(t, scan, "type::example.test/app/events.Changed").Data["event"].(map[string]any)
	if event["deferred"] != nil || event["observableBeforeCommit"] != nil || !hasDiagnostic(scan, "dynamic-event-deferral") {
		t.Fatalf("invented event timing: %v", event)
	}
}

func TestNativeSamePackageJobDispatchResolvesAcrossFiles(t *testing.T) {
	scan := scanFiles(t, map[string]string{
		"jobs/sync.go":   `package jobs;import "context";type SyncJob struct{};func(SyncJob)Handle(context.Context)error{return nil}`,
		"jobs/kicker.go": `package jobs;import("context";"go.laravel.com/queue");func Kick(ctx context.Context){queue.Dispatch(ctx,SyncJob{})}`,
	})
	fixtureEdge(t, scan, "fn::example.test/app/jobs.Kick", "type::example.test/app/jobs.SyncJob", "dispatches")
	if fixtureNode(t, scan, "fn::example.test/app/jobs.Kick").Data["unresolvedDispatch"] == true {
		t.Fatal("same-package sibling treated as unresolved")
	}
}
