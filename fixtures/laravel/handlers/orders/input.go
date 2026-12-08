package orders

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

type StoreOrder struct {
	UserID int64 `json:"user_id"`
	Total  int64 `json:"total"`
}

func (f *StoreOrder) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.UserID, rule.Required, rule.Min(1)),
		rule.Field(&f.Total, rule.Required, rule.Min(1)),
	)
}
