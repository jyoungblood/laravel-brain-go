package scanner_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestNativeJobOptionsReturnLiteral(t *testing.T) {
	s := scanFiles(t, map[string]string{"jobs/send.go": `package jobs
import("context";"time";"go.laravel.com/queue")
type Send struct{}
func(Send)Handle(context.Context)error{return nil}
func(Send)JobOptions()queue.Options{return queue.Options{Queue:"reports",Tries:4,Timeout:90*time.Second,Backoff:[]time.Duration{time.Second,5*time.Second},RetryFor:time.Hour,MaxErrors:2,DebounceFor:time.Minute,MaxWait:2*time.Minute,FailWhenMissingModels:true}}
func(Send)Middleware()[]queue.Middleware{return []queue.Middleware{guard}}
func guard(ctx context.Context,next func(context.Context)error)error{return next(ctx)}
`})
	node := fixtureNode(t, s, "type::example.test/app/jobs.Send")
	job := node.Data["job"].(map[string]any)
	for key, want := range map[string]any{"tries": float64(4), "timeout": float64(90), "backoff": float64(1), "maxErrors": float64(2), "retryFor": float64(3600), "debounceFor": float64(60), "maxWait": float64(120), "queue": "reports", "failWhenMissingModels": true, "afterCommit": true, "batchable": true} {
		if job[key] != want {
			t.Errorf("job.%s=%v, want %v", key, job[key], want)
		}
	}
	if got := fixtureJSON(t, job["backoffSchedule"]); got != "[1,5]" {
		t.Errorf("backoff=%s", got)
	}
	if got := fixtureJSON(t, job["middleware"]); got != `["guard"]` {
		t.Errorf("middleware=%s", got)
	}
}

func TestNativeComputedJobOptionsStayUnknown(t *testing.T) {
	s := scanFiles(t, map[string]string{"jobs/send.go": `package jobs
import("context";"go.laravel.com/queue")
type Send struct{Config queue.Options}
func(Send)Handle(context.Context)error{return nil}
func(j Send)JobOptions()queue.Options{return j.Config}
`})
	job := fixtureNode(t, s, "type::example.test/app/jobs.Send").Data["job"].(map[string]any)
	if job["tries"] != nil || job["timeout"] != nil || job["backoff"] != nil {
		t.Fatalf("invented options: %#v", job)
	}
	if !hasDiagnostic(s, "dynamic-job-options") || !strings.Contains(fixtureJSON(t, job["dynamic"]), "JobOptions") {
		t.Fatal("computed options not disclosed")
	}
}

func TestNativeJobDefaultsIgnorePHPStyleMethods(t *testing.T) {
	s := scanFiles(t, map[string]string{"jobs/send.go": `package jobs
import("context";"time")
type Send struct{}
func(Send)Handle(context.Context)error{return nil}
func(Send)Tries()int{return 999}
func(Send)Timeout()time.Duration{return 999*time.Second}
func(Send)UniqueID()string{return "not-a-native-contract"}
`})
	node := fixtureNode(t, s, "type::example.test/app/jobs.Send")
	if node.Data["job"] != nil {
		t.Fatalf("non-framework methods produced a declaration panel: %#v", node.Data["job"])
	}
	if node.Data["tries"] != float64(1) || node.Data["timeout"] != float64(60) || node.Data["unique"] != false {
		t.Fatalf("incorrect framework defaults: %#v", node.Data)
	}
}

