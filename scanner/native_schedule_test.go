package scanner_test

import (
	"context"
	"fmt"
	"github.com/jyoungblood/laravel-brain-go/scanner"
	"strings"
	"testing"
)

func TestNativeScheduleFrequencyComposition(t *testing.T) {
	cases := []struct {
		chain, want string
		repeat      int
	}{
		{`DailyAt("08:15")`, "15 8 * * *", 0},
		{`WeeklyOn(time.Friday,"09:30")`, "30 9 * * 5", 0},
		{`MonthlyOn(15,"17:45")`, "45 17 15 * *", 0},
		{`Weekdays().At("07:00")`, "0 7 * * 1-5", 0},
		{`At("07:00").Weekends()`, "0 7 * * 0,6", 0},
		{`TwiceDailyAt(8,16,30)`, "30 8,16 * * *", 0},
		{`Days(time.Tuesday,time.Thursday).HourlyAt(12)`, "12 * * * 2,4", 0},
		{`TwiceMonthly(1,15,"05:00")`, "0 5 1,15 * *", 0},
		{`LastDayOfMonth("20:00")`, "0 20 L * *", 0},
		{`QuarterlyOn(3,"02:10")`, "10 2 3 1,4,7,10 *", 0},
		{`YearlyOn(time.December,31,"23:59")`, "59 23 31 12 *", 0},
		{`EveryThreeHours().Weekdays()`, "0 */3 * * 1-5", 0},
		{`EveryTwoMinutes().EveryTenSeconds()`, "*/2 * * * *", 10},
		{`Cron("*/5 8-17 * * MON-FRI")`, "*/5 8-17 * * MON-FRI", 0},
	}
	for _, tc := range cases {
		t.Run(tc.chain, func(t *testing.T) {
			source := fmt.Sprintf(`package commands
import("context";"time";"go.laravel.com/schedule")
func Schedule(ctx context.Context,s *schedule.Schedule){s.Command("reports:run").%s}`, tc.chain)
			scan := scanFiles(t, map[string]string{"commands/schedule.go": source})
			nodes := findKind(scan, "schedule")
			if len(nodes) != 1 {
				t.Fatalf("schedules=%d", len(nodes))
			}
			data := nodes[0].Data
			if data["expression"] != tc.want || data["repeatSeconds"] != tc.repeat {
				t.Errorf("metadata=%#v want expression=%s repeat=%d", data, tc.want, tc.repeat)
			}
			detail := data["schedule"].(map[string]any)
			if detail["cadence"] != tc.want || detail["timezone"] != "UTC" || detail["target"] != "reports:run" {
				t.Errorf("viewer schedule=%#v", detail)
			}
		})
	}
}

func TestNativeScheduleGuardsAndComputedCadence(t *testing.T) {
	scan := scanFiles(t, map[string]string{"commands/schedule.go": `package commands
import("context";"go.laravel.com/schedule")
func allowed(context.Context)(bool,error){return true,nil}
func Schedule(ctx context.Context,s *schedule.Schedule){
 s.Command("reports:run").Daily().WithoutOverlapping().OnOneRunner().Environments("local").Between("08:00","18:00").When(allowed).Skip(allowed)
 hour:="08:00";s.Command("reports:dynamic").DailyAt(hour)
}`})
	for _, n := range findKind(scan, "schedule") {
		if n.Data["name"] == "reports:run" {
			detail := n.Data["schedule"].(map[string]any)
			modifiers := fixtureJSON(t, detail["modifiers"])
			for _, want := range []string{"WithoutOverlapping", "OnOneRunner", "Environments", "Between", "When", "Skip"} {
				if !strings.Contains(modifiers, want) {
					t.Errorf("guards %s missing %s", modifiers, want)
				}
			}
			if n.Data["conditional"] != true || n.Data["withoutOverlapping"] != true || n.Data["onOneRunner"] != true {
				t.Error(n.Data)
			}
		}
		// Local literal variables are represented conservatively by this pass;
		// the evidence must never silently use the EveryMinute default.
		if n.Data["name"] == "reports:dynamic" && n.Data["expression"] == "* * * * *" {
			t.Error("computed cadence silently defaulted to every minute")
		}
	}
}

func TestNativeSchedulesKeepDistinctRunsAndClosureCalls(t *testing.T) {
	scan := scanFiles(t, map[string]string{"commands/schedule.go": `package commands
import("context";"go.laravel.com/schedule")
func Work(context.Context)error{return nil}
func Schedule(ctx context.Context,s *schedule.Schedule){
 s.Command("reports:run").DailyAt("08:00")
 s.Command("reports:run").DailyAt("17:00")
 s.Call("inline",func(ctx context.Context)error{return Work(ctx)}).Hourly()
}
type Other struct{}
func(*Other)Call(string,func(context.Context)error){}
func Domain(s *Other){s.Call("not scheduled",Work)}
`})
	nodes := findKind(scan, "schedule")
	if len(nodes) != 3 {
		t.Fatalf("schedule count=%d", len(nodes))
	}
	seen := map[string]bool{}
	closure := ""
	for _, n := range nodes {
		if seen[n.ID] {
			t.Error("schedule IDs collide")
		}
		seen[n.ID] = true
		if n.Data["name"] == "inline" {
			for _, e := range scan.Graph.Edges {
				if e.Source == n.ID && e.Type == "schedule-to-action" {
					closure = e.Target
				}
			}
		}
	}
	if closure == "" {
		t.Fatal("scheduled closure not reachable")
	}
	fixtureEdge(t, scan, closure, "fn::example.test/app/commands.Work", "calls")
}

