# Findings for future package ports

1. Pin the target framework source before translating APIs. Laravel Go's website/default branch differed from v0.2.0. A plausible API name is not evidence: this release uses OnOneRunner, UTC scheduling, error-returning auth abilities, and typed JobOptions. Keep an actual compiled fixture alongside source-only scanner fixtures.
2. Translate runtime contracts, not PHP spellings. Models are structs with tags; listeners are typed function registrations; jobs expose option methods; observers become hooks and typed lifecycle events. PHP-only attributes or pending-dispatch forms need individual applicability decisions, while their underlying behavior still needs native tests.
3. Context is dataflow. In Go, entering a transaction callback does not make calls using an outer context transactional. Follow the actual context and database handle through aliases, parameters, derived contexts, commit/rollback and immediate/deferred callbacks. Region ownership must survive graph slicing without leaking onto shared definitions reached by another route.
4. Numeric units are part of the API. Go durations are nanoseconds, so Timeout:30 is not thirty seconds. Preserve aliases, constants and typed units; convert only at the output-schema boundary. Computed options must remain unknown.
5. Frontend compatibility includes nested object shape and enum/edge names. A boolean broadcast flag where the viewer expects a BroadcastData object can crash a UI even if JSON parses. Test the real renderer and keep event-to-channel, region position, job/event/listener/schedule payloads aligned with the pinned consumer.
6. Go has no require-dev installation category. Prefer a separate executable or explicit build-tag integration, then prove that the ordinary application's dependency closure and executable omit the development package. Runtime production-environment refusal is an additional safeguard, not a substitute for build exclusion.
7. Behavioral parity is case-level evidence. Inventory the pinned upstream tests before implementation; record exact native test names or specific absent-runtime API reasons. A passing native suite cannot establish full parity while any applicable case remains unreviewed. Source-only examples should never be mistaken for compiled framework conformance.
8. Stronger failure behavior is a deliberate contract change. Hash source bytes for refresh, including negative discoveries; do not cache a partial write. Invalid Go returns an explicit scan failure and preserves the last complete graph. Record differences from PHP tests that intentionally depend on mtime-only negative caching or silent parse rejection.
9. Registration evidence outranks folder heuristics. A job prototype in Options.Jobs or a value passed to queue.Dispatch is a job even under actions/. Conversely, a method named Transaction, Chain or Rules on an unrelated domain type is not a framework operation.
10. Go interface identity includes parameter/result shape and the package of unexported methods. Matching method names alone is unsound. Pointer, slice, map and generic signatures must not collapse to a common base name.
11. A test-name ledger is an index, not proof of assertion equivalence. Independent review must compare original inputs and assertions, including duplicates, negative cases, partitions and budget boundaries. Follow synthetic unit tests with scanner → API → viewer contracts; an injected graph can hide missing source discovery.
12. Use the same valid native source in scanner tests and compiled runtime oracles. Separate handwritten examples can agree with each other while both use fictional APIs. Enumerating public methods catches collisions such as inert `model.Exists` versus executing `Builder.Exists`; only representative runtime execution should be claimed for an API inventory.
13. Lazy execution changes effect ownership. Creating a query iterator does not execute SQL. Range and explicit invocation do, with the context captured at construction. Synchronous mapping/yield callbacks need their own context propagation; later reassignment cannot change captured arguments.
14. Input discovery is a shared contract between scan, watch, cache and source access. Include package manifests, custom roots, package overrides and hidden embedded templates. Retain the last successful graph/source pair after a bad edit and resume automatically after repair.
15. Preserve the native serialization rules. Embedded JSON field depth, tag dominance, conflicts and nil pointers alter the actual payload. Partial custom serialization must keep an unknown marker even when another branch has a known literal payload.
16. Keep independently reproduced failures in a required regression manifest. The completion command must verify fresh passing evidence, reject skipped actual tests, and refuse unresolved review items. Python optimization must not disable these guards.
17. Assignments capture values, not expressions to reevaluate later. Resolve simultaneous assignments from the old environment. Track lexical declaration identity, branch joins and synchronous closure invocation; a variable's spelling alone cannot identify its transaction context. Constructor arguments capture current string values even if the variable changes before a later HTTP call.
18. Go graph copies need ownership tests. Copy backing slices, typed maps, catalogue structs and pointer members, and preserve nested JSON null values. Otherwise modifying a derived graph or a caller's input can alter a published snapshot.
19. Derived findings need provenance. Route aggregates must drop removed dependencies' findings; replacing a named external report must remove that report's old findings without erasing other reports. Absence of PostgreSQL estimates is null, not a fabricated zero. SQLite primary keys are not uniformly nonnullable.
20. Test async UI ordering with deferred promises. Valid API responses can still display under the wrong selected node if a superseded request wins the race. Browser-independent hook tests cover reverse completion, deselection and stale failures.
21. Bind test evidence to exact source/module identities and completed runs. Package leaf names can match unrelated projects; an old package pass cannot certify a later incomplete run. Frontend and build-tag integration tests need required execution evidence, not only a successful build.
22. A runtime helper may describe identity rather than usability. Laravel Go's `db.InTransaction(ctx)` remains true after the bound transaction ends. Verify lifetime with an actual query after rollback; a predicate-only oracle would have certified the wrong behavior. An invoked inner closure's deferred cleanup runs before its caller continues.

