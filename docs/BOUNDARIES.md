# Native applicability boundaries

The compatibility target is the pinned PHP package's observable behavior where a
native equivalent exists in **go.laravel.com v0.2.0**. Language-specific implementation
mechanics are reassessed; exclusions are recorded individually in the case inventory.
These boundaries do not waive unfinished native behavior.

## PHP-only integrations

Laravel's PHP AI SDK (`laravel/ai`) agent contracts, PHP attributes, tool contracts,
and PHP MCP-tool integrations are not present in the pinned `go.laravel.com` module.
The module's source packages and bundled documentation contain no native equivalent.
Ordinary application types/functions are still inventoried; Brain does not invent a
Go AI adapter or infer SDK semantics from similarly named symbols.

Filament's PHP panels, resources, relation managers and discovery methods are absent
from this Go framework release. A Composer `vendor/filament` directory and PHP class
inheritance are not Go registrations. Filament-specific cases are excluded; generic
source discovery, routes, models, views and custom application symbols remain in scope.

Go's method set is fixed by declarations. PHP `Macroable::macro()` and `mixin()` add
methods at runtime and have no native Go counterpart. Go closures, function values,
embedding and interface calls have their own analyzer tests; they are not represented
as fictional PHP macro registrations.

## PHP runtime mechanics and development harnesses

PHP `memory_limit`, fatal shutdown-handler diagnostics, `gc_disable`/`gc_enable`,
Composer PSR-4 loading, Pest architecture rules and PHP class finality do not govern
this executable. Go checks use bounded source/report reads, context cancellation,
explicit module/build selection, `go vet`, `go test -race`, and native dependency tests.
A PHP process-memory failure cannot be faithfully recreated by relabeling a Go error.

The PHP benchmark comparison/comment job and its synthetic facade corpus are tools
for measuring that repository's PHP analyzer. They are not shipped Brain application
behavior. The Go port tests determinism, content-based invalidation, real syntax reuse
and correct graph rebuilding directly. Performance claims require measured benchmarks.

## Deliberate distribution choices

Like the Rust port, the Go version stores one atomic local JSON snapshot instead of
installing the optional PHP database graph-storage migrations. This keeps the dev tool
independent of application persistence and avoids shipping application routes by default.
Live SQLite/MySQL/PostgreSQL schema inspection remains separately supported and tested.

Database inspection never implicitly resolves a running application's container or
reads `.env`. An explicit connection opens independently with read-only access. A failed
explicit request fails refresh and retains the previous snapshot instead of silently
presenting stale schema as a successful fresh inspection. PHP automatic-connection
configuration/fallback tests have no container to exercise here.

## Static-analysis limits

Source analysis does not execute runtime registration, reflection, generated source,
or external binaries. Interface implementations are possible targets, not proven
runtime choices. Transaction membership requires the relevant Go context; lexical
position alone is insufficient. Unknown targets and computed metadata must be visible
as diagnostics/unknown values. Empty findings are not a security guarantee.

The native fixture pins the actual framework and compiles/runs independently. See
[FRAMEWORK.md](FRAMEWORK.md) for source links and verified native differences. The
strict case gate remains incomplete until every applicable pending behavior has a
passing Go assertion; these exclusions cannot turn missing native features into success.

The native command entry point always accepts separate `io.Writer` values for
artifacts and diagnostics, including in tests. Symfony's single-buffer fallback
has no equivalent dynamic output-object API. Tests assert valid JSON artifacts
and stderr-only scan/argument diagnostics. Native queued listeners are explicitly
registered with `ListenQueued`; inheriting PHP's `ShouldQueue` marker has no Go
counterpart. Embedding/method promotion is tested separately from queue selection.