func TestNativeJobGroupOrderingAndPartialResolution(t *testing.T) {
	scan := scanFiles(t, map[string]string{"jobs/jobs.go": `package jobs
import("context";"go.laravel.com/queue";"go.laravel.com/db")
type First struct{};func(First)Handle(context.Context)error{return nil}
type Second struct{};func(Second)Handle(context.Context)error{return nil}
func Work(ctx context.Context,unknown any)error{
 if _,err:=queue.NewChain(First{},Second{}).Dispatch(ctx);err!=nil{return err}
 if _,err:=queue.NewChain(Second{},unknown,First{}).Dispatch(ctx);err!=nil{return err}
 return db.Transaction(ctx,func(ctx context.Context)error{_,err:=queue.NewBatch(First{},Second{}).Dispatch(ctx);return err})
}
type Domain struct{};func(Domain)Chain(...any){};func Unrelated(d Domain){d.Chain(First{})}
`})
	fixtureEdge(t, scan, "type::example.test/app/jobs.First", "type::example.test/app/jobs.Second", "job-chain")
	first := fixtureNode(t, scan, "type::example.test/app/jobs.First")
	regions := dataList(t, first, "regions")
	if len(regions) != 4 {
		t.Fatalf("expected two chains and batch, got %#v", regions)
	}
	kinds := map[string]int{}
	ids := map[string]bool{}
	positions := map[float64]bool{}
	secondRegions := dataList(t, fixtureNode(t, scan, "type::example.test/app/jobs.Second"), "regions")
	for _, r := range regions {
		kinds[r["kind"].(string)]++
		ids[r["id"].(string)] = true
		if r["kind"] == "chain" && r["position"] == nil {
			t.Error("chain position missing")
		}
		if r["kind"] == "chain" {
			positions[r["position"].(float64)] = true
			matched := false
			for _, other := range secondRegions {
				if other["id"] == r["id"] && other["kind"] == "chain" {
					matched = true
					want := float64(1)
					if r["position"] == float64(2) {
						want = 0
					}
					if other["position"] != want {
						t.Errorf("chain member order=%v, want %v", other["position"], want)
					}
				}
			}
			if !matched {
				t.Error("chain members do not share a region identity")
			}
		}
		if r["kind"] == "batch" && r["position"] != nil {
			t.Error("batch wrongly ordered")
		}
	}
	if kinds["chain"] != 2 || kinds["batch"] != 1 || kinds["transaction"] != 1 || len(ids) != 4 {
		t.Fatalf("regions=%#v", regions)
	}
	if !positions[0] || !positions[2] {
		t.Fatalf("unknown member did not retain its place: %v", positions)
	}
	if !hasDiagnostic(scan, "unresolved-dispatch") {
		t.Error("unknown group member silently dropped")
	}
	if fixtureNode(t, scan, "fn::example.test/app/jobs.Unrelated").Data["unresolvedDispatch"] == true {
		t.Error("domain Chain mistaken for queue")
	}
}

func TestNativeJobGroupsCanBeDisabledWithoutHidingUnknownDispatch(t *testing.T) {
	root := project(t, map[string]string{"jobs/jobs.go": `package jobs
import("context";"go.laravel.com/queue";"go.laravel.com/db")
type First struct{};func(First)Handle(context.Context)error{return nil}
type Second struct{};func(Second)Handle(context.Context)error{return nil}
func Work(ctx context.Context,unknown any)error{return db.Transaction(ctx,func(ctx context.Context)error{_,err:=queue.NewBatch(First{},unknown,Second{}).Dispatch(ctx);return err})}
`})
	scan, err := scanner.Scan(context.Background(), root, scanner.Options{DisableJobGroups: true})
	if err != nil {
		t.Fatal(err)
	}
	if !hasDiagnostic(scan, "unresolved-dispatch") {
		t.Error("disabled groups hid unknown member")
	}
	for _, n := range scan.Graph.Nodes {
		for _, r := range dataList(t, n, "regions") {
			if r["kind"] == "chain" || r["kind"] == "batch" {
				t.Errorf("disabled group persisted: %v", r)
			}
		}
	}
	first := fixtureNode(t, scan, "type::example.test/app/jobs.First")
	if len(dataList(t, first, "regions")) == 0 {
		t.Error("disabling groups lost transaction boundary")
	}
}

