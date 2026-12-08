package listeners

import (
	"app/events"
	"app/jobs"
	"context"
	"go.laravel.com/queue"
)

func RecordTicket(ctx context.Context, opened events.TicketOpened) error {
	_, err := queue.Dispatch(ctx, jobs.RecordTicket{TicketID: opened.TicketID})
	return err
}
