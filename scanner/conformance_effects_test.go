package scanner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func effectsScan(t *testing.T, body string, opts Options) *brain.Scan {
	t.Helper()
	root := effectsProject(t, map[string]string{"handlers/test.go": body})
	s, err := Scan(context.Background(), root, opts)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func effectNode(t *testing.T, scan *brain.Scan, name string) brain.Node {
	t.Helper()
	return effectsFind(t, scan, "fn::app/handlers."+name)
}
func TestConformanceHTTPVerbsLiteralSendAndDefaults(t *testing.T) {
	for _, method := range []string{"Get", "Post", "Put", "Patch", "Delete", "Head", "GetJSON[int]"} {
		t.Run(method, func(t *testing.T) {
			scan := effectsScan(t, `package handlers
import("context";h "go.laravel.com/httpclient")
func Run(ctx context.Context){h.`+method+`(ctx,"https://api.example.test/orders")}`, Options{})
			calls := effectsRows(t, effectNode(t, scan, "Run"), "httpCalls")
			if len(calls) != 1 {
				t.Fatalf("%v", calls)
			}
			c := calls[0]
			if c["url"] != "https://api.example.test/orders" || c["host"] != "api.example.test" || c["urlSource"] != "literal" || c["client"] != "laravel" || c["timeout"] != nil || c["retryTimes"] != nil || c["retrySleep"] != nil {
				t.Fatalf("%v", c)
			}
		})
	}
	scan := effectsScan(t, `package handlers
import("context";h "go.laravel.com/httpclient")
func Run(ctx context.Context){h.Send(ctx,"PUT","https://api.example.test/order")}`, Options{})
	c := effectsRows(t, effectNode(t, scan, "Run"), "httpCalls")[0]
	if c["method"] != "PUT" || c["url"] != "https://api.example.test/order" {
		t.Fatalf("send %v", c)
	}
}
func TestConformanceHTTPBuilderPrecedenceAndBaseURL(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";"time";h "go.laravel.com/httpclient")
func Run(ctx context.Context){client:=h.Token("token").AcceptJSON().Retry(3,250*time.Millisecond).Timeout(5*time.Second).BaseURL("https://api.example.test/v2?base=1");client.Timeout(9*time.Second).Post(ctx,"/orders?next=2")}`, Options{})
	calls := effectsRows(t, effectNode(t, scan, "Run"), "httpCalls")
	if len(calls) != 1 {
		t.Fatalf("%v", calls)
	}
	c := calls[0]
	if c["url"] != "https://api.example.test/v2/orders?base=1&next=2" || c["timeout"] != float64(9) || c["retryTimes"] != float64(3) || c["retrySleep"] != float64(250) {
		t.Fatalf("builder %v", c)
	}
}
func TestConformanceHTTPConstructedConfigAndDynamic(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";"fmt";"os";h "go.laravel.com/httpclient";"go.laravel.com/config")
func Run(ctx context.Context,id,endpoint string,env *config.Env){h.Get(ctx,"https://api.example.test/orders/"+id);h.Get(ctx,fmt.Sprintf("https://api.example.test/orders/%s",id));h.Get(ctx,endpoint);h.BaseURL(os.Getenv("SERVICE_URL")).Get(ctx,"/orders");h.BaseURL(env.String("ANOTHER_URL","")).Get(ctx,"/users")}`, Options{})
	calls := effectsRows(t, effectNode(t, scan, "Run"), "httpCalls")
	if len(calls) != 4 {
		t.Fatalf("constructed equivalent should deduplicate; got %v", calls)
	}
	by := map[string]map[string]any{}
	for _, c := range calls {
		by[c["urlSource"].(string)+c["configKey"].(string)] = c
	}
	constructed := by["constructed"]
	if constructed["url"] != "https://api.example.test/orders/…" || constructed["host"] != "api.example.test" {
		t.Fatalf("constructed %v", constructed)
	}
	dynamic := by["dynamic"]
	if dynamic["url"] != "" || dynamic["host"] != "" {
		t.Fatalf("dynamic %v", dynamic)
	}
	if by["configSERVICE_URL"]["url"] != "/orders" || by["configANOTHER_URL"]["url"] != "/users" {
		t.Fatalf("config %v", calls)
	}
}
func TestConformanceHTTPSourceOnlyNegativeAndFlowLocations(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";h "go.laravel.com/httpclient")
type Local struct{}
func(Local)Get(context.Context,string){}
func Run(ctx context.Context){h.Token("not-request");Local{}.Get(ctx,"not-http");for i:=0;i<1;i++{h.Get(ctx,"https://loop.test")};if response,err:=h.Get(ctx,"https://condition.test");err==nil{_ = response};defer h.Get(ctx,"https://defer.test");callback(func(){h.Get(ctx,"https://closure.test")})}
func callback(fn func()){fn()}
func Returned(ctx context.Context)(*h.Response,error){return h.Get(ctx,"https://return.test")}
func Unrelated(){}`, Options{})
	calls := effectsRows(t, effectNode(t, scan, "Run"), "httpCalls")
	if len(calls) != 3 {
		t.Fatalf("expected loop/condition/defer, got %v", calls)
	}
	closureCalls := 0
	for _, n := range scan.Graph.Nodes {
		for _, c := range effectsRows(t, n, "httpCalls") {
			if c["host"] == "closure.test" {
				closureCalls++
			}
		}
	}
	if closureCalls != 1 {
		t.Fatalf("closure counted %d times", closureCalls)
	}
	if len(effectsRows(t, effectNode(t, scan, "Returned"), "httpCalls")) != 1 {
		t.Fatal("return call missing")
	}
	if _, ok := effectNode(t, scan, "Unrelated").Data["httpCalls"]; ok {
		t.Fatal("empty HTTP metadata present")
	}
}
func TestConformanceHTTPNetClientAndRequests(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("net/http";"time";"context")
func Run(ctx context.Context){client:=&http.Client{Timeout:4*time.Second};client.Get("https://net.test");req,_:=http.NewRequestWithContext(ctx,"POST","https://request.test",nil);client.Do(req)}
func Other(){}`, Options{})
	calls := effectsRows(t, effectNode(t, scan, "Run"), "httpCalls")
	if len(calls) != 2 {
		t.Fatalf("%v", calls)
	}
	for _, c := range calls {
		if c["client"] != "stream" || c["timeout"] != float64(4) {
			t.Fatalf("client %v", c)
		}
	}
	if calls[1]["method"] != "POST" || calls[1]["url"] != "https://request.test" {
		t.Fatalf("request %v", calls[1])
	}
	if _, ok := effectNode(t, scan, "Other").Data["httpCalls"]; ok {
		t.Fatal("client leaked across functions")
	}
}
func TestConformanceHTTPTypedFactoriesCrossPackageAndOverrides(t *testing.T) {
	root := effectsProject(t, map[string]string{"clients/client.go": `package clients
import("time";h "go.laravel.com/httpclient")
func API()*h.Client {request:=h.BaseURL("https://factory.test/v2").Timeout(5*time.Second).Retry(2,100*time.Millisecond);return request}
func Nested()*h.Client{return API().Timeout(7*time.Second)}
type Other struct{}
func(Other)API()string{return "not-client"}`, "handlers/test.go": `package handlers
import("context";"time";"app/clients")
func Run(ctx context.Context){clients.API().Get(ctx,"/orders");clients.Nested().Timeout(9*time.Second).Delete(ctx,"/users")}`})
	scan, err := Scan(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	calls := effectsRows(t, effectNode(t, scan, "Run"), "httpCalls")
	if len(calls) != 2 {
		t.Fatalf("%v", calls)
	}
	if calls[0]["url"] != "https://factory.test/v2/orders" || calls[0]["timeout"] != float64(5) || calls[0]["retryTimes"] != float64(2) {
		t.Fatalf("factory %v", calls[0])
	}
	if calls[1]["url"] != "https://factory.test/v2/users" || calls[1]["timeout"] != float64(9) {
		t.Fatalf("nested %v", calls[1])
	}
}
func TestConformanceHTTPFactoryUnknownAmbiguousAndInterfaces(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";h "go.laravel.com/httpclient")
type Factory interface{ API()*h.Client }
type Local struct{}
func(Local)API()string{return "not-client"}
func Unknown()*h.Client{return nil}
func Ambiguous(flag bool)*h.Client{if flag{return h.BaseURL("https://a.test")};return h.BaseURL("https://b.test")}
func Run(ctx context.Context,f Factory){Unknown().Get(ctx,"/unknown");Ambiguous(true).Get(ctx,"/ambiguous");f.API().Get(ctx,"/interface");Local{}.API()}`, Options{})
	calls := effectsRows(t, effectNode(t, scan, "Run"), "httpCalls")
	if len(calls) != 3 {
		t.Fatalf("%v", calls)
	}
	for _, c := range calls {
		if c["host"] != "" || c["timeout"] != nil {
			t.Fatalf("guessed config %v", c)
		}
	}
}
func TestConformanceHTTPWrapperParameter(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";"time";h "go.laravel.com/httpclient")
func Wrapped(client *h.Client)*h.Client{return client.Timeout(4*time.Second)}
func Run(ctx context.Context){Wrapped(h.BaseURL("https://wrapped.test")).Get(ctx,"/orders")}`, Options{})
	calls := effectsRows(t, effectNode(t, scan, "Run"), "httpCalls")
	if len(calls) != 1 || calls[0]["url"] != "https://wrapped.test/orders" || calls[0]["timeout"] != float64(4) {
		t.Fatalf("wrapper %v", calls)
	}
}

