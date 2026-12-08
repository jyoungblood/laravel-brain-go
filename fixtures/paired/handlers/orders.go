package handlers

import (
	"app/events"
	"app/services"
	"go.laravel.com/event"
	"go.laravel.com/web"
)

func Index(r *web.Request) *web.Response {
	users, err := services.Load(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(users)
}
func Store(r *web.Request) *web.Response {
	if err := event.Dispatch(r, events.OrderPlaced{ID: 1}); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]bool{"ok": true})
}
