# Verification

Run `./scripts/verify.sh`. It checks formatting, vet, Go race tests, native
fixtures and the fresh CLI scaffold, development-only integration, the rebuilt viewer, real Go-node rendering,
the paired PHP/Go fixture contract, official MCP SDK clients on both transports,
and individual mappings for the pinned original test cases. It also checks all
55 independently reviewed regression groups and tests its own failure guards.
Pending mappings/reviews, missing tests, skipped tests, failures and incomplete
Go result streams fail the command. `--implementation-only` is for development and deliberately does not
certify completion.

The original baseline is `laramint/laravel-brain@07df09a40269db5bdac7ec242141bb825eae4e51`:
910 test declarations expand into 941 PHP executions. To additionally rerun PHP:

```sh
BRAIN_UPSTREAM_PATH=/path/to/pinned/laravel-brain \
BRAIN_UPSTREAM_PHP=/path/to/php84 ./scripts/verify.sh
```

The reference checkout needs its locked Composer dependencies. The PHP oracle is
source-only; it never boots the fixture application or connects to a database.
The paired contract checks two routes, four lifecycle links, two model relationships,
a cache read and a query-in-loop warning. It is intentionally narrower than all parity.

Optional live database checks use temporary socket-only servers and read-only users:

```sh
python3 scripts/smoke-databases.py --mysql-bin /path/to/mysql/bin --postgres-bin /path/to/postgres/bin
```

These servers and their test data are removed afterward. They never use application
credentials, existing databases or `.env` files.

The user completed and approved the manual browser walkthrough on December 8,
2026, including the readable tab URL update. See the
[completed checklist](RELEASE-VALIDATION.md#manual-walkthrough--complete).
Automated UI tests use jsdom; the human sign-off is recorded separately.

Current audit state is machine-readable in `docs/upstream-case-inventory.json`.
Every covered row names an executable Go test; every exclusion needs a specific
native applicability or documented distribution reason. Rust coverage labels are
not accepted as Go evidence. See `docs/acceptance.json` for required audit regressions.

## Recorded acceptance — December 7, 2026

- Strict `scripts/verify.sh` passed: 762 Go test/subtest executions (410 top-level tests) with race detection, including all mapped applicable cases; no pending rows or skipped tests.
- Pinned upstream: 941 PHP executions passed (2,498 assertions), with test-file hashes checked against the baseline.
- Native audit: 910 declarations reviewed, 602 mapped to passing Go tests and 308 reviewed exclusions, including PHP-only APIs and documented distribution choices. A mapping is not a claim that one native test equals one PHP execution.
- Original viewer: 66 tests passed; 27 upstream files identical, 21 declared native adaptations.
- The real Laravel fixture passed 121 test/subtest executions (40 top-level tests); compiled fixtures and development integration passed (16 tagged test/subtest executions and 1 ordinary-build test). Normal application builds exclude Brain.
- All 55 regression groups passed their required current-run evidence after peer review. Nineteen positive/negative verifier tests pass under Python optimization, including failed/skipped/missing tests, truncated or concatenated logs, unrelated/dotted package identities, invalid test lifecycles, frontend results and unresolved reviews.
- Native adapters classify 478 public database APIs, including 16 lazy iterator APIs. Representative runtime oracles check 19 routes, SQL execution boundaries, nine transaction-bound reads, authorization, templates, delivery and JSON serialization. The inventory is not a claim to have executed every API.
- Standalone binary and official MCP SDK clients passed on stdio and HTTP, including all 10 tools.
- Read-only SQLite unit/integration tests passed, including schema/index/report transitions. Fresh disposable MySQL 8.0.33/PostgreSQL 18.4 checks passed after the catalogue changes.
- MCP integer classification matched 23,600 generated cases against an exact arithmetic oracle. Generic selector behavior is checked against 19 compiling native cases.
- Shared compiled control-flow fixtures verify tuples, type-switch cases, container/iterator bindings and five native HTTP client shapes. Actual blocked requests verify graceful shutdown and deadline closure.
- Fifth-round regressions cover mutable closure captures, cyclic security findings, cross-fragment graph endpoints, pre-scan viewer recovery, canonical authorities, snapshot ownership, unusual Git filenames, stress-state isolation and SQLite comparison compatibility. Nine shared compiled closure scenarios and 38 native SQLite planner cases support the new scanner/catalogue checks. Ambiguous SQLite comparison metadata is explicitly reported as unknown.
- Sixth-round checks cover local type declarations and parenthesized assignments, SQLite namespace collisions, literal versus URI report paths, reachability ownership, actual native split-tab reconstruction, stress address fallback, whitespace Git prefixes, expired churn, source scrolling, selection-bound overwrite confirmation and clipboard errors. Independent probes also verify cancellation, immutable approved addresses and one-time DNS resolution.
- Seventh-round checks cover callable values and pointer uncertainty, complete interface method sets and alias identity, case-sensitive route selection, repeated SQLite constraints and partial-index uncertainty, canonical canvas node kinds, synchronized selection/search, deleted source history and native Go tool argument containers. Shared compiled programs, native dispatch, go/types identity checks, real Git commits and actual SQLite plans support the regressions.
- Final release validation: 8 fresh-app tests execute the ticket workflow; 13 source/health route-method entries and two schedules match native inventories. Three scanner regressions cover captured model identity and composed workflow links. The packaged fresh-app HTTP/source/context/flow checks pass without modifying application files. Four framework-owned routes are explicitly outside the source inventory; see [release scope and manual checklist](RELEASE-VALIDATION.md).
- Minimum Go 1.27.0 checked separately from the primary Go 1.27.4 toolchain.

Local logs are in `artifacts/verification-final.log`, `artifacts/go-tests.jsonl`,
`artifacts/database-verification.log` and `artifacts/minimum-go.log`. They are ignored
build artifacts. GitHub CI is configured but has not been run remotely. Automated
acceptance verifies the documented source-analysis contract; it does not guarantee
arbitrary runtime/reflection behavior.


## Release sign-off — December 8, 2026

The readable tab URL follow-up passed all 77 Go viewer tests (11 new URL/navigation
cases), lint, build, UI fidelity and rebuilt-executable fresh-app package checks.
Legacy hashed bookmarks, colliding names, direct load/refresh and back/forward
navigation are covered. Logs are `artifacts/tab-urls-{tests,lint,build,package}.log`.
The December 7 full-gate results above remain the backend/PHP acceptance record.

The user approved the manual walkthrough after the URL update. Release validation
is complete. The user supplied `https://github.com/jyoungblood/laravel-brain-go.git`;
the module path already matches. Source upload, remote CI, tagging and publication
belong to the subsequent publishing step.
