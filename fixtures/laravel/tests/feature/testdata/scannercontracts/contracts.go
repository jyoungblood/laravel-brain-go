// Package scannercontracts is compiled by runtime tests and independently read
// by Brain's source tests. It contains real native API calls, not scanner stubs.
package scannercontracts

import (
	"context"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

const Prefix = "/v3"
const HealthPath = "/ready"

func Show(*web.Request) *web.Response { return web.JSON(nil) }
func RoutesOptions() laravel.Routes {
	return laravel.Routes{Web: Web, API: API, APIPrefix: Prefix, Health: HealthPath}
}

type Guard struct{}

func (Guard) Handle(r *web.Request, next web.Next) *web.Response { return next(r) }
func Web(r *routing.Router, _ *config.Config) {
	r.Name("group.").Middleware(Guard{}).Get("/fluent", Show).Name("first").Name("last").Without(Guard{})
	stored := r.Name("group.").Get("/stored", Show)
	alias := stored
	alias.Name("old")
	stored.Name("new")
	alias.Without(Guard{})
	stored.Middleware(Guard{})
	var declared = r.Get("/declared", Show)
	declared.Name("declared")
	r.Resource("people", routing.Resource{Show: Show, Update: Show})
	r.Resource("categories", routing.Resource{Show: Show})
	r.Resource("blog-posts", routing.Resource{Show: Show})
	r.Resource("fish", routing.Resource{Show: Show})
	r.Singleton("profile", routing.Singleton{Show: Show, Update: Show})
	r.Prefix("/admin").Name("admin.").Group(func(g *routing.Router) { g.Get("/", Show).Name("home") })
	r.Match([]string{"GET", "POST"}, "/both", Show)
	r.Domain("one.test").Get("/host", Show)
	r.Domain("two.test").Get("/host", Show)
	r.Get("/optional/{page?}", Show)
}
func API(r *routing.Router, _ *config.Config) { r.Get("/records", Show) }

type Person struct {
	ID   int64
	Name string
}
type Query = model.Builder[Person]

func Construct(ctx context.Context) {
	for range 2 {
		_ = model.Query[Person]().Select("id")
		_ = model.Exists[Person]("id")
		_ = model.Unique[Person]("name")
		_ = db.Table("people").Select("id")
		_ = model.Query[Person]().Chunk(ctx, 10)
	}
}
func Write(ctx context.Context) error {
	return model.CreateMany(ctx, []Person{{Name: "A"}, {Name: "B"}})
}
func Read(ctx context.Context, q *Query) error {
	if _, err := q.FindMany(ctx, []int64{1, 2}); err != nil {
		return err
	}
	if _, err := model.Query[Person]().WhereEq("id", 1).Sole(ctx); err != nil {
		return err
	}
	_, err := model.Query[Person]().CountDistinct(ctx, "id")
	return err
}
func Typed(ctx context.Context, q *model.Builder[Person]) error {
	alias := q
	_, err := alias.Get(ctx)
	return err
}
func Raw(ctx context.Context) error {
	_, err := db.Select[Person](ctx, "select id, name from people")
	return err
}
func Iterate(ctx context.Context) error {
	seq := model.Query[Person]().Chunk(ctx, 10)
	for _, err := range seq {
		if err != nil {
			return err
		}
	}
	return nil
}
func DirectIterator(ctx context.Context) error {
	seq := model.Query[Person]().Cursor(ctx)
	var failure error
	seq(func(_ Person, err error) bool { failure = err; return err == nil })
	return failure
}
func ModelQuery() *model.Builder[Person]        { return model.Query[Person]() }
func ReturnedBuilder(ctx context.Context) error { _, err := ModelQuery().Get(ctx); return err }

type Repository struct{ Query *model.Builder[Person] }

func (r Repository) FieldBuilder(ctx context.Context) error { _, err := r.Query.Get(ctx); return err }
func MethodAlias(ctx context.Context, q *model.Builder[Person]) error {
	get := q.Get
	_, err := get(ctx)
	return err
}

type User struct{ ID int64 }

func CanRead(_ context.Context, u *User) error { return auth.Allow(u.ID == 1) }
func Factory() auth.Ability[User]              { return CanRead }
func Authorize(ctx context.Context, u *User) error {
	ability := CanRead
	return auth.AuthorizeFor(ctx, u, ability)
}
func Allows(ctx context.Context, u *User) (bool, error) { return auth.Allows(ctx, u, Factory()) }

type Unique[T any] = model.UniqueRule[T]
type Schema = db.SchemaBuilder
type Migration = db.Migrator

func CheckAliases(ctx context.Context, rule Unique[Person], schema *Schema, migration *Migration) {
	_ = rule.Validate(ctx, validation.Field{})
	_, _ = schema.HasTable(ctx, "people")
	_, _ = migration.Status(ctx)
}
