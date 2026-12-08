package jobs

import (
	"context"
	"go.laravel.com/cache"
	"time"
)

type ArchiveOrder struct{ OrderID int64 }

func (j ArchiveOrder) Handle(ctx context.Context) error {
	return cache.Put(ctx, "orders:last-archived", j.OrderID, time.Hour)
}
