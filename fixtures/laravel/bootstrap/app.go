package bootstrap

import (
	"app/commands"
	"app/database/migrations"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
)

// Options is shared by the real application and its integration tests.
func Options() laravel.Options {
	return laravel.Options{
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.User]{}, inertia.Middleware{})
		},
		Drivers:    []db.Driver{sqlite.Driver},
		Routes:     laravel.Routes{Web: routes.Web, API: routes.API, Channels: routes.Channels, Health: "/up"},
		Views:      resources.Views,
		Migrations: migrations.All,
		Services:   laravel.BuildServices(services.New),
		Listeners:  listeners.All,
		Jobs:       []any{jobs.SendReceipt{}, jobs.ArchiveOrder{}},
		Commands:   []laravel.Command{&commands.OrderCount{}},
		Schedule:   commands.Schedule,
	}
}