func TestNativeBroadcastMetadataMatchesViewer(t *testing.T) {
	s := scanFiles(t, map[string]string{"events/changed.go": `package events
import "go.laravel.com/broadcast"
type Changed struct{ ID int64; secret string }
func(Changed)BroadcastOn()[]broadcast.Channel{return []broadcast.Channel{broadcast.Private("orders"),broadcast.Public("status")}}
func(Changed)BroadcastAs()string{return "order.changed"}
func(Changed)BroadcastNow()bool{return true}
func(Changed)BroadcastQueue()(string,string){return "redis","high"}
func(Changed)BroadcastWith()any{return map[string]any{"public":true}}
func(Changed)BroadcastWhen()bool{return true}
`})
	n := fixtureNode(t, s, "type::example.test/app/events.Changed")
	event := n.Data["event"].(map[string]any)
	if event["broadcast"] != true || event["orphan"] != true || event["listenerCount"] != 0 {
		t.Fatalf("event metadata=%#v", event)
	}
	if got := fixtureJSON(t, event["properties"]); got != `["ID"]` {
		t.Errorf("payload includes private fields: %s", got)
	}
	b, ok := n.Data["broadcast"].(map[string]any)
	if !ok {
		t.Fatalf("broadcast is not viewer object: %#v", n.Data["broadcast"])
	}
	for key, want := range map[string]any{"queued": false, "alias": "order.changed", "customPayload": true, "conditional": true, "queue": "high", "connection": "redis"} {
		if b[key] != want {
			t.Errorf("broadcast.%s=%v want %v", key, b[key], want)
		}
	}
	if got := fixtureJSON(t, b["channels"]); !strings.Contains(got, `"name":"orders"`) || !strings.Contains(got, `"kind":"private"`) {
		t.Error(got)
	}
}

func TestNativeComputedBroadcastIsExplicitlyUnknown(t *testing.T) {
	s := scanFiles(t, map[string]string{"events/changed.go": `package events
import "go.laravel.com/broadcast"
type Changed struct{Name string}
func(e Changed)BroadcastOn()[]broadcast.Channel{return []broadcast.Channel{broadcast.Private(e.Name)}}
`})
	n := fixtureNode(t, s, "type::example.test/app/events.Changed")
	b := n.Data["broadcast"].(map[string]any)
	channel := b["channels"].([]any)[0].(map[string]any)
	if channel["computed"] != true || channel["name"] != "{Name}" || channel["expression"] != "e.Name" {
		t.Fatalf("computed channel=%#v", channel)
	}
	for _, e := range s.Graph.Edges {
		if e.Source == n.ID && e.Type == "event-to-channel" {
			t.Error("unknown channel has invented edge")
		}
	}
}

func TestNativeModelObserversAndHooks(t *testing.T) {
	s := scanFiles(t, map[string]string{
		"models/user.go": `package models
import("context";"go.laravel.com/db")
type User struct{ID int64}
func(*User)Creating(context.Context)error{return nil}
func(*User)Updating(context.Context,db.Values)error{return nil}
func(*User)Deleting(context.Context)error{return nil}
func(User)MorphName()string{return "member"}
`,
		"listeners/audit.go": `package listeners
import("context";l "go.laravel.com";m "go.laravel.com/model";"example.test/app/models")
var All=[]l.Listener{l.Listen(Created),l.ListenAtDispatch(Updated),l.Listen(Created)}
func Created(context.Context,m.Created[models.User])error{return nil}
func Updated(context.Context,m.Updated[models.User])error{return nil}
func Unregistered(context.Context,m.Deleted[models.User])error{return nil}
`})
	model := fixtureNode(t, s, "model::example.test/app/models.User")
	if fixtureJSON(t, model.Data["hooks"]) != `["Creating","Updating","Deleting"]` {
		t.Fatalf("hooks=%v", model.Data["hooks"])
	}
	if model.Data["erd"].(map[string]any)["morphAlias"] != "member" {
		t.Error("morph alias lost")
	}
	for _, method := range []string{"Creating", "Updating", "Deleting"} {
		fixtureEdge(t, s, model.ID, "fn::example.test/app/models.User."+method, "model-hook")
	}
	created := "event::go.laravel.com/model.Created[example.test/app/models.User]"
	updated := "event::go.laravel.com/model.Updated[example.test/app/models.User]"
	fixtureEdge(t, s, model.ID, created, "model-event")
	fixtureEdge(t, s, created, "fn::example.test/app/listeners.Created", "event-to-listener")
	fixtureEdge(t, s, updated, "fn::example.test/app/listeners.Updated", "event-to-listener")
	if fixtureNode(t, s, created).Data["event"].(map[string]any)["listenerCount"] != 1 {
		t.Error("duplicate registration counted twice")
	}
	if fixtureNode(t, s, updated).Data["event"].(map[string]any)["observableBeforeCommit"] != true {
		t.Error("at-dispatch observer lost")
	}
	for _, e := range s.Graph.Edges {
		if e.Target == "fn::example.test/app/listeners.Unregistered" && e.Type == "event-to-listener" {
			t.Error("invented unregistered observer")
		}
	}
}

