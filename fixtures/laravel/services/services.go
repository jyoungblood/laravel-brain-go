package services

import (
	"context"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct{ Orders *OrderService }

func New(env *config.Env, app *laravel.App) Services {
	return Services{Orders: &OrderService{}}
}

func From(ctx context.Context) *Services { return laravel.ServicesOf[*Services](ctx) }
