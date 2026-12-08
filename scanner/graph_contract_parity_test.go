package scanner_test

import "testing"

func TestNativeGraphProviderEdgesAndRouteMorphMetadata(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com";"go.laravel.com/model";"go.laravel.com/routing";"go.laravel.com/web")
type Post struct{ID int64}
func(Post)MorphName()string{return "article"}
type Plain struct{ID int64}
type Client struct{}
func(*Client)Charge(){}
type Provider struct{Client *Client}
func(p *Provider)Register(r *laravel.Registrar)error{r.Services(p.Client);return nil}
func Options()laravel.Options{return laravel.Options{Morphs:[]any{Post{}}}}
func Index(req *web.Request)*web.Response{_,_=model.Query[Post]().Get(req.Context());_,_=model.Query[Plain]().Get(req.Context());return web.JSON(nil)}
func Web(r *routing.Router){r.Get("/posts",Index)}
func Use(ctx context.Context){laravel.ServicesOf[*Client](ctx).Charge()}`})
	fixtureEdge(t, s, "type::example.test/app.Provider", "type::example.test/app.Client", "provider-binding")
	fixtureEdge(t, s, "fn::example.test/app.Use", "fn::example.test/app.Client.Charge", "calls")
	found := false
	for _, tab := range s.Tabs {
		if tab.Node("route::GET::/posts") == nil {
			continue
		}
		found = true
		post := tab.Node("model::example.test/app.Post")
		if post == nil || post.Data["morphAlias"] != "article" {
			t.Fatalf("route morph=%#v", post)
		}
		plain := tab.Node("model::example.test/app.Plain")
		if plain == nil {
			t.Fatal("plain model absent")
		}
		if plain.Data["morphAlias"] != "plain" {
			t.Fatal("native default alias missing")
		}
	}
	if !found {
		t.Fatal("no route tab")
	}
}
