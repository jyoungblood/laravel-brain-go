package jobs

import (
	"context"
	"go.laravel.com/db"
	"go.laravel.com/queue"
	"time"
)

type SendReceipt struct{ OrderID int64 }

func (j SendReceipt) Handle(ctx context.Context) error {
	return db.Table("receipts").Insert(ctx, db.Values{"order_id": j.OrderID})
}

func (SendReceipt) JobOptions() queue.Options {
	return queue.Options{Queue: "receipts", Tries: 3, Timeout: 30 * time.Second, Backoff: []time.Duration{time.Second, 5 * time.Second}}
}
