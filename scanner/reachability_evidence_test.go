package scanner_test

import (
	"reflect"
	"strings"
	"testing"
)

func TestNativeReachabilityDiscoversReferenceCaveats(t *testing.T) {
	scan := scanFiles(t, map[string]string{"app.go": `package app
import("go.laravel.com";"go.laravel.com/routing";"go.laravel.com/web")
type Client struct{}
type Unreferenced struct{}
type Provider struct{}
func(*Provider)Register(r *laravel.Registrar)error{r.Services(&Client{});return nil}
type Handler interface{Serve(*web.Request)*web.Response}
type Controller struct{}
func(Controller)Serve(*web.Request)*web.Response{return web.JSON(nil)}
func Routes(r *routing.Router){controller:=Controller{};r.Get("/",controller.Serve)}
`})
	tab := scan.Tabs["reachability--inventory"]
	found := map[string]bool{}
	for _, node := range tab.Nodes {
		if node.Type != "unreached_class" {
			continue
		}
		name, _ := node.Data["fqcn"].(string)
		if name == "example.test/app.Controller" {
			t.Fatal("a reached method left its owning type unreached")
		}
		for _, test := range []struct {
			name  string
			refs  []string
			blind bool
		}{
			{"example.test/app.Client", []string{"container-binding"}, false},
			{"example.test/app.Unreferenced", []string{}, false},
			{"example.test/app.Handler", []string{"inherited-by-reached-class"}, true},
		} {
			if name != test.name {
				continue
			}
			found[name] = true
			if !reflect.DeepEqual(node.Data["unfollowableReferences"], test.refs) || node.Data["tracerBlind"] != test.blind {
				t.Fatalf("reference evidence %s=%v", name, node.Data)
			}
			note, _ := node.Data["note"].(string)
			if !strings.Contains(note, "not about whether the code runs") || strings.Contains(note, "dead") {
				t.Fatalf("unsafe caveat %q", note)
			}
		}
	}
	if len(found) != 3 {
		t.Fatalf("reference findings missing %v", found)
	}
}
