# Go audit acceptance — release sign-off December 8, 2026

Seven adversarial rounds found and fixed further bugs in callable values,
interface method identity, case-sensitive context lookup, SQLite index coverage,
graph classification, viewer selection/search, deleted-file history and native
Go tool filters. Independent reviewers caught additional future closure writes,
alias signatures, repeated index collations and advertised file-search gaps.
The verification parser also now requires valid test event lifecycles and exact
package identity, with a real Go stream guarding against false rejection.

Final release validation then reproduced a captured-model type loss in a fresh
official CLI scaffold. The independently reviewed fix preserves static model
identity while keeping mutable callable/interface values uncertain. See
[the release record](RELEASE-VALIDATION.md) for the app and manual walkthrough.

All 55 tracked regression groups have independent review and passing required
evidence. The December 7 full gate passed 762 Go test cases, 121 framework cases,
8 additional fresh-app tests, 66 viewer tests and all 941 pinned PHP executions, plus development-only integration,
standalone packaging and both MCP transports. The minimum Go toolchain and fresh
disposable MySQL/PostgreSQL checks also passed. On December 8, the readable-URL
follow-up passed 77 viewer tests, lint/build and package checks; the user then
approved the manual walkthrough. Release validation is complete.

This round reproduced bugs despite the previous suite passing. The regressions
below and independent review supplement the original-case ledger; passing counts
do not establish universal behavioral equivalence.

