package services

import (
	"app/models"
	"context"
	"go.laravel.com/cache"
	"go.laravel.com/model"
)

func Load(ctx context.Context) ([]models.User, error) {
	_, _, _ = cache.Get[int](ctx, "orders:count")
	for i := 0; i < 2; i++ {
		_, _ = model.Query[models.User]().Count(ctx)
	}
	return model.Query[models.User]().Get(ctx)
}
