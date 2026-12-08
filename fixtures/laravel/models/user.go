package models

type User struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Email    string  `json:"email"`
	Password string  `json:"-"`
	Orders   []Order `json:"orders,omitzero" model:"has_many"`
}
