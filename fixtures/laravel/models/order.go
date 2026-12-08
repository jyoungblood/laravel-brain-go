package models

import (
	"context"
	"errors"
)

type Order struct {
	ID     int64 `json:"id"`
	UserID int64 `json:"user_id"`
	Total  int64 `json:"total"`
	User   *User `json:"user,omitzero" model:"belongs_to"`
}

// Creating is the framework's model hook; it also protects non-HTTP callers.
func (o *Order) Creating(ctx context.Context) error {
	if o.Total <= 0 {
		return errors.New("order total must be positive")
	}
	return nil
}
