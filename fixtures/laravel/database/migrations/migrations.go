package migrations

import (
	"context"
	"go.laravel.com/db"
	"go.laravel.com/schema"
)

var All = []db.Migration{
	{Name: "0001_create_users", Run: createUsers},
	{Name: "0002_create_orders", Run: createOrders},
	{Name: "0003_create_receipts", Run: createReceipts},
}

func createUsers(ctx context.Context) error {
	return schema.Create(ctx, "users", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("email").Unique()
		table.String("password")
	})
}

func createOrders(ctx context.Context) error {
	return schema.Create(ctx, "orders", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained()
		table.Integer("total")
		table.Index("user_id")
	})
}

func createReceipts(ctx context.Context) error {
	return schema.Create(ctx, "receipts", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("order_id").Constrained()
	})
}
