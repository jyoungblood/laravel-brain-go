package commands

import (
	"app/models"
	"context"
	"fmt"
	"go.laravel.com/console"
	"go.laravel.com/model"
)

type TicketCount struct{}

func (*TicketCount) Name() string        { return "tickets:count" }
func (*TicketCount) Description() string { return "Count support tickets" }
func (*TicketCount) Run(ctx context.Context, output *console.Console) error {
	count, err := model.Query[models.Ticket]().Count(ctx)
	if err != nil {
		return err
	}
	output.Line(fmt.Sprintf("Tickets: %d", count))
	return nil
}
