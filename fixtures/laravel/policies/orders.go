package policies

import (
	"app/models"
	"context"
	"go.laravel.com/auth"
)

func UpdateOrder(order *models.Order) auth.Ability[models.User] {
	return func(_ context.Context, user *models.User) error { return auth.Allow(user.ID == order.UserID) }
}
