package factories

import (
	"app/models"
	"go.laravel.com/factory"
)

var Ticket = factory.New(func(fake *factory.Faker) models.Ticket {
	return models.Ticket{Title: "Printer needs paper"}
})
