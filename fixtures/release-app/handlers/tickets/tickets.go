package tickets

import (
	"app/actions"
	"app/models"
	"go.laravel.com/auth"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type NewTicket struct {
	UserID int64  `json:"user_id"`
	Title  string `json:"title"`
}

func (input *NewTicket) Rules() validation.Rules {
	return validation.For(input,
		rule.Field(&input.UserID, rule.Required, rule.Min(1)),
		rule.Field(&input.Title, rule.Required, rule.Max(100)),
	)
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[NewTicket]()
	if err != nil {
		return web.Fail(err)
	}
	ticket, err := actions.OpenTicket(r, input.UserID, input.Title)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(ticket).WithStatus(201)
}

func Index(r *web.Request) *web.Response {
	tickets, err := model.Query[models.Ticket]().With("user").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(tickets)
}

func Show(r *web.Request) *web.Response {
	ticket, err := model.FromRoute[models.Ticket](r, "ticket")
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(ticket)
}

func Update(r *web.Request) *web.Response {
	ticket, err := model.FromRoute[models.Ticket](r, "ticket")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.UpdateTicket(&ticket)); err != nil {
		return web.Fail(err)
	}
	ticket.Title = "Resolved"
	if err := model.Save(r, &ticket); err != nil {
		return web.Fail(err)
	}
	return web.JSON(ticket)
}
