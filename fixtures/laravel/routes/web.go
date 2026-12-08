package routes

import (
	"app/handlers/orders"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome).Name("welcome")
	route.Get("/orders", orders.Index).Name("orders.index")
	route.Get("/orders/{order}", orders.Show).Name("orders.show")
	route.Get("/orders/page", orders.Page).Name("orders.page")
	route.Get("/orders/count", orders.Count).Name("orders.count")
	route.Put("/orders/{order}", orders.Update).Name("orders.update")
}

func welcome(r *web.Request) *web.Response { return web.View("welcome", nil) }
