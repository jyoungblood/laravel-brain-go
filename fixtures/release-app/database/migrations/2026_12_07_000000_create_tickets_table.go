package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createTicketsTable(ctx context.Context) error {
	if err := schema.Create(ctx, "tickets", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained()
		table.String("title")
		table.Index("user_id")
	}); err != nil {
		return err
	}
	return schema.Create(ctx, "ticket_audits", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("ticket_id").Constrained()
		table.String("action")
		table.Index("ticket_id")
	})
}
