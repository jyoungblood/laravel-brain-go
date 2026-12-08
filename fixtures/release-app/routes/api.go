package routes

import (
	"app/handlers/tickets"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)
	route.Get("/tickets", tickets.Index).Name("tickets.index")
	route.Post("/tickets", tickets.Store).Name("tickets.store")
	route.Get("/tickets/{ticket}", tickets.Show).Name("tickets.show")
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
