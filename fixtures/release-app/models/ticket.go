package models

import (
	"context"
	"go.laravel.com/auth"
)

type Ticket struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Title  string `json:"title"`
	User   *User  `json:"user,omitzero" model:"belongs_to"`
}

func UpdateTicket(ticket *Ticket) auth.Ability[User] {
	return func(ctx context.Context, user *User) error {
		return auth.Allow(user.ID == ticket.UserID)
	}
}