| Workstream | Required behavior | Acceptance evidence |
| --- | --- | --- |
| Watch/refresh | Every selected source, template, package override and dependency manifest invalidates the snapshot | Real scanner → engine refresh after additions, edits and deletions |
| Source/history | All scanned custom/package templates open without broadening access to unrelated files | HTTP/MCP/source/history requests against real scanned projects |
| Method flow | UI owner-type + method lookup resolves actual methods and promoted members | Real scanned service → the exact Sidebar request → flow response |
| Package views | Embed declarations resolve across ordinary files in one package, respecting native embed selection | Scanner tests plus compiled framework templates |
| Resource routes | Default inflection and parameter overrides match the pinned router | Native runtime route catalogue compared with scanner |
| API prefixes | Literal and local/imported constants resolve; computed prefixes remain explicitly unknown | Native configuration fixtures and exact graph paths |
| Database effects | Execution is distinguished from builder construction and lazy consumption; generic receivers retain model identity | API inventory, positive/negative source tests and compiled native calls |
| Authorization | Direct functions, aliases, factories and explicit-user abilities remain connected | Actual typed framework signatures and graph assertions |
| Mail/notifications | Message arguments, recipients, send/queue/bulk forms and typed clients are correctly distinguished | Native fake-backed delivery tests plus scanner graphs |
| Evidence quality | Provenance checks every element; context budgets test actual rows/omissions in both ecosystems | Original assertions translated directly, including boundary inputs |
| Transaction membership | Captured/derived contexts and consumed iterators retain correct membership; inert and outer-context calls do not | Source regressions plus nine actual transactional SQL reads |
| Reachability | A reached method reaches its owner; provider/interface caveats come from real source evidence | Scanned declarations and exact inventory assertions |
| JSON resources | Native field dominance, ambiguity, nil embedding and marshaler signatures remain truthful | Shared compiled types, runtime JSON and scanner assertions |
| Context selection | Explicit valid node selection takes precedence over a supplied route | Library, real HTTP/MCP and saved-snapshot CLI checks |
| HTTP selection errors | Missing selections and unknown nodes keep the original status contracts | Real scanner endpoint tests |
| Edge multiplicity | Repeated executable callsites add stable distinct edges without multiplying synthetic metadata | Exact count delta, retained IDs, cold/cache parity and usage deduplication |
| History resolution | Selected node resolves the correct source file and commit contents | Actual Git commits through scanner, HTTP and MCP |
| Catalogue warnings | Missing-index messages identify columns and referenced tables; clean refresh removes old findings | Real SQLite catalogue and exact warning assertions |
| Snapshot ownership | Published and sliced graphs own mutable inputs while preserving JSON null metadata | Caller mutation, typed maps/structs/pointers and null-container regressions |
| Database metadata | Actual SQLite key semantics and PostgreSQL unavailable estimates remain accurate | SQLite insert/constraint oracles plus PostgreSQL before/after ANALYZE |
| Security refresh | Removed dependencies and replaced reports remove stale propagated findings | Rebuild/report replacement regressions retaining direct and other-report evidence |
| Go bindings | Parallel assignments, shadows, block writes, branches and synchronous closures preserve value semantics | Shared compiled transaction oracle and captured constructor/string regressions |
| Transport boundaries | Cancellation, scanner serialization, literal Git paths and inherited environment stay correct | Real concurrent/Git/filesystem tests and CLI error-path checks |
| Inspector ordering | Earlier responses cannot overwrite a later selection or deselection | Deferred fetch success/failure tests for four hooks |
| Tagged integration | Scan and fingerprint use the app's selected development tags through rescans | Native package HTTP/MCP and ordinary/tagged build evidence |
| Derived graph/context ownership | Rebuilds do not carry stale reports into tabs; returned context cannot mutate snapshots | Repeated JSON export and mutation regressions, with schema/report transition checks |
| Generic selectors | Concrete arguments survive fields/results and aliases; lexical type parameters stay unresolved | Shared compiling source, positive call edges and negative shadow/promotion assertions |
| Persisted scan/MCP contracts | Reloaded content compares consistently; numeric spelling and request IDs follow protocol contracts | CLI reload/config edits, exact decimal oracle and zero-effect invalid request tests |
| Native background lifecycle | Stress work survives request cancellation and participates in shutdown waiting | Real app with blocked target, cancellation, release and completed result |
| Viewer/export boundaries | Repeated tab selections and retries stay current; exported diagrams preserve nested work | Deferred requests and actual Mermaid parser/connectivity tests |
| Control-flow bindings | Tuple positions, narrowed cases and container/yield bindings resolve actual receiver types | Shared compiled Go and native HTTP fixtures, including callable and parenthesized forms |
| Publication/shutdown | Failed publication preserves memory and disk; shutdown waits for handlers or closes them at deadline | Reused scanner snapshots, actual blocked HTTP requests and body-limit side-effect tests |
| SQL/context boundaries | FK warnings match actual plans and identifier semantics; context overflow and source fences remain truthful | Live SQLite deletion plans and valid Go source with Markdown delimiters |
| App/stress orchestration | Retry/history/cached selection stay consistent; stress jobs and verbs remain isolated | Actual App state, deferred requests, job failures and native method-array UI tests |
| Closure capture identity | Mutable free variables preserve possible targets after later, delayed and indirect writes | Nine shared compiled scenarios; peer-reproduced parenthesized assignment/address cases |
| Cycles and graph fragments | Direct security findings survive cyclic rebuilds; split endpoints validate after union | Three JSON round trips and the exact original PHP merge assertion, plus negative merge probes |
| Viewer/transport recovery | First-scan recovery, method-flow ownership, canonical authorities and Git churn remain correct | Real requests, reusable scanner mutation, native framework URLs and unusual path/truncation tests |
| Stress-state persistence | Route/mount/job state stays isolated, result age survives remount and malformed storage cannot crash the form | Ten added UI cases and actual native wildcard routing checks |
| SQLite comparison semantics | FK coverage accounts for collation, affinity, rowid and STRICT ANY; ambiguity remains explicit | Eleven collation cases, 25 affinity combinations, two STRICT ANY cases and persisted metadata checks |
| Lexical types and assignments | Local aliases/shadows and parenthesized writes preserve declared identities and readable labels | Shared compiled fixtures, nested block checks and cached/cold OS-specific scans |
| Reachability ownership | Analysis, groups and tabs own nested IDs and reference evidence | Independent mutation of all exported representations |
| Security report filenames | Literal paths remain literal; SARIF URIs decode according to their format | Simultaneous percent-named and space-named source files with exact attribution |
| Generated graph projections | Actual route/ERD fragments reconstruct compatible regions/edges without losing null or accepting conflicts | All 15 real fixture tabs, JSON round trips and conflict/ownership regressions |
| SQLite namespaces | Metadata, counts and parent keys stay in main despite TEMP and introspection-name collisions | Real conflicting main/TEMP/attached schemas and quoted application identifiers |
| Transport refresh/network behavior | Local dialing retries approved addresses, paths retain whitespace and expired churn disappears | Native local HTTP/Git tests plus cancellation and DNS-pinning probes |
| Viewer action state | Same-file selection scrolls; overwrite approval follows targets; copy failures remain visible | Eight new component tests with deferred writes and clipboard failures |
| Callable values | Declarations, parenthesized closures and address escape preserve executable targets and uncertainty | Shared compiled fixture, independent copies, cross-file pointers and concrete receiver negatives |
| Interface method identity | Aliases, embedded interfaces, named/promoted implementations and composite signatures resolve without flattening defined types | Native event dispatch, nine go/types alias oracles and hidden/ambiguous/signature negatives |
| Native route case | Exact route selection precedes unique case-folded fallback; ambiguity fails | Actual native /Case and /case routes, scanner context and explicit selection tests |
| Repeated and partial SQL indexes | Repeated constrained slots respect every comparison; compatible partial indexes report uncertainty | SQLite enforcement/planner probes, collation/affinity combinations and JSON metadata |
| Graph classification | Payload metadata cannot replace canonical graph kind or identity | Actual native schedule through both full and tab graph hooks |
| Viewer selection and search | Canvas/inspector agree; navigation clears input and debounce; file paths are searchable | Composed App, controlled Toolbar and actual SVG component tests |
| Deleted snapshot history | Authorized historical files remain inspectable after deletion | Real deletion commit via HTTP/MCP, with unselected and replacement-symlink negatives |
| Native tool arguments | Direct Go string slices apply filters; invalid containers fail explicitly | Native API positives and malformed-container negatives alongside MCP transport checks |
| Fresh scaffold release validation | A captured model retains static identity; the composed app graph matches native behavior | Official CLI scaffold, three scanner regressions, eight app tests, runtime route/schedule comparison and packaged HTTP checks |

