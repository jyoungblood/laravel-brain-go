# Release validation — signed off December 8, 2026

**Status: [v0.1.0 published](https://github.com/jyoungblood/laravel-brain-go/releases/tag/v0.1.0) on December 8, 2026.** The user approved the manual
walkthrough on December 8, 2026, after checking the viewer and readable tab URLs.
The user supplied [the GitHub repository](https://github.com/jyoungblood/laravel-brain-go)
on December 8. The release includes the user's final documentation changes.

Run `./scripts/verify-release.sh` for the fresh-app check, or
`./scripts/verify.sh` for the complete gate (which now includes it).

The installed official Laravel CLI 0.5.2 created a new app with
`laravel new release-app --go`, resolving `go.laravel.com v0.2.0`.
The retained scaffold is `fixtures/release-app`; `scaffold.json` records original
file hashes and intentional changes. No Brain dependency is added to the app.
SQLite and an explicit test environment isolate all database and service state.
The original welcome/API tests passed before adding the ticket workflow.

The native app tests execute ticket creation, database transactions, event
listeners, queued jobs, both model relationships, validation failure, missing
records, guest/other-owner denial, owner updates, and the count command.
Independent runtime route/schedule JSON is compared with Brain's source scan.
The packaged binary is also exercised outside the checkout: every graph tab,
embedded assets, source, method flow, route context, rules dry-run and shutdown.
The check verifies that application files remain unchanged.

This pass reproduced one important scanner defect: a captured model passed by
address to `model.Create` inside a transaction lost its model identity and was
misclassified as a mutable function. The fix retains declaration-based static
type information while keeping captured values uncertain. Regression tests cover
the minimized case and actual fresh application. Independent peer probes retain
uncertainty for mutated function, named-function and interface values.

The December 7 full gate passed: 762 Go cases, 121 existing framework cases, 8 fresh-app
tests, 66 viewer tests, 941 PHP executions and all 55 reviewed regression groups.
Minimum Go 1.27.0 race tests also passed.

After the December 8 readable-URL change, all 77 Go viewer tests passed, including
11 URL/navigation regressions. Lint, the viewer build, UI fidelity and the rebuilt
executable's fresh-app package checks passed. Old hashed bookmarks still resolve;
colliding names receive stable suffixes. These were focused follow-up checks,
not a rerun of the entire December 7 backend/PHP gate.

## Exact scope

The starter comparison covers 9 source/health route-method entries and one
schedule; the ticket application covers 13 entries and two schedules. GET's
implicit HEAD and the source fallback's arbitrary-method semantics are checked.
Runtime-only broadcasting authorization, API fallback and two storage routes are
explicitly outside the source inventory. Brain reports source-declared middleware
and group names, not a complete runtime expansion of framework middleware.
The comparator rejects changes to the pinned framework-route boundary.

The native tests run synchronous test jobs and isolated SQLite. They do not
certify production queue workers, external service deployments or browser visuals.
Original/changed schedule expressions, missing routes and missing handlers have
been used to confirm that the comparison gate rejects incorrect evidence.

## Manual walkthrough — complete

User sign-off recorded December 8, 2026. The checklist is retained for future
releases; launch `./scripts/release-demo.sh` to repeat it:

- [x] Find **POST /api/tickets**. Select **Store**, then inspect its source.
- [x] Follow **OpenTicket → TicketOpened → RecordTicket** through the relevant graph tabs.
- [x] Open the models/ERD view: **Ticket belongs to User**, **User has many Tickets**.
- [x] Search `handlers/tickets`, switch tabs, and use back navigation. Search and selection should stay coherent.
- [x] Export a graph and copy context; toggle the theme and check that text and controls remain readable.

The readable tab URL update was also accepted by the user. This sign-off records
the user's walkthrough, not an agent-driven browser session.

## Publication — complete

- [x] Automated acceptance and fresh-app release validation recorded.
- [x] Readable URLs, legacy bookmarks and navigation regressions checked.
- [x] User manual walkthrough approved.
- [x] User supplied `https://github.com/jyoungblood/laravel-brain-go.git`.
- [x] Local `origin` is configured and the module path matches: `github.com/jyoungblood/laravel-brain-go`.
- [x] Source pushed; release commit `c63fcd603054ab9837fae489eee548b8ad833344` passed [Linux and macOS CI](https://github.com/jyoungblood/laravel-brain-go/actions/runs/48132349982).
- [x] Published `v0.1.0` and the optional module tag `integration/laravel/v0.1.0` from that same commit.
- [x] Installed the CLI through `proxy.golang.org` with checksum verification using both `@v0.1.0` and the README's exact `@latest` command; both binaries report module version `v0.1.0`.
- [x] The downloaded CLI passed standalone and fresh-app package checks outside the checkout.
- [x] A fresh consumer installed the optional integration at `v0.1.0` without local replacements. Ordinary and `braindev` builds passed; ordinary dependencies exclude Brain.

The optional integration now requires the published root module version instead
of the development placeholder `v0.0.0`. Its separate tag follows Go's submodule
versioning convention. For future releases, update both module versions and
repeat the public installation checks after publishing their tags.
