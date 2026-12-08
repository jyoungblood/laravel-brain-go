package commands

import (
	"app/services"
	"context"
	"go.laravel.com/console"
)

type OrderCount struct{}

func (*OrderCount) Name() string        { return "orders:count" }
func (*OrderCount) Description() string { return "Count the orders" }
func (*OrderCount) Run(ctx context.Context, console *console.Console) error {
	count, err := services.From(ctx).Orders.Count(ctx)
	if err != nil {
		return err
	}
	console.Infof("Orders: %d", count)
	return nil
}