SQLite catalogue coverage means a compatible full leading key, not arbitrary optimizer selection, partial-index implication or expression equivalence. A compatible partial index yields explicit unknown coverage when its predicate is not established. Mutable closure targets remain explicitly possible when source analysis cannot establish invocation-time values.

The executable checklist is [acceptance.json](acceptance.json). The standard
verification command checks each required test's fresh passing result and rejects
open reviews, missing evidence, failed/skipped actual tests and truncated package
logs. Package-level Go "no test files" results are compiled-library evidence, not
skipped tests. The guards have their own negative tests and remain active under
Python optimization.

Seventh-round red/green evidence and peer-review notes are preserved locally as
`artifacts/round7-*`. The full result is `artifacts/verification-final.log`;
required machine-readable results are listed in [VERIFICATION.md](VERIFICATION.md).

Earlier reproducible pre-fix evidence is preserved in
`artifacts/completeness-audit-repros.tar.gz`,
`artifacts/completeness-audit-surface.log`, and
`artifacts/completeness-audit-scanner.json`. These are local ignored artifacts.
The pre-fix main verification log is
`artifacts/completeness-audit-verification.log`.

The original request and `../polyforge/docs/plan.md` define the scope: a native Go
port, the original interface and tools, applicable behavioral tests, a real fixture,
development-only distribution, and reusable porting evidence. Offering/publishing
the package to external maintainers is a later distribution action; it has not been
performed. The user supplied `https://github.com/jyoungblood/laravel-brain-go.git`;
source upload and publishing work remain pending.
