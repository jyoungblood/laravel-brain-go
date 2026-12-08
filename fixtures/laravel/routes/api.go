package routes

import (
	"app/handlers/orders"
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Post("/orders", orders.Store).Name("api.orders.store")
}
