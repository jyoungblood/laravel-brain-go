package jobs

import (
	"context"
	"go.laravel.com/db"
)

type RecordTicket struct{ TicketID int64 }

func (job RecordTicket) Handle(ctx context.Context) error {
	return db.Table("ticket_audits").Insert(ctx, db.Values{"ticket_id": job.TicketID, "action": "opened"})
}