func TestNativeAnyAndInterfaceListenersUseSignatures(t *testing.T) {
	s := scanFiles(t, map[string]string{
		"events/events.go": `package events
type Auditable interface{Audit() string}
type Created struct{}
func(Created)Audit()string{return "ok"}
type Wrong struct{}
func(Wrong)Audit()int{return 0}
`,
		"listeners/listeners.go": `package listeners
import("context";l "go.laravel.com";"example.test/app/events")
var All=[]l.Listener{l.Listen(Audit),l.Listen(Everything)}
func Audit(context.Context,events.Auditable)error{return nil}
func Everything(context.Context,any)error{return nil}
`})
	fixtureEdge(t, s, "type::example.test/app/events.Created", "fn::example.test/app/listeners.Audit", "event-to-listener")
	fixtureEdge(t, s, "type::example.test/app/events.Created", "fn::example.test/app/listeners.Everything", "event-to-listener")
	fixtureEdge(t, s, "type::example.test/app/events.Wrong", "fn::example.test/app/listeners.Everything", "event-to-listener")
	if hasEdge(s, "type::example.test/app/events.Wrong", "fn::example.test/app/listeners.Audit", "event-to-listener") {
		t.Error("method with incompatible signature matched interface")
	}
}

func TestNativeQueuedListenerFactory(t *testing.T) {
	s := scanFiles(t, map[string]string{
		"events/created.go": `package events;type Created struct{ID int64}`,
		"jobs/receipt.go":   `package jobs;import "context";type Receipt struct{ID int64};func(Receipt)Handle(context.Context)error{return nil}`,
		"listeners/receipt.go": `package listeners
import(l "go.laravel.com";"example.test/app/events";"example.test/app/jobs")
var All=[]l.Listener{l.ListenQueued(Receipt)}
func Receipt(e events.Created)jobs.Receipt{return jobs.Receipt{ID:e.ID}}
`})
	fixtureEdge(t, s, "type::example.test/app/events.Created", "fn::example.test/app/listeners.Receipt", "event-to-listener")
	fixtureEdge(t, s, "fn::example.test/app/listeners.Receipt", "type::example.test/app/jobs.Receipt", "dispatches")
	listener := fixtureNode(t, s, "fn::example.test/app/listeners.Receipt").Data["listener"].(map[string]any)
	if listener["queued"] != true || listener["deferred"] != true {
		t.Fatalf("queued listener=%#v", listener)
	}
}

func TestNativeValidationRulesAndRequestLink(t *testing.T) {
	s := scanFiles(t, map[string]string{"handlers/orders.go": `package handlers
import("go.laravel.com/web";v "go.laravel.com/validation";r "go.laravel.com/validation/rule")
type Input struct {Title string ` + "`json:\"title\"`" + `;Total int ` + "`json:\"total\"`" + `}
func(f *Input)Rules()v.Rules{return v.For(f,r.Field(&f.Title,r.Required,r.Max(120)),r.Field(&f.Total,r.Min(1)))}
func Store(request *web.Request)*web.Response{form,err:=request.Validate[Input]();if err!=nil{return web.Fail(err)};return web.JSON(form)}
`})
	input := fixtureNode(t, s, "type::example.test/app/handlers.Input")
	if input.Type != "validation_request" {
		t.Fatalf("form kind=%s", input.Type)
	}
	rules := fixtureJSON(t, input.Data["validationRules"])
	for _, want := range []string{`"field":"title"`, `r.Required`, `r.Max(120)`, `"field":"total"`} {
		if !strings.Contains(rules, want) {
			t.Errorf("rules %s missing %s", rules, want)
		}
	}
	fixtureEdge(t, s, "fn::example.test/app/handlers.Store", input.ID, "validates")
}

