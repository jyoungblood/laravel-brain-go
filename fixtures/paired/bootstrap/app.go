package bootstrap

import (
	"app/listeners"
	"app/routes"
	laravel "go.laravel.com"
)

func Options() laravel.Options {
	return laravel.Options{Routes: laravel.Routes{API: routes.API}, Listeners: []laravel.Listener{laravel.Listen(listeners.Receipt)}}
}