func TestConformanceCacheKindsKeysTTLAndStores(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";"time";c "go.laravel.com/cache")
func Run(ctx context.Context,id,key,store string){c.Get[int](ctx,"literal");c.Put(ctx,"write",1,5*time.Minute);c.Pull[int](ctx,"pull");c.Forget(ctx,"user:"+id+":profile");c.Forget(ctx,key);c.Flush(ctx);c.Lock("lock",30*time.Second);c.Use("redis").Remember[int](ctx,"memo",time.Hour,func(context.Context)(int,error){return 1,nil});c.Use(store).Forget(ctx,"unknown-store");c.CompareAndSwap(ctx,"compare",1,2,2*time.Second);c.IncrementOrAdd(ctx,"increment",1,3*time.Second);c.Touch(ctx,"touch",4*time.Second)}`, Options{})
	ops := effectsRows(t, effectNode(t, scan, "Run"), "cacheOps")
	by := map[string]map[string]any{}
	for _, op := range ops {
		by[op["method"].(string)+op["key"].(string)] = op
	}
	for name, kind := range map[string]string{"Getliteral": "read", "Putwrite": "write", "Pullpull": "invalidate", "Forgetuser:{id}:profile": "invalidate", "Forget": "invalidate", "Flush": "invalidate", "Locklock": "lock", "Remembermemo": "read"} {
		if by[name]["kind"] != kind {
			t.Fatalf("%s: %v all=%v", name, by[name], ops)
		}
	}
	for name, ttl := range map[string]float64{"Putwrite": 300, "Locklock": 30, "Remembermemo": 3600, "CompareAndSwapcompare": 2, "IncrementOrAddincrement": 3, "Touchtouch": 4} {
		if by[name]["ttl"] != ttl {
			t.Fatalf("ttl %s: %v", name, by[name])
		}
	}
	if by["Remembermemo"]["store"] != "redis" || by["Forgetunknown-store"]["store"] != "" || by["Flush"]["keyKind"] != "none" || by["Forget"]["keyKind"] != "computed" {
		t.Fatalf("metadata %v", ops)
	}
}
func TestConformanceCacheOwnershipDeduplicationRoundTrip(t *testing.T) {
	root := effectsProject(t, map[string]string{"services/cache.go": `package services
import("context";"go.laravel.com/cache")
func Clear(ctx context.Context){cache.Forget(ctx,"same");if true{cache.Forget(ctx,"same")}}`, "handlers/test.go": `package handlers
import("context";"app/services")
func Run(ctx context.Context){services.Clear(ctx)}
func Unrelated(){}`})
	scan, err := Scan(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	service := effectsFind(t, scan, "fn::app/services.Clear")
	ops := effectsRows(t, service, "cacheOps")
	if len(ops) != 1 {
		t.Fatalf("dedupe %v", ops)
	}
	if _, ok := effectNode(t, scan, "Run").Data["cacheOps"]; ok {
		t.Fatal("service operations attributed to caller")
	}
	data, _ := json.Marshal(scan)
	var decoded brain.Scan
	if err = json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(effectsRows(t, effectsFind(t, &decoded, service.ID), "cacheOps")) != 1 {
		t.Fatal("round trip lost cache")
	}
}
func TestConformanceCacheNegativeUnknownTTLAndCallable(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";"time";"go.laravel.com/cache")
type Local struct{}
func(Local)Get(context.Context,string){}
func Run(ctx context.Context,ttl time.Duration){Local{}.Get(ctx,"not-cache");read:=cache.Get[int];_ = read;cache.Put(ctx,"unknown",1,ttl)}
func NoCache(){}`, Options{})
	ops := effectsRows(t, effectNode(t, scan, "Run"), "cacheOps")
	if len(ops) != 1 || ops[0]["ttl"] != nil {
		t.Fatalf("negative %v", ops)
	}
	if _, ok := effectNode(t, scan, "NoCache").Data["cacheOps"]; ok {
		t.Fatal("empty cache metadata present")
	}
}
func TestConformanceEffectsDisableBeforeDetectionPreservesFlow(t *testing.T) {
	body := `package handlers
import("context";"go.laravel.com/cache";h "go.laravel.com/httpclient")
func Run(ctx context.Context){cache.Get[int](ctx,"users");h.Get(ctx,"https://example.test")}`
	enabled := effectsScan(t, body, Options{})
	disabled := effectsScan(t, body, Options{DisableCacheOperations: true, DisableHTTPCalls: true})
	n := effectNode(t, enabled, "Run")
	if len(effectsRows(t, n, "cacheOps")) != 1 || len(effectsRows(t, n, "httpCalls")) != 1 {
		t.Fatal("default effects missing")
	}
	for _, node := range disabled.Graph.Nodes {
		if _, ok := node.Data["cacheOps"]; ok {
			t.Fatal("disabled cache emitted")
		}
		if _, ok := node.Data["httpCalls"]; ok {
			t.Fatal("disabled HTTP emitted")
		}
	}
	flow := effectsJSON(t, effectNode(t, disabled, "Run").Data["flowSteps"])
	if strings.Contains(flow, `"cache"`) || strings.Contains(flow, `"http"`) || !strings.Contains(flow, "cache.Get") {
		t.Fatalf("disabled flow %s", flow)
	}
}

func effectsProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files["go.mod"] = "module app\n\ngo 1.27\n"
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
func effectsFind(t *testing.T, s *brain.Scan, id string) brain.Node {
	t.Helper()
	for _, n := range s.Graph.Nodes {
		if n.ID == id {
			return n
		}
	}
	t.Fatalf("missing node %s", id)
	return brain.Node{}
}
func effectsRows(t *testing.T, n brain.Node, key string) []map[string]any {
	t.Helper()
	b, err := json.Marshal(n.Data[key])
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err = json.Unmarshal(b, &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}
func effectsJSON(t *testing.T, value any) string {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestConformanceNativeRouteExposureAndInheritance(t *testing.T) {
	body := `package handlers
import("go.laravel.com/routing";"go.laravel.com/web";"go.laravel.com/auth";"go.laravel.com/middleware")
type Custom struct{auth.Authenticate}
type Nested struct{Custom}
type Guest struct{auth.RedirectIfAuthenticated}
type Override struct{auth.Authenticate}
func(Override)Handle(r *web.Request,next web.Next)*web.Response{return next(r)}
type AuthenticateButNot struct{}
func(AuthenticateButNot)Handle(r *web.Request,next web.Next)*web.Response{return next(r)}
type CycleA struct{*CycleB};type CycleB struct{*CycleA}
type Alias = auth.Authenticate
func Action(r *web.Request)*web.Response{return nil}
func Web(route *routing.Router){route.Get("/public",Action);route.Middleware(auth.Authenticate{}).Get("/authed",Action);route.Middleware(auth.RequireVerifiedEmail{}).Get("/verified",Action);route.Middleware(Custom{}).Get("/custom",Action);route.Middleware(Nested{}).Group(func(route *routing.Router){route.Post("/nested",Action)});route.Middleware(Guest{}).Get("/guest",Action);route.Middleware(Override{}).Get("/override",Action);route.Middleware(AuthenticateButNot{}).Get("/same-prefix",Action);route.Middleware(CycleA{}).Get("/cycle",Action);route.Middleware(middleware.ValidateSignature{}).Post("/signed",Action);route.Middleware(Alias{}).Get("/alias",Action)}`
	scan := effectsScan(t, body, Options{})
	expected := map[string]string{"/public": "public", "/authed": "authed", "/verified": "authed", "/custom": "authed", "/nested": "authed", "/guest": "guest", "/override": "public", "/same-prefix": "public", "/cycle": "public", "/signed": "authed", "/alias": "authed"}
	for _, n := range scan.Graph.Nodes {
		if n.Type != "route" {
			continue
		}
		uri, _ := n.Data["uri"].(string)
		sec := n.Data["security"].(map[string]any)
		if sec["exposure"] != expected[uri] {
			t.Fatalf("%s: %v want %s", uri, sec, expected[uri])
		}
		if expected[uri] == "authed" && strings.Contains(effectsJSON(t, sec["issues"]), "PUBLIC_WRITE") {
			t.Fatalf("protected write flagged %s", uri)
		}
	}
}
func TestConformanceTrustedRoutesAndCustomMiddlewarePatterns(t *testing.T) {
	body := `package handlers
import("go.laravel.com/routing";"go.laravel.com/web")
type CustomGuard struct{}
func(CustomGuard)Handle(r *web.Request,next web.Next)*web.Response{return next(r)}
func Action(r *web.Request)*web.Response{return nil}
func Web(route *routing.Router){route.Post("/webhooks/stripe",Action).Name("webhooks.stripe");route.Post("/callbacks/order",Action).Name("callback");route.Post("/untrusted",Action);route.Middleware(CustomGuard{}).Post("/custom",Action)}`
	opts := Options{ExtraAuthMiddleware: []string{"app/handlers.Custom*"}, TrustedRouteNames: []string{"webhooks.*"}, TrustedRouteURIs: []string{"/callbacks/*"}}
	scan := effectsScan(t, body, opts)
	for _, n := range scan.Graph.Nodes {
		if n.Type != "route" {
			continue
		}
		uri := n.Data["uri"].(string)
		issues := effectsJSON(t, n.Data["security"])
		if (uri == "/untrusted") != strings.Contains(issues, "PUBLIC_WRITE") {
			t.Fatalf("%s: %s", uri, issues)
		}
		if uri == "/custom" && n.Data["security"].(map[string]any)["exposure"] != "authed" {
			t.Fatal("custom policy not recognized")
		}
	}
	ordinary := effectsScan(t, body, Options{})
	for _, n := range ordinary.Graph.Nodes {
		if n.Type == "route" && n.Data["uri"] == "/custom" && n.Data["security"].(map[string]any)["exposure"] != "public" {
			t.Fatal("custom guard guessed without configured pattern")
		}
	}
}
func TestConformanceThrottleMiddlewareHandlerAndValidation(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("go.laravel.com/routing";"go.laravel.com/web";"go.laravel.com/middleware";"go.laravel.com/rate";"go.laravel.com/validation")
type Login struct{Email string}
func(f *Login)Rules()validation.Rules{return validation.For(f)}
func(f *Login)Authorize(r *web.Request)error{_,err:=rate.Attempt(r,"form",rate.PerMinute(5));return err}
func Action(r *web.Request)*web.Response{return nil}
func Limited(r *web.Request)*web.Response{_,err:=rate.Attempt(r,"login",rate.PerMinute(5));if err!=nil{return web.Fail(err)};return nil}
func Form(r *web.Request)*web.Response{_,err:=r.Validate[Login]();if err!=nil{return web.Fail(err)};return nil}
func Web(route *routing.Router){route.Post("/login",Action);route.Middleware(middleware.ThrottlePerMinute(5)).Post("/login-throttled",Action);route.Post("/login-handler",Limited);route.Post("/login-form",Form)}`, Options{})
	for _, n := range scan.Graph.Nodes {
		if n.Type != "route" {
			continue
		}
		missing := strings.Contains(effectsJSON(t, n.Data["security"]), "MISSING_THROTTLE")
		if (n.Data["uri"] == "/login") != missing {
			t.Fatalf("%s: %s", n.Data["uri"], effectsJSON(t, n.Data["security"]))
		}
	}
}
func TestConformanceUnvalidatedInputTypeDiscrimination(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("go.laravel.com/web";"go.laravel.com/model";"context")
type Collection struct{}
func(Collection)All()[]string{return nil}
type Input struct{Email string}
func Unsafe(r *web.Request){_,_ = r.Bind[Input]()}
func Validated(r *web.Request){_,_ = r.Validate[Input]()}
func Safe(ctx context.Context){Collection{}.All();model.Query[Input]().Get(ctx)}`, Options{})
	if !strings.Contains(effectsJSON(t, effectNode(t, scan, "Unsafe").Data["security"]), "UNVALIDATED_INPUT") {
		t.Fatal("unvalidated binding not recorded")
	}
	for _, name := range []string{"Validated", "Safe"} {
		if strings.Contains(effectsJSON(t, effectNode(t, scan, name).Data["security"]), "UNVALIDATED_INPUT") {
			t.Fatalf("false input finding %s", name)
		}
	}
}
func TestConformanceEffectsSecurityUsesBoundInputs(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("go.laravel.com/web";"go.laravel.com/db";h "go.laravel.com/httpclient")
func Unsafe(r *web.Request){value:=r.Query("value");db.Table("users").WhereRaw("email = '"+value+"'").Get(r);h.Get(r,value)}
func Safe(r *web.Request){db.Table("users").WhereRaw("email = ?",r.Query("email")).Get(r);h.Get(r,"https://fixed.test")}`, Options{})
	unsafe := effectsJSON(t, effectNode(t, scan, "Unsafe").Data["security"])
	safe := effectsJSON(t, effectNode(t, scan, "Safe").Data["security"])
	if !strings.Contains(unsafe, "sql-injection") || !strings.Contains(unsafe, "ssrf") || strings.Contains(safe, "sql-injection") || strings.Contains(safe, "ssrf") {
		t.Fatalf("unsafe=%s safe=%s", unsafe, safe)
	}
}

func TestConformanceHTTPAsyncPropertiesAndMethodBoundaries(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";"time";h "go.laravel.com/httpclient";"net/http")
type Service struct{Client *h.Client}
func(s *Service)Run(ctx context.Context){s.Client=h.BaseURL("https://field.test").Timeout(2*time.Second);s.Client.Post(ctx,"/orders");go http.Get("https://async.test");go func(){http.Get("https://closure-async.test")}()}
func(s *Service)Other(ctx context.Context){s.Client.Get(ctx,"/unknown")}`, Options{})
	n := effectsFind(t, scan, "fn::app/handlers.Service.Run")
	calls := effectsRows(t, n, "httpCalls")
	if len(calls) != 2 {
		t.Fatalf("%v", calls)
	}
	if calls[0]["url"] != "https://field.test/orders" || calls[0]["timeout"] != float64(2) || calls[1]["async"] != true {
		t.Fatalf("property/async %v", calls)
	}
	other := effectsRows(t, effectsFind(t, scan, "fn::app/handlers.Service.Other"), "httpCalls")
	if len(other) != 1 || other[0]["host"] != "" || other[0]["timeout"] != nil {
		t.Fatalf("cross-method config leaked %v", other)
	}
	for _, node := range scan.Graph.Nodes {
		for _, call := range effectsRows(t, node, "httpCalls") {
			if call["host"] == "closure-async.test" && call["async"] != true {
				t.Fatal("goroutine closure not async")
			}
		}
	}
}
func TestConformanceHTTPWrapperVariableAndInstance(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";"time";h "go.laravel.com/httpclient")
type Retry struct{}
func(Retry)Wrap(client *h.Client)*h.Client{return client.Timeout(3*time.Second)}
func Run(ctx context.Context){client:=h.BaseURL("https://source.test");Retry{}.Wrap(client).Get(ctx,"/orders")}`, Options{})
	calls := effectsRows(t, effectNode(t, scan, "Run"), "httpCalls")
	if len(calls) != 1 || calls[0]["url"] != "https://source.test/orders" || calls[0]["timeout"] != float64(3) {
		t.Fatalf("wrapper variable %v", calls)
	}
}
func TestConformanceCacheBulkAndRemainingMethods(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";"time";c "go.laravel.com/cache")
const Key="constant"
func Run(ctx context.Context){c.PutMany(ctx,map[string]any{"theme":"dark","locale":"en"},2*time.Minute);c.Many[string](ctx,"a","b");c.Add(ctx,Key,1,time.Second);c.Increment(ctx,"count",1);c.RestoreLock("lock","owner");c.ForceReleaseLock(ctx,"lock");c.Has(ctx,"exists")}`, Options{})
	ops := effectsRows(t, effectNode(t, scan, "Run"), "cacheOps")
	if len(ops) != 7 {
		t.Fatalf("%v", ops)
	}
	if ops[0]["key"] != "theme, locale" || ops[0]["ttl"] != float64(120) || ops[0]["kind"] != "write" {
		t.Fatalf("bulk %v", ops[0])
	}
	if ops[2]["key"] != "constant" || ops[4]["kind"] != "lock" || ops[5]["kind"] != "lock" || ops[6]["kind"] != "read" {
		t.Fatalf("remaining %v", ops)
	}
}

