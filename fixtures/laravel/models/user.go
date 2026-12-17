package models

import "strconv"

type User struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Email    string  `json:"email"`
	Password string  `json:"-"`
	Orders   []Order `json:"orders,omitzero" model:"has_many"`
}

// Laravel Go 0.3+ requires auth.Authenticatable. This fixture does not use remember-me cookies.
func (u User) AuthIdentifier() string  { return strconv.FormatInt(u.ID, 10) }
func (u User) AuthPassword() string    { return u.Password }
func (User) AuthRememberToken() string { return "" }