func TestNativeValidationRefreshDoesNotCacheIncompleteSource(t *testing.T) {
	source := `package requests
import("go.laravel.com/validation";"go.laravel.com/validation/rule")
type Input struct{Name string}
func(f *Input)Rules()validation.Rules{return validation.For(f,rule.Field(&f.Name,rule.Required))}`
	root := project(t, map[string]string{"requests/input.go": source})
	first, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if fixtureNode(t, first, "type::example.test/app/requests.Input").Data["validationRules"] == nil {
		t.Fatal("missing initial rules")
	}
	name := filepath.Join(root, "requests/input.go")
	if err = os.WriteFile(name, []byte("package requests\nfunc ("), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = scanner.Scan(context.Background(), root, scanner.Options{}); err == nil {
		t.Fatal("incomplete write silently accepted")
	}
	if err = os.WriteFile(name, []byte(strings.ReplaceAll(source, "rule.Required", "rule.Min(5)")), 0600); err != nil {
		t.Fatal(err)
	}
	next, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	rules := fixtureJSON(t, fixtureNode(t, next, "type::example.test/app/requests.Input").Data["validationRules"])
	if !strings.Contains(rules, "rule.Min(5)") || strings.Contains(rules, "rule.Required") {
		t.Fatalf("stale rules=%s", rules)
	}
}

func TestNativeEventFactsDoNotMutateOtherKinds(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main;type Plain struct{ID int};func Main(){}`})
	for _, n := range s.Graph.Nodes {
		if n.Data["event"] != nil || n.Data["broadcast"] != nil {
			t.Errorf("non-event gained lifecycle facts: %#v", n)
		}
	}
}

func TestNativeBroadcastPropertyPatternsResolveDeclaredChannels(t *testing.T) {
	scan := scanFiles(t, map[string]string{
		"events/events.go": `package events
import("fmt";"strconv";"go.laravel.com/broadcast")
type Format struct{ID int64}
func(e Format)BroadcastOn()[]broadcast.Channel{return []broadcast.Channel{broadcast.Private(fmt.Sprintf("orders.%d",e.ID))}}
type Concat struct{ID int64}
func(e Concat)BroadcastOn()[]broadcast.Channel{return []broadcast.Channel{broadcast.Private("orders."+strconv.FormatInt(e.ID,10))}}
`,
		"routes/channels.go": `package routes
import("go.laravel.com/routing";"go.laravel.com/web")
type User struct{ID int64}
func Channels(c *routing.Channels){c.Private("orders.{order}",authorize)}
func authorize(*web.Request,*User)(bool,error){return true,nil}
`})
	for _, name := range []string{"Format", "Concat"} {
		node := fixtureNode(t, scan, "type::example.test/app/events."+name)
		b := node.Data["broadcast"].(map[string]any)
		channel := b["channels"].([]any)[0].(map[string]any)
		if channel["name"] != "orders.{ID}" || channel["computed"] != false || channel["declared"] != true {
			t.Errorf("%s channel=%#v", name, channel)
		}
		fixtureEdge(t, scan, node.ID, "channel::orders.{order}", "event-to-channel")
	}
}

func TestNativeEventCascadeAndListenerOnlyEvents(t *testing.T) {
	scan := scanFiles(t, map[string]string{
		"events/events.go": `package events;type First struct{ID int64};type Next struct{};type Orphan struct{}`,
		"listeners/listeners.go": `package listeners
import("context";l "go.laravel.com";"go.laravel.com/event";"example.test/app/events")
var All=[]l.Listener{l.Listen(First),l.Listen(Next)}
func First(ctx context.Context,e events.First)error{return event.Dispatch(ctx,events.Next{})}
func Next(context.Context,events.Next)error{return nil}
`})
	fixtureEdge(t, scan, "type::example.test/app/events.First", "fn::example.test/app/listeners.First", "event-to-listener")
	fixtureEdge(t, scan, "fn::example.test/app/listeners.First", "type::example.test/app/events.Next", "dispatches")
	fixtureEdge(t, scan, "type::example.test/app/events.Next", "fn::example.test/app/listeners.Next", "event-to-listener")
	for _, name := range []string{"First", "Next"} {
		event := fixtureNode(t, scan, "type::example.test/app/events."+name).Data["event"].(map[string]any)
		if event["listenerCount"] != 1 || event["orphan"] != false {
			t.Errorf("%s facts=%#v", name, event)
		}
	}
	if fixtureNode(t, scan, "type::example.test/app/events.Orphan").Data["event"].(map[string]any)["orphan"] != true {
		t.Error("unknown event not orphan")
	}
}

func TestNativeDurationUnitsAndAliasedTimeImport(t *testing.T) {
	scan := scanFiles(t, map[string]string{"jobs/job.go": `package jobs
import("context";clock "time";"go.laravel.com/queue")
type Job struct{}
func(Job)Handle(context.Context)error{return nil}
func(Job)JobOptions()queue.Options{return queue.Options{Timeout:30,Backoff:[]clock.Duration{500*clock.Millisecond}}}
`})
	job := fixtureNode(t, scan, "type::example.test/app/jobs.Job").Data["job"].(map[string]any)
	if job["timeout"] != float64(30)/1e9 || job["backoff"] != float64(.5) {
		t.Fatalf("Go duration units incorrect: %#v", job)
	}
}

func TestNativeBroadcastNeverMatchesPlaceholdersToLiterals(t *testing.T) {
	scan := scanFiles(t, map[string]string{
		"events/events.go": `package events
import("fmt";"go.laravel.com/broadcast")
type Literal struct{}
func(Literal)BroadcastOn()[]broadcast.Channel{return []broadcast.Channel{broadcast.Private("orders.summary")}}
type Placeholder struct{Team string}
func(e Placeholder)BroadcastOn()[]broadcast.Channel{return []broadcast.Channel{broadcast.Private(fmt.Sprintf("%s.updates",e.Team))}}
type Computed struct{Scope string;Ref string}
func(e Computed)BroadcastOn()[]broadcast.Channel{return []broadcast.Channel{broadcast.Private(fmt.Sprintf("%s.%s",e.Scope,e.Ref))}}
`,
		"routes/channels.go": `package routes
import("go.laravel.com/routing";"go.laravel.com/web")
type User struct{ID int64}
func Channels(c *routing.Channels){c.Private("orders.{order}",authorize);c.Private("orders.updates",authorize);c.Private("{tenant}.{stream}",authorize)}
func authorize(*web.Request,*User)(bool,error){return true,nil}
`})
	for _, name := range []string{"Literal", "Placeholder", "Computed"} {
		id := "type::example.test/app/events." + name
		for _, edge := range scan.Graph.Edges {
			if edge.Source == id && edge.Type == "event-to-channel" {
				t.Errorf("%s matched unrelated channel %s", name, edge.Target)
			}
		}
	}
	computed := fixtureNode(t, scan, "type::example.test/app/events.Computed").Data["broadcast"].(map[string]any)["channels"].([]any)[0].(map[string]any)
	if computed["name"] != "{Scope}.{Ref}" || computed["computed"] != true || computed["declared"] != false {
		t.Fatal(computed)
	}
}

func TestNativeEventsAndChannelTabsRespectLifecycleBoundaries(t *testing.T) {
	scan := scanFiles(t, map[string]string{
		"events/events.go": `package events
import "go.laravel.com/broadcast"
type Changed struct{}
func(Changed)BroadcastOn()[]broadcast.Channel{return []broadcast.Channel{broadcast.Private("orders")}}
`,
		"listeners/listeners.go": `package listeners
import("context";l "go.laravel.com";"example.test/app/events")
var All=[]l.Listener{l.Listen(Observe)}
func Observe(context.Context,events.Changed)error{return nil}
`,
		"routes/routes.go": `package routes
import("go.laravel.com/routing";"go.laravel.com/web";"go.laravel.com/event";"example.test/app/events")
type User struct{ID int64}
func Web(r *routing.Router){r.Get("/dispatch",Dispatch)}
func Dispatch(r *web.Request)*web.Response{if err:=event.Dispatch(r,events.Changed{});err!=nil{return web.Fail(err)};return web.NoContent()}
func Channels(c *routing.Channels){c.Private("orders",authorize)}
func authorize(*web.Request,*User)(bool,error){return true,nil}
`})
	channelFound, routeFound := false, false
	for _, tab := range scan.Tabs {
		ids := map[string]bool{}
		for _, node := range tab.Nodes {
			ids[node.ID] = true
		}
		if ids["channel::orders"] && ids["fn::example.test/app/routes.authorize"] && !ids["fn::example.test/app/routes.Dispatch"] && len(tab.Nodes) < len(scan.Graph.Nodes) {
			channelFound = true
			if !ids["type::example.test/app/events.Changed"] {
				t.Error("channel tab omitted broadcasting event")
			}
			if ids["fn::example.test/app/listeners.Observe"] {
				t.Error("channel tab dragged event listener subtree")
			}
		}
		if ids["route::GET::/dispatch"] && len(tab.Nodes) < len(scan.Graph.Nodes) {
			routeFound = true
			if !ids["type::example.test/app/events.Changed"] || !ids["fn::example.test/app/listeners.Observe"] {
				t.Error("route tab lost listener lifecycle")
			}
		}
	}
	if !channelFound || !routeFound {
		t.Errorf("missing isolated tabs channel=%v route=%v", channelFound, routeFound)
	}
	events, ok := scan.Tabs["events--choreography"]
	if !ok {
		t.Fatal("events tab missing")
	}
	found := 0
	for _, node := range events.Nodes {
		if node.ID == "type::example.test/app/events.Changed" {
			found++
		}
	}
	if found != 1 {
		t.Errorf("event duplicated in choreography: %d", found)
	}
}

func TestNativeJobDiscoveryUsesFrameworkContractsOutsideJobFolders(t *testing.T) {
	s := scanFiles(t, map[string]string{"actions/send.go": `package actions
import("context";l "go.laravel.com";"go.laravel.com/queue")
type Sent struct{};func(Sent)Handle(context.Context)error{return nil}
type Registered struct{};func(Registered)Handle(context.Context)error{return nil}
var registered=[]any{Registered{}}
func Options()l.Options{return l.Options{Jobs:registered}}
func Work(ctx context.Context)error{return queue.Dispatch(ctx,Sent{})}
`})
	for _, name := range []string{"Sent", "Registered"} {
		if fixtureNode(t, s, "type::example.test/app/actions."+name).Type != "job" {
			t.Errorf("%s not identified as native job", name)
		}
	}
}

func TestNativePrivateInterfaceMethodsKeepPackageIdentity(t *testing.T) {
	s := scanFiles(t, map[string]string{
		"contracts/events.go": `package contracts;type Sealed interface{private()};type Local struct{};func(Local)private(){}`,
		"events/event.go":     `package events;type Foreign struct{};func(Foreign)private(){}`,
		"listeners/listen.go": `package listeners
import("context";l "go.laravel.com";"example.test/app/contracts")
var All=[]l.Listener{l.Listen(Audit)}
func Audit(context.Context,contracts.Sealed)error{return nil}
`})
	if hasEdge(s, "type::example.test/app/events.Foreign", "fn::example.test/app/listeners.Audit", "event-to-listener") {
		t.Fatal("same spelling in another package satisfied a sealed interface")
	}
}

func TestNativeJobMiddlewareNamesAndPlainJob(t *testing.T) {
	scan := scanFiles(t, map[string]string{"jobs/job.go": `package jobs
import("context";"go.laravel.com/queue")
type Plain struct{};func(Plain)Handle(context.Context)error{return nil}
type Guarded struct{};func(Guarded)Handle(context.Context)error{return nil}
func(Guarded)Middleware()[]queue.Middleware{return []queue.Middleware{Guard("configured").WithLimit(5),RateLimited}}
`})
	if fixtureNode(t, scan, "type::example.test/app/jobs.Plain").Data["job"] != nil {
		t.Fatal("empty job declaration produced a panel")
	}
	job := fixtureNode(t, scan, "type::example.test/app/jobs.Guarded").Data["job"].(map[string]any)
	if fixtureJSON(t, job["middleware"]) != `["Guard","RateLimited"]` {
		t.Fatalf("middleware=%v", job["middleware"])
	}
}

func TestNativeEventDiscoveryDoesNotInventEventsOrListeners(t *testing.T) {
	none := scanFiles(t, map[string]string{"main.go": `package main;type Domain struct{};func Work(){_ = Domain{}}`})
	if _, ok := none.Tabs["events--choreography"]; ok {
		t.Fatal("event tab invented for application without events")
	}
	scan := scanFiles(t, map[string]string{
		"events/events.go": `package events;type Changed struct{};type Another struct{}`,
		"listeners/listeners.go": `package listeners
import("context";l "go.laravel.com";ev "example.test/app/events")
var All=[]l.Listener{l.Listen(Observe),l.Listen(Observe)}
func Observe(context.Context,ev.Changed)error{_ = Unknown{};return nil}
func Unregistered(context.Context,ev.Another)error{return nil}
type Unknown struct{}
`})
	changed := fixtureNode(t, scan, "type::example.test/app/events.Changed")
	if changed.Data["event"].(map[string]any)["listenerCount"] != 1 {
		t.Fatal("duplicate registration counted twice")
	}
	if changed.Data["fqcn"] == nil || changed.Data["file"] != "events/events.go" {
		t.Fatal("event facts overwrote source metadata")
	}
	unknown := fixtureNode(t, scan, "type::example.test/app/listeners.Unknown")
	if unknown.Type == "event" {
		t.Fatal("construction without dispatch invented event")
	}
	if unknown.Data["broadcast"] != nil || changed.Data["broadcast"] != nil {
		t.Fatal("nonbroadcast events gained broadcast declarations")
	}
	for _, edge := range scan.Graph.Edges {
		if edge.Type == "event-to-listener" && edge.Target == "fn::example.test/app/listeners.Unregistered" {
			t.Fatal("unregistered listener connected")
		}
	}
}

func TestNativePresenceAndPublicBroadcastPatterns(t *testing.T) {
	scan := scanFiles(t, map[string]string{
		"events/event.go": `package events
import("go.laravel.com/broadcast")
type Presence struct{};func(Presence)BroadcastOn()[]broadcast.Channel{return []broadcast.Channel{broadcast.Presence("rooms"),broadcast.Public("status")}}
`,
		"routes/routes.go": `package routes
import("go.laravel.com/routing";"go.laravel.com/web")
type User struct{}
func Channels(c *routing.Channels){c.Presence("rooms",authorize);c.Private("status",authorize)}
func authorize(*web.Request,*User)(bool,error){return true,nil}
`})
	for _, channel := range []string{"rooms", "status"} {
		fixtureEdge(t, scan, "type::example.test/app/events.Presence", "channel::"+channel, "event-to-channel")
	}
	b := fixtureNode(t, scan, "type::example.test/app/events.Presence").Data["broadcast"].(map[string]any)
	if b["queued"] != true {
		t.Fatalf("default broadcast must be queued: %#v", b)
	}
}

func TestNativeComputedValidationRulesDifferFromAbsentRules(t *testing.T) {
	scan := scanFiles(t, map[string]string{"requests/requests.go": `package requests
import "go.laravel.com/validation"
type Computed struct{Config validation.Rules}
func(r Computed)Rules()validation.Rules{return r.Config}
type Absent struct{}
type Empty struct{}
func(r *Empty)Rules()validation.Rules{return validation.For(r)}
`})
	computed := fixtureNode(t, scan, "type::example.test/app/requests.Computed")
	absent := fixtureNode(t, scan, "type::example.test/app/requests.Absent")
	empty := fixtureNode(t, scan, "type::example.test/app/requests.Empty")
	if computed.Data["validationRulesKnown"] != false || computed.Data["validationRules"] != nil || !hasDiagnostic(scan, "dynamic-validation-rules") {
		t.Fatal("computed rules were not explicitly unknown")
	}
	if absent.Data["validationRulesKnown"] != nil {
		t.Fatal("type without Rules claimed a rule contract")
	}
	if empty.Data["validationRulesKnown"] != true || fixtureJSON(t, empty.Data["validationRules"]) != "[]" {
		t.Fatal("readable empty rules confused with computed rules")
	}
}
