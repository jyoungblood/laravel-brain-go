# Tested Laravel Go contract

Brain's native fixture pins `go.laravel.com v0.2.0` (commit `9248f8e9cc217640a7e740114f04ccc51e96a7c3`) and Go 1.27. Version-matched Markdown documentation ships inside the module. The website and the framework's default branch already differ from this release, so collector rules must be checked against the pinned source and compiled fixtures.

## Compatibility checks on December 17, 2026

The scanner, native fixture and optional `braindev` integration passed with
v0.2.0, v0.3.0 and v0.4.0. The committed modules retain v0.2.0. Temporary
`-modfile` overrides selected the newer versions. See the
[upgrade guide](https://github.com/laravel/go-framework/blob/v0.4.0/docs/upgrade.md)
and [changelog](https://github.com/laravel/go-framework/blob/v0.4.0/CHANGELOG.md).

- For v0.3 and v0.4 requirements in `go.mod`, explicit fallbacks accept GET and HEAD. Unknown versions retain the v0.2 wildcard behavior. The runtime catalogue also lists generated storage routes and an API fallback, which the source scanner omits.
- The fixture user implements `auth.Authenticatable` for v0.3 and later. The scanner recognizes optional guards, embedded `model.Model`, relationship operations, validation bag names, nested packages and unique job options in v0.4.
- The database API inventory checks 478, 480 and 498 public declarations respectively, including 16 iterator APIs in each version.

## Native behavior that changes the port

| PHP concept | Laravel Go v0.2.0 contract |
| --- | --- |
| Service provider auto-discovery | Explicit `Options.Packages` entries implement `Register(*laravel.Registrar) error`; registration errors stop startup. |
| Controllers and facades | Routes call ordinary `func(*web.Request) *web.Response` handlers. Framework operations take a context. The app implements `net/http.Handler`. |
| Eloquent base classes | Models are plain structs. `json`, `db` and `model` tags describe columns and relationships. `TableName` overrides naming. |
| Container bindings | `BuildServices` stores a pointer to the constructor's value. A constructor returning `Services` pairs with `ServicesOf[*Services]`; returning `*Services` would store `**Services`. |
| Event discovery | `laravel.Listen(handler)` registrations infer an event type from a function's `(context.Context, Event) error` signature. No PHP class-name inference. |
| Model observers | Typed `model.Created[T]` events and model hooks are native equivalents, not PHP observer classes. |
| Authorization policies | `auth.Ability[User]` is `func(context.Context, *User) error` in v0.2.0; a guard must exist before `Authorize`. No global PHP policy registry. |
| Jobs | Plain structs implement `Handle(context.Context) error`, explicitly listed in `Options.Jobs`. Queue dispatch returns `(JobID, error)`. |
| Scheduler | `DailyAt`, `WithoutOverlapping`, and `OnOneRunner`. All scheduling is UTC; there is no `Timezone` or `OnOneServer` method in this release. Local-zone behavior requires an explicit predicate. |
| Routes | `Web`, `API`, and `Bare` callbacks are wired through `Options.Routes`. API routes receive `/api` unless `APIPrefix` changes it. Router groups compose immutable scopes. |
| Broadcasting | `BroadcastOn() []broadcast.Channel`, optional `BroadcastAs`, and explicit `Channels.Private` authorization. Dynamic channel suffixes are source expressions, not known runtime values. |
| Views | `web.View` is the response API; lower-level `view.Render` returns bytes. Inertia requires `inertia.Middleware`; template root fields are `.Head` and `.Body`. |
| Database migrations | Forward-only migration functions; no PHP `down` counterpart. Native SQLite driver supports disposable integration tests. |
| Tests | Ordinary `testing` tests plus `laraveltest` clients. `RefreshDatabase` wraps test transactions while `AsCommitted` preserves nested after-commit behavior. |
| Development dependencies | Go has no Composer `require-dev` installation category. Use the standalone Brain executable; optional embedded integration is guarded by a `braindev` build tag and an environment check. |

The fixture under `fixtures/laravel` uses the real pinned module, not framework-shaped stubs. Its tests construct an environment from scratch, so personal `.env` files, database URLs and API credentials cannot affect the fixture. Each test uses a private SQLite database and memory cache/session drivers; outgoing HTTP is intercepted by the framework's fake transport. The fixture itself has no Brain dependency.

The standalone scanner never compiles or executes this application. Compilation and runtime tests are a separate verification step that proves the scanner fixtures use actual framework APIs. Static evidence must retain uncertainty for computed registrations, interface dispatch and runtime-selected values.

Sources: [official framework release](https://github.com/laravel/go-framework/tree/v0.2.0), [package development](https://github.com/laravel/go-framework/blob/v0.2.0/docs/packages.md), [structure](https://github.com/laravel/go-framework/blob/v0.2.0/docs/structure.md), [testing](https://github.com/laravel/go-framework/blob/v0.2.0/docs/testing.md).
