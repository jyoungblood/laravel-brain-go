package orders

import (
	"app/models"
	"app/policies"
	"app/services"
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Index(r *web.Request) *web.Response {
	orders, err := model.Query[models.Order]().With("user").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(orders)
}

func Show(r *web.Request) *web.Response {
	order, err := model.FromRoute[models.Order](r, "order")
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(order)
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[StoreOrder]()
	if err != nil {
		return web.Fail(err)
	}
	order, err := services.From(r).Orders.Place(r, input.UserID, input.Total)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(order).WithStatus(201)
}

func Update(r *web.Request) *web.Response {
	order, err := model.FromRoute[models.Order](r, "order")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, policies.UpdateOrder(&order)); err != nil {
		return web.Fail(err)
	}
	return web.JSON(order)
}

func Page(r *web.Request) *web.Response {
	orders, err := model.Query[models.Order]().Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Orders/Index", inertia.Props{"orders": orders})
}

func Count(r *web.Request) *web.Response {
	count, err := services.From(r).Orders.Count(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]int{"count": count})
}
