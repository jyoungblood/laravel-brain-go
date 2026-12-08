package events

import (
	"fmt"
	"go.laravel.com/broadcast"
)

type OrderPlaced struct {
	OrderID int64 `json:"order_id"`
}

func (e OrderPlaced) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Private(fmt.Sprintf("orders.%d", e.OrderID))}
}

func (OrderPlaced) BroadcastAs() string { return "order.placed" }
