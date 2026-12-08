package actions

import (
	"app/events"
	"app/models"
	"context"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
)

func OpenTicket(ctx context.Context, userID int64, title string) (models.Ticket, error) {
	ticket := models.Ticket{UserID: userID, Title: title}
	err := db.Transaction(ctx, func(tx context.Context) error {
		if err := model.Create(tx, &ticket); err != nil {
			return err
		}
		return event.Dispatch(tx, events.TicketOpened{TicketID: ticket.ID})
	})
	return ticket, err
}
