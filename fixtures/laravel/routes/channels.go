package routes

import (
	"app/models"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func Channels(channel *routing.Channels) { channel.Private("orders.{order}", orderChannel) }

func orderChannel(r *web.Request, user *models.User) (bool, error) {
	order, err := model.FromRoute[models.Order](r, "order")
	if err != nil {
		return false, err
	}
	return order.UserID == user.ID, nil
}
