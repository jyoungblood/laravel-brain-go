# Usage

Run `./scripts/demo.sh` for the included Laravel Go application, or build the
standalone executable with `go build -o laravel-brain ./cmd/laravel-brain`.
The demo reads fixtures; it does not start or execute the fixture application.

```sh
laravel-brain scan --project /path/to/app
laravel-brain serve --project /path/to/app --watch
laravel-brain export-context --project /path/to/app --route /orders
laravel-brain generate-rules --project /path/to/app --target agents --dry-run
laravel-brain mcp --project /path/to/app
```

The viewer binds only to `127.0.0.1`, normally on port 5175. `--port 0` chooses a
free port. Data defaults to `PROJECT/.brain/snapshot.json`; `--store FILE` overrides
it. `--tags comma,separated` selects Go build tags; `--exclude DIRECTORY` may repeat.
A failed refresh leaves the previous complete snapshot in place.

Configure an MCP client to execute `laravel-brain mcp --project /path/to/app`.
The local server also exposes stateless MCP at `/_laravel-brain/mcp`.

## Optional database metadata

Database inspection is explicit. Brain never reads your application's database
configuration. Set the connection in an environment variable and select a driver:

```sh
BRAIN_DATABASE_URL=/absolute/path/to/database.sqlite \
  laravel-brain serve --project /path/to/app --database-driver sqlite
```

`postgres` accepts a PostgreSQL URL/DSN; `mysql` accepts the Go MySQL driver's DSN.
Use a read-only user. SQLite requires an existing file and opens it read-only.
`--database-env NAME` selects a different environment variable. `catalogue` exports
metadata separately; `catalogue --help` lists options. No migrations run.

## External security findings

`--security-report relative/report.json` imports explicit SARIF, Semgrep or generic
`findings` JSON. The file must be inside the project. Brain does not execute the
external scanner. Failed/invalid reports fail refresh instead of presenting a clean
result. Source findings are incomplete analysis, not a security clearance.

## Optional native Laravel integration

The separate `integration/laravel` module implements `laravel.Package`. Follow its
README and tagged example under `integration/laravel/testdata/app`. Only builds
with `-tags braindev` may register it, and registration requires a local/testing
environment and a loopback APP_URL. Default application builds do not import Brain.
`./scripts/check-dev-only.sh` verifies both build modes and the dependency boundary.

Source and view roots can be selected explicitly. Repeat `--source-dir` and `--view-dir` for multiple project-relative paths or globs; quote globs so your shell leaves expansion to Brain. Changing these settings invalidates the saved scan configuration.

```sh
laravel-brain scan --project ./app --source-dir 'modules/*/src' --view-dir 'modules/*/views'
```

Custom typed wrappers can be declared with repeatable `--channel-registrar 'app/channels.Register'` and `--dispatch-helper 'app/jobs.Dispatch'`. Registrars take `(name, callback)`; dispatch helpers take `(context, job)`. Use fully qualified Go symbols.


## Readable tab links

The viewer uses links such as `?tab=get-api-tickets`. Commands, schedules and
other categories receive a category prefix. Colliding readable names receive a
stable internal-ID suffix; ordering the manifest differently does not change it.
Existing hashed tab bookmarks still work and open the same graph. Opening an old
bookmark replaces its URL in place without adding a browser-history entry.
Graph IDs, snapshot files and MCP tab identifiers remain unchanged.