func TestConformanceCacheFormattedKeyEquivalent(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";"fmt";"go.laravel.com/cache")
func Run(ctx context.Context,id string){cache.Forget(ctx,"user:"+id+":profile");cache.Forget(ctx,fmt.Sprintf("user:%s:profile",id))}`, Options{})
	ops := effectsRows(t, effectNode(t, scan, "Run"), "cacheOps")
	if len(ops) != 1 || ops[0]["key"] != "user:{id}:profile" {
		t.Fatalf("formatted/concat signature %v", ops)
	}
}
func TestConformanceHTTPQualifiedNegativeAndEmptyProject(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";h "go.laravel.com/httpclient")
type Client struct{}
func(Client)Get(context.Context,string){}
func(Client)API()Client{return Client{}}
func Wrapped(c Client)Client{return c}
func Actual()*h.Client{return h.BaseURL("https://actual.test")}
func Run(ctx context.Context){Client{}.API().Get(ctx,"https://not-http.test");Wrapped(Client{}).Get(ctx,"https://not-wrapper.test")}`, Options{})
	for _, node := range scan.Graph.Nodes {
		if len(effectsRows(t, node, "httpCalls")) != 0 {
			t.Fatalf("unrelated qualified symbol reported HTTP: %s", node.ID)
		}
	}
	root := effectsProject(t, map[string]string{})
	empty, err := Scan(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range empty.Graph.Nodes {
		if len(effectsRows(t, node, "httpCalls")) != 0 {
			t.Fatal("empty module has HTTP calls")
		}
	}
}