func TestNativeTransactionRegionsDoNotLeakIntoOtherRouteTabs(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/db";"go.laravel.com/routing";"go.laravel.com/web")
func Routes(r *routing.Router){r.Get("/inside",Inside);r.Get("/outside",Outside)}
func Inside(r *web.Request)*web.Response{err:=db.Transaction(r,func(ctx context.Context)error{return Work(ctx)});if err!=nil{return web.Fail(err)};return web.NoContent()}
func Outside(r *web.Request)*web.Response{if err:=Work(r);err!=nil{return web.Fail(err)};return web.NoContent()}
func Work(ctx context.Context)error{return db.Table("audit").Insert(ctx,db.Values{"ok":true})}
`})
	outside := scan.Graph.Slice(scan.Graph.Reachable([]string{"route::GET::/outside"}, -1))
	inside := scan.Graph.Slice(scan.Graph.Reachable([]string{"route::GET::/inside"}, -1))
	for _, n := range outside.Nodes {
		if len(dataList(t, n, "regions")) > 0 {
			t.Errorf("outside route inherited transaction: %#v", n)
		}
	}
	marked := false
	for _, n := range inside.Nodes {
		if n.ID == "fn::example.test/app.Work" && len(dataList(t, n, "regions")) > 0 {
			marked = true
		}
	}
	if !marked {
		t.Errorf("inside route lost transaction call scope: nodes=%s edges=%s", fixtureJSON(t, inside.Nodes), fixtureJSON(t, scan.Graph.Edges))
	}
}

func TestNativeTransactionDetectionCanBeDisabled(t *testing.T) {
	root := project(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/db")
func Work(ctx context.Context)error{return db.Transaction(ctx,func(ctx context.Context)error{return Save(ctx)})}
func Save(context.Context)error{return nil}
`})
	scan, err := scanner.Scan(context.Background(), root, scanner.Options{DisableTransactions: true})
	if err != nil {
		t.Fatal(err)
	}
	called := false
	for _, edge := range scan.Graph.Edges {
		if edge.Target == "fn::example.test/app.Save" {
			called = true
		}
		if edge.Type == "transaction" {
			t.Fatal("disabled transaction edge retained")
		}
	}
	for _, node := range scan.Graph.Nodes {
		if len(dataList(t, node, "regions")) > 0 || node.Data["transaction"] != nil {
			t.Fatalf("disabled transaction metadata retained: %#v", node)
		}
	}
	if !called {
		t.Fatal("disabling transaction detector suppressed callback call graph")
	}
}

func TestNativeScheduleCommandsResolveOptionsAndUnknowns(t *testing.T) {
	scan := scanFiles(t, map[string]string{"commands/schedule.go": `package commands
import("context";"go.laravel.com/schedule";"go.laravel.com/console")
type Report struct{};func(Report)Name()string{return "reports:run"};func(Report)Handle(context.Context,*console.Input)error{return nil}
func Schedule(ctx context.Context,s *schedule.Schedule){s.Command("reports:run --dry-run").Daily();s.Command("missing:command").Hourly()}
`})
	for _, node := range findKind(scan, "schedule") {
		links := 0
		for _, edge := range scan.Graph.Edges {
			if edge.Source == node.ID {
				if edge.Type == "schedule-to-action" {
					t.Fatal("command invented closure body")
				}
				if edge.Type == "schedule-to-command" {
					links++
				}
			}
		}
		if node.Data["name"] == "reports:run --dry-run" && links != 1 {
			t.Fatalf("defined command links=%d", links)
		}
		if node.Data["name"] == "missing:command" && links != 0 {
			t.Fatal("unknown command linked")
		}
	}
}

func TestNativeEmptyAndComputedJobGroups(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/queue")
func Empty(ctx context.Context){queue.NewBatch().Dispatch(ctx)}
func Computed(ctx context.Context,jobs []any){queue.NewBatch(jobs...).Dispatch(ctx)}
`})
	if fixtureNode(t, scan, "fn::example.test/app.Empty").Data["unresolvedDispatch"] == true {
		t.Fatal("empty group invented dispatch")
	}
	if fixtureNode(t, scan, "fn::example.test/app.Computed").Data["unresolvedDispatch"] != true {
		t.Fatal("computed collection silently lost uncertainty")
	}
	for _, node := range scan.Graph.Nodes {
		if len(dataList(t, node, "regions")) != 0 {
			t.Fatal("unreadable or empty group invented known members")
		}
	}
}

func TestNativeScheduledJobCarriesUTCSeparateFromCadence(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/schedule")
type Job struct{};func(Job)Handle(context.Context)error{return nil}
func Schedule(ctx context.Context,s *schedule.Schedule){s.Job(Job{}).DailyAt("08:30")}
`})
	nodes := findKind(scan, "schedule")
	if len(nodes) != 1 {
		t.Fatalf("schedules=%v", nodes)
	}
	metadata := nodes[0].Data["schedule"].(map[string]any)
	if metadata["cadence"] != "30 8 * * *" || metadata["timezone"] != "UTC" || metadata["type"] != "job" {
		t.Fatalf("schedule=%v", metadata)
	}
	fixtureEdge(t, scan, nodes[0].ID, "type::example.test/app.Job", "schedule-to-job")
}
