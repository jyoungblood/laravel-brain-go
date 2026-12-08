package listeners

import (
	"app/models"
	"context"
	"go.laravel.com/cache"
	"go.laravel.com/model"
	"time"
)

func UserCreated(ctx context.Context, e model.Created[models.User]) error {
	return cache.Put(ctx, "users:last-created", e.Model.ID, time.Minute)
}