23. Preserve type arguments through selector paths. `Box[Service].Value.Run()`
    and generic method return values need concrete substitution, while a lexical
    type parameter must never resolve to an unrelated package declaration with
    the same name. Aliases do not add embedding depth. Defined types retain
    underlying struct fields and promoted methods, but not the underlying type's
    own methods. Validate graph edges and inspector method targets against the
    same compiling source.
24. Test persisted snapshots against fresh native values. JSON decoding changes
    concrete slices and numbers; comparing Go container types can falsely mark
    unchanged tabs as changed. Compare the public serialized content and also
    test genuine edits. Rebuilding derived graph metadata must be idempotent.
25. Test exports as independent consumers. A rendered inspector can be correct
    while its Mermaid export drops nested branches or treats text as syntax.
    Parse the exported document, inspect branch connectivity, and exercise
    reserved identifiers, multiline labels and statement separators.
26. Request identity differs from selection identity. An A → B → A selection can
    have two requests for A alive at once. Guard both display and cache writes
    with request versions; prove retry after failure separately.
27. Integrate background work with the target framework's lifecycle. A raw Go
    goroutine can evade native shutdown waiting even when its HTTP response
    succeeds. Verify detached request cancellation and shutdown waiting using a
    real framework app and a deliberately blocked local target.
28. Validate mathematical JSON numbers before conversion. JSON Schema integers
    include decimal/exponent spellings; float conversion can erase tiny
    fractional parts. MCP request IDs additionally require non-null strings or
    integers. Invalid messages must not trigger scanner or persistence effects.

29. Verify the composed application after a hook-level fix. A retry can work in
    the data hook while the app rejects another click on the selected tab. A
    cached selection can complete without changing the data object's identity.
    Drive real app state and network responses while replacing only the canvas.
30. Native binding rules need distinct result positions and container shapes.
    Tuple declarations, parenthesized calls, function-type conversions, narrowed
    type-switch cases, map keys, channel values and iterator yields are not one
    interchangeable receiver type. Preserve declared types and join assignments
    across reachable branches; compare shared source with compiled Go behavior.
31. Publication and shutdown both have completion boundaries. Clone a reusable
    scanner result before enrichment so failed persistence cannot change the
    current snapshot. `http.Server.Serve` returns when the listener closes;
    explicitly await `Shutdown`, and close remaining connections at its deadline.
32. Database warnings need database oracles. Permuted leading columns can cover
    a composite FK's equality lookup. Check an actual FK deletion query plan,
    including partial/expression/interleaved negatives. SQLite identifier matching
    folds ASCII letters but must preserve distinct non-ASCII table names.
33. Context envelopes consume budget too: dependency omission counts and headings
    can overflow a tiny budget after symbol accounting. Report that overflow.
    Code fences must exceed embedded delimiter runs in valid source comments.
34. Model stress jobs and HTTP methods explicitly in the viewer. Stop polling
    missing jobs, prevent canceled work from clearing newer state, normalize
    header names for overrides, and choose one verb from a multi-method route.
    Keep the explicit native method array authoritative: a literal pipe is also
    a legal character within an extension method token.

35. Go closures capture variables, while ordinary assignments capture current
    values. Index writes by declaration identity and account for later writes,
    earlier-declared writer closures and loop-post updates. An escaped variable
    address makes indirect changes possible. Preserve candidate callees and
    explicit uncertainty instead of claiming a frozen target; compile the same
    fixture to check actual invocation behavior.
36. Derived graph evidence must read a stable direct-evidence snapshot. Sequential
    route aggregation can feed findings around a cycle and turn an original
    finding into a propagated copy that disappears on the next rebuild. Verify
    multiple rebuilds through JSON, not only one in-memory pass.
37. Recheck original assertions even after every test name is mapped. Split graph
    fragments can reference endpoints declared in other fragments; validate
    identities per fragment but endpoints after the union. An earlier mapped
    test missed this exact original PHP merge case.
38. Use machine framing for machine output. Git's line-oriented path output quotes
    unusual names, and a legal filename can impersonate a homemade header marker.
    NUL-delimited fields preserve paths and permit dropping incomplete trailing
    fields without inventing filenames at output limits.
39. Persisted viewer state needs route identity, runtime shape validation and
    separate timestamps for completed results and form saves. Prototype property
    names are legal native wildcard identifiers. Test those against the actual
    router: generic Go ServeMux syntax does not establish Laravel Go support.
40. Boundary contracts include recovery and normalization. Serve static viewer
    assets before the first graph exists; keep graph APIs unavailable until a
    successful scan. Compare HTTP authorities using normalized hostname/default
    port semantics without accepting aliases or malformed authority syntax.
    Clone method-flow scanner output while serialized scanner access is held.
41. Index column names alone do not prove usable SQLite FK coverage. Comparison
    collation and parent/child affinity affect the actual deletion lookup plan.
    Check native planner results across the affinity matrix and compound keys.
    When metadata cannot identify the parent's comparison collation uniquely,
    report coverage as unknown instead of asserting a missing or usable index.

