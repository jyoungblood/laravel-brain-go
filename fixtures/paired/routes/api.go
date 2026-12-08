package routes

import (
	"app/handlers"
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/orders", handlers.Index)
	route.Post("/orders", handlers.Store)
}
