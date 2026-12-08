package services

import (
	"app/jobs"
	"context"
	"go.laravel.com/queue"
)

func DispatchReceiptChain(ctx context.Context, orderID int64) error {
	_, err := queue.NewChain(jobs.SendReceipt{OrderID: orderID}, jobs.ArchiveOrder{OrderID: orderID}).Dispatch(ctx)
	return err
}

func DispatchReceiptBatch(ctx context.Context, orderID int64) error {
	_, err := queue.NewBatch(jobs.SendReceipt{OrderID: orderID}, jobs.ArchiveOrder{OrderID: orderID}).Name("receipts").Dispatch(ctx)
	return err
}