42. Local Go types need lexical declaration identities, including aliases that
    shadow imported packages or builtins. Register identities before resolving
    fields; preserve build selection and cached/cold equivalence. Keep display
    labels separate from unique IDs. Normalize parenthesized assignment targets
    without treating pointer or field writes as assignments to a different local.
43. Test export/import composition with actual generated views. Route tabs filter
    transaction regions and ERD tabs rename relationship edges. A merge that
    accepts only identical handcrafted nodes can reject its own scanner output.
    Reconstruct compatible projections while rejecting genuine identity conflicts;
    preserve ownership and the distinction between JSON null and empty arrays.
44. Encoding belongs to the producer contract. SARIF artifact locations are URIs;
    Semgrep and custom finding paths are filenames. Percent-decoding every path
    can silently attach a warning to a different file. Test both names together
    so the wrong attribution cannot pass as a successful import.
45. Database introspection has namespace rules too. SQLite TEMP tables can shadow
    main tables, and application tables can shadow table-valued PRAGMA functions.
    Qualify the intended schema throughout and use direct native PRAGMA statements
    with quoted arguments; verify conflicting schemas and reserved-looking names.
46. Ownership checks must cover every exported representation. Copying a report's
    outer slice does not copy nested entry IDs or reference evidence. Mutate the
    analysis result, grouped result and graph tab independently to verify isolation.
47. Local network approval and connection fallback are separate steps. Resolve
    once, approve every address, pin their literal forms and divide a bounded
    connection budget across them. Verify cancellation and reject mixed public/
    loopback results. Preserve whitespace in Git paths by removing only the record
    terminator; clear derived churn when a file leaves the current history window.
48. UI confirmations authorize a particular selection. Changing rule targets must
    invalidate an earlier overwrite confirmation, and selection must stay frozen
    during a write. Content identity also differs from selection identity: another
    method in the same file needs a new scroll. Clipboard success requires an
    actual successful copy, including when the legacy fallback is unavailable.

49. Function values need consistent handling across declarations, assignments,
    callbacks and immediate calls. Parentheses preserve the value, while address
    escape changes what can be known about later calls. Preserve executable
    closure identities, keep unused literals non-executable, and keep copies taken
    before address escape independent from later indirect mutations.
50. Interface matching must use complete native method sets and type identity.
    Ordinary aliases, embedded interfaces, named scalar implementations and
    promoted methods matter; parameter aliases such as byte/uint8 must not become
    false signature mismatches. Pair shared compiled programs and native event
    dispatch with negative signature, hidden-field and ambiguous-embedding cases.
51. Preserve native case-sensitive route identity before convenience matching.
    An exact /case lookup must not select /Case. If a fallback matches more than
    one route, require explicit selection rather than silently taking graph order.
52. SQL index coverage depends on constrained values, not just column counts.
    Repeated FK columns can share an index slot; repeated index slots must each
    have compatible comparison semantics. Partial-index metadata does not prove
    its predicate applies: report uncertainty when a compatible partial index
    might serve the lookup instead of asserting that no index exists.
53. Flattening payload metadata must not overwrite canonical graph identity.
    A schedule may have payload type=command while its graph kind is schedule.
    Use the same conversion for full and tab graphs, and test an actual native
    snapshot through layout and filters rather than only synthetic fixtures.
54. Share selection and search state across composed viewer components. External
    inspector selection must update the canvas; navigation/history must clear both
    the input and delayed filter. Test the advertised search fields, including
    source paths and pasted whitespace, through the actual SVG view.
55. Git history outlives working-tree files. Authorize history through the selected
    snapshot path when the file has been deleted, while retaining membership,
    root confinement and replacement-symlink checks.
56. Native API callers and JSON transports can represent the same argument with
    different Go container types. A public graph tool should accept []string as
    well as decoded []any; invalid filters must fail rather than silently disable
    filtering. Test the direct API and transport contract together.
57. Passing evidence needs a valid event lifecycle. Require package starts and
    active test runs, and reject events after completion. Track exact package
    identity independently of concatenated test names: a no-test lib package and
    a tested lib.test package are both valid. Exercise guards with actual native
    logs as well as damaged synthetic streams, including under Python -O.

58. End a porting audit with a fresh official scaffold and a small independently
    executed application, not only extensions to existing analyzer fixtures.
    Preserve scaffold provenance and distinguish app routes from framework-owned
    runtime endpoints. Compare native inventories and observable side effects.
    Captured-value uncertainty must not erase declaration-based static type
    identity: a model mutated by pointer remains the same model type. Keep direct
    function/interface dispatch uncertain, and test the composed transaction path.


59. Readable viewer links can be aliases over stable internal tab IDs. Reserve
    legacy IDs before assigning aliases, disambiguate normalized labels without
    depending on manifest order, and retain legacy resolution. Test real App and
    History API composition: direct load/refresh must not push an extra entry,
    and returning to an empty or unknown selection must clear loaded graph state.
    The same small TypeScript adapter and navigation contracts now serve both ports.
