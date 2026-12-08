package listeners

import (
	"app/events"
	"context"
)

func Receipt(ctx context.Context, e events.OrderPlaced) error { return nil }
