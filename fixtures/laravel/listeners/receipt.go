package listeners

import (
	"app/events"
	"app/jobs"
	"context"
	laravel "go.laravel.com"
	"go.laravel.com/queue"
)

var All = []laravel.Listener{laravel.Listen(QueueReceipt), laravel.Listen(UserCreated)}

func QueueReceipt(ctx context.Context, e events.OrderPlaced) error {
	_, err := queue.Dispatch(ctx, jobs.SendReceipt{OrderID: e.OrderID})
	return err
}