func TestConformanceHTTPConditionalPoliciesStayUnknown(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";h "go.laravel.com/httpclient";"net/http";"net/url")
func Conditional(flag bool)*h.Client{client:=h.BaseURL("https://before.test");if flag{client=h.BaseURL("https://after.test")};return client}
func Switched(flag bool)*h.Client{switch flag {case true:return h.BaseURL("https://branch.test")};return h.BaseURL("https://fallback.test")}
type Service struct{Client *h.Client}
func(s *Service)Run(ctx context.Context,flag bool){s.Client=h.BaseURL("https://before.test");if flag{s.Client=h.BaseURL("https://after.test")};s.Client.Get(ctx,"/field");Conditional(flag).Get(ctx,"/factory");Switched(flag).Get(ctx,"/switch");req,_:=http.NewRequest("GET","https://old.test",nil);req.URL=&url.URL{};req.Method="POST";http.DefaultClient.Do(req)}`, Options{})
	calls := effectsRows(t, effectsFind(t, scan, "fn::app/handlers.Service.Run"), "httpCalls")
	if len(calls) != 4 {
		t.Fatalf("%v", calls)
	}
	for _, call := range calls {
		if call["host"] != "" {
			t.Fatalf("conditional/mutated configuration guessed: %v", call)
		}
	}
	if calls[3]["method"] != "" {
		t.Fatalf("mutated request method guessed: %v", calls[3])
	}
}

func TestConformanceCacheAllNativeStateMethods(t *testing.T) {
	cases := []struct{ call, kind, method string }{
		{`c.Get[int](ctx,"key")`, "read", "Get"}, {`c.Has(ctx,"key")`, "read", "Has"}, {`c.Remember[int](ctx,"key",time.Minute,func(context.Context)(int,error){return 1,nil})`, "read", "Remember"}, {`c.Remember[int](ctx,"key",0,func(context.Context)(int,error){return 1,nil})`, "read", "Remember"},
		{`c.Put(ctx,"key",1,time.Minute)`, "write", "Put"}, {`c.Add(ctx,"key",1,time.Minute)`, "write", "Add"}, {`c.Put(ctx,"key",1,0)`, "write", "Put"}, {`c.Increment(ctx,"key",1)`, "write", "Increment"}, {`c.Increment(ctx,"key",-1)`, "write", "Increment"},
		{`c.Forget(ctx,"key")`, "invalidate", "Forget"}, {`c.Flush(ctx)`, "invalidate", "Flush"}, {`c.Pull[int](ctx,"key")`, "invalidate", "Pull"}, {`c.Lock("key",time.Second)`, "lock", "Lock"},
	}
	for _, item := range cases {
		t.Run(item.call, func(t *testing.T) {
			scan := effectsScan(t, `package handlers
import("context";"time";c "go.laravel.com/cache")
func Run(ctx context.Context){`+item.call+`}`, Options{})
			rows := effectsRows(t, effectNode(t, scan, "Run"), "cacheOps")
			if len(rows) != 1 || rows[0]["kind"] != item.kind || rows[0]["method"] != item.method {
				t.Fatalf("%v", rows)
			}
		})
	}
}
func TestConformanceCacheUnrelatedShapesStayAbsent(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";c "go.laravel.com/cache")
type Repository struct{}
func(Repository)Get(context.Context,string){}
func(Repository)Tags(...string)Repository{return Repository{}}
func(Repository)Forget(context.Context,string){}
func cacheControl(string){}
func Run(ctx context.Context,repo Repository){repo.Get(ctx,"users");repo.Forget(ctx,"users");repo.Tags("users").Forget(ctx,"users");cacheControl("no-store");c.Use("memory");c.Memo();read:=c.Get[int];_=read}`, Options{})
	for _, n := range scan.Graph.Nodes {
		if len(effectsRows(t, n, "cacheOps")) != 0 {
			t.Fatalf("unrelated/cache-builder-only call emitted operation on %s", n.ID)
		}
	}
}
func TestConformanceHTTPQualifiedInstanceFactoryAndRouteReachability(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("time";h "go.laravel.com/httpclient";"go.laravel.com/web";"go.laravel.com/routing")
type API struct{}
func(API)Client()*h.Client{return h.BaseURL("https://service.test").Timeout(time.Second)}
func Action(r *web.Request)*web.Response{API{}.Client().Get(r,"/orders");API{}.Client().Get(r,"/orders");return nil}
func Web(route *routing.Router){route.Get("/orders",Action)}`, Options{})
	var route brain.Node
	for _, n := range scan.Graph.Nodes {
		if n.Type == "route" {
			route = n
		}
	}
	if route.ID == "" {
		t.Fatal("route missing")
	}
	reachable := scan.Graph.Reachable([]string{route.ID}, -1)
	action := effectNode(t, scan, "Action")
	if !reachable[action.ID] {
		t.Fatal("request owner not reachable from route")
	}
	rows := effectsRows(t, action, "httpCalls")
	if len(rows) != 1 || rows[0]["host"] != "service.test" || rows[0]["timeout"] != float64(1) {
		t.Fatalf("route-owned deduped calls %v", rows)
	}
}
