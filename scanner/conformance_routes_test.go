package scanner

import (
	"context"
	brain "github.com/jyoungblood/laravel-brain-go"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func effectRoutes(t *testing.T, s *brain.Scan) map[string][]brain.Node {
	t.Helper()
	out := map[string][]brain.Node{}
	for _, n := range s.Graph.Nodes {
		if n.Type == "route" {
			uri, _ := n.Data["uri"].(string)
			out[uri] = append(out[uri], n)
		}
	}
	return out
}
func TestConformanceNativeRouteMethodSets(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("net/http";"go.laravel.com/routing";"go.laravel.com/web";"go.laravel.com/auth")
func Action(r *web.Request)*web.Response{return nil}
func Web(route *routing.Router,computed []string){route.Options("/preflight",Action);route.Match([]string{"get","HEAD"},"/head-dropped",Action);route.Match([]string{"HEAD"},"/head-only",Action);route.Any("/anything",Action);route.Match(nil,"/nil",Action);route.Match([]string{},"/empty",Action);route.Match(computed,"/dynamic",Action);route.Prefix("v2").Middleware(auth.Authenticate{}).Group(func(route *routing.Router){route.Match([]string{http.MethodOptions,"QUERY"},"/chained",Action)})}`, Options{})
	routes := effectRoutes(t, scan)
	for uri, want := range map[string][]string{"/preflight": {"OPTIONS"}, "/head-dropped": {"GET"}, "/head-only": {"HEAD"}, "/v2/chained": {"OPTIONS", "QUERY"}, "/anything": {"DELETE", "GET", "OPTIONS", "PATCH", "POST", "PUT"}, "/nil": {"DELETE", "GET", "OPTIONS", "PATCH", "POST", "PUT"}, "/empty": {"DELETE", "GET", "OPTIONS", "PATCH", "POST", "PUT"}} {
		got := []string{}
		for _, n := range routes[uri] {
			got = append(got, n.Data["method"].(string))
			if uri == "/v2/chained" && n.Data["security"].(map[string]any)["exposure"] != "authed" {
				t.Fatal("split route lost group auth")
			}
			if uri == "/anything" || uri == "/nil" || uri == "/empty" {
				if n.Data["acceptsAnyMethod"] != true {
					t.Fatal("native arbitrary-method behavior hidden")
				}
			}
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s methods=%v want=%v", uri, got, want)
		}
	}
	if len(routes["/dynamic"]) != 0 {
		t.Fatal("computed method list invented route")
	}
	if routes["/head-dropped"][0].Data["implicitHead"] != true || routes["/head-only"][0].Data["implicitHead"] != false {
		t.Fatal("HEAD distinction lost")
	}
	diagnostic := false
	for _, d := range scan.Diagnostics {
		if d["code"] == "dynamic-route-methods" {
			diagnostic = true
		}
	}
	if !diagnostic {
		t.Fatal("computed methods had no diagnostic")
	}
	for _, n := range routes["/preflight"] {
		if !scan.Graph.Reachable([]string{n.ID}, -1)["fn::app/handlers.Action"] {
			t.Fatal("OPTIONS handler disconnected")
		}
	}
}
func TestConformanceMiddlewareStackOrderAndGroupExposure(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("go.laravel.com";"go.laravel.com/auth";"go.laravel.com/config";"go.laravel.com/web";"go.laravel.com/routing")
type First struct{};func(First)Handle(r *web.Request,next web.Next)*web.Response{return next(r)}
type Last struct{};func(Last)Handle(r *web.Request,next web.Next)*web.Response{return next(r)}
func Action(r *web.Request)*web.Response{return nil}
func Web(route *routing.Router){route.Post("/protected",Action);route.Group(func(inner *routing.Router){inner.Group(func(nested *routing.Router){nested.Post("/nested",Action)})})}
func Bare(route *routing.Router){route.Group(func(inner *routing.Router){inner.Post("/public",Action)})}
func Configure(m *laravel.Middleware,cfg *config.Config){m.Web.Append(auth.Authenticate{});m.Web.Append(Last{});m.Web.Prepend(First{});m.Web.Remove(Last{})}
func App()laravel.Options{return laravel.Options{Routes:laravel.Routes{Web:Web,Bare:Bare},Middleware:Configure}}`, Options{})
	routes := effectRoutes(t, scan)
	for _, uri := range []string{"/protected", "/nested"} {
		if len(routes[uri]) != 1 {
			t.Fatalf("missing %s", uri)
		}
		n := routes[uri][0]
		got := n.Data["middleware"].([]string)
		want := []string{"web", "app/handlers.First", "go.laravel.com/auth.Authenticate"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("ordered stack %s %v", uri, got)
		}
		sec := n.Data["security"].(map[string]any)
		if sec["exposure"] != "authed" || strings.Contains(effectsJSON(t, sec), "PUBLIC_WRITE") {
			t.Fatalf("protected route %s %v", uri, sec)
		}
	}
	if len(routes["/public"]) != 1 || routes["/public"][0].Data["security"].(map[string]any)["exposure"] != "public" {
		t.Fatal("empty group should stay public")
	}
}
func TestConformanceMiddlewareAssignmentsAndConditionalRemoval(t *testing.T) {
	for _, change := range []string{`m.Web=web.Stack{auth.Authenticate{}}`, `m.Web.Append(auth.Authenticate{});if cfg.App.Debug{m.Web.Remove(auth.Authenticate{})}`, `m.Web.Append(auth.Authenticate{});switch cfg.App.Debug{case true:m.Web.Remove(auth.Authenticate{})}`} {
		scan := effectsScan(t, `package handlers
import("go.laravel.com";"go.laravel.com/auth";"go.laravel.com/config";"go.laravel.com/web";"go.laravel.com/routing")
func Action(r *web.Request)*web.Response{return nil}
func Web(route *routing.Router){route.Post("/write",Action)}
func App()laravel.Options{return laravel.Options{Routes:laravel.Routes{Web:Web},Middleware:func(m *laravel.Middleware,cfg *config.Config){`+change+`}}}`, Options{})
		n := effectRoutes(t, scan)["/write"][0]
		expected := "public"
		if strings.HasPrefix(change, "m.Web=") {
			expected = "authed"
		}
		if n.Data["security"].(map[string]any)["exposure"] != expected {
			t.Fatalf("conditional stack %s: %v", change, n.Data)
		}
	}
}
func TestConformanceMiddlewareNoConfigurationStaysEmpty(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("go.laravel.com/web";"go.laravel.com/routing")
func Action(r *web.Request)*web.Response{return nil}
func Web(route *routing.Router){route.Get("/plain",Action)}`, Options{})
	n := effectRoutes(t, scan)["/plain"][0]
	if !reflect.DeepEqual(n.Data["middleware"], []string{"web"}) || n.Data["security"].(map[string]any)["exposure"] != "public" {
		t.Fatalf("invented middleware %v", n.Data)
	}
}
func TestConformanceNativePoliciesAreExplicitAbilities(t *testing.T) {
	root := effectsProject(t, map[string]string{"models/order.go": `package models
type User struct{ID int64};type Order struct{ID int64}`,
		"policies/order.go": `package policies
import("context";"app/models";a "go.laravel.com/auth")
func View(order *models.Order)a.Ability[models.User]{return func(ctx context.Context,user *models.User)error{return nil}}
type OrderPolicy struct{}`,
		"handlers/action.go": `package handlers
import("app/models";"app/policies";a "go.laravel.com/auth";"go.laravel.com/web")
type Other struct{};func(Other)Policy(*models.Order){}
func Action(r *web.Request,order *models.Order){a.Authorize(r,policies.View(order));Other{}.Policy(order)}
func Unprotected(r *web.Request,order *models.Order){_=order}`})
	scan, err := Scan(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, edge := range scan.Graph.Edges {
		if edge.Type == "policy" {
			if edge.Source != "fn::app/handlers.Action" || edge.Target != "fn::app/policies.View" {
				t.Fatalf("invented policy relationship %v", edge)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("explicit native aliased auth.Authorize ability edge missing")
	}
	if effectsFind(t, scan, "fn::app/policies.View").Data["policy"] != true {
		t.Fatal("native ability not annotated")
	}
}
