# Native view analysis

Laravel Go v0.2.0 uses Go `html/template`, not Blade. Brain parses template syntax with the standard library, without evaluating functions. It follows `template`, layout blocks and `define`, and Laravel's literal `render` helper. It descends through conditionals and loops, deduplicates shared children, terminates cycles, and reports missing/dynamic/invalid targets. Missing includes do not create invented dependencies. Only rendered views seed composition; unused template files do not produce graph nodes.

The default root is `resources/views`. Explicit `laravel.Options.Views` uses the selected embedded filesystem instead. `scanner.Options.ViewDirectories` accepts project-relative glob roots for custom layouts. A view present in multiple configured roots is unresolved with an ambiguity diagnostic. Package views use explicit `(*laravel.Registrar).Views(namespace, files)` registrations. Filesystem declarations can span files and local packages, use aliases, helper returns, and nested `fs.Sub` calls. Application `vendor/<namespace>` overrides take precedence within the selected view roots. Roots and package sources must be inside the scan target; arbitrary filesystem providers and downloaded dependency source are not executed or guessed.

PHP module-folder naming, vendor-prefixed namespace guessing, unknown namespace fallback, Blade `<x-*>` folder-index alternatives, and Blade directives have no direct native API. Go components name an actual template (e.g. `components.menu.index`); namespace resolution uses the exact registered name. Blade syntax is not interpreted as Go templates. These syntax-specific PHP tests are explicitly excluded rather than claiming support for nonexistent native conventions.

Go template names and custom roots are source metadata only. Directory traversal names are refused, source reads are bounded, external symlinks are not followed, and reads use the project-root filesystem boundary. Inertia resolves supported page extensions separately and never treats component source as a Go template.

References: pinned framework `docs/views.md` and `docs/templates.md`; native tests in `scanner/views_test.go`. These tests verify source extraction; the compiled Laravel fixture independently verifies actual `web.View`/Inertia behavior.

The pinned runtime renders `.html` through `web.View`/`view.Render`. Native
`mail.Message.View` uses the HTML registry; `TextView` uses a separate `.txt`
registry with distinct node IDs and include dependencies. A known nonempty `Text`
body suppresses `TextView`, matching the runtime. Flat dotted filenames and
nested directories share one logical name, so collisions remain unresolved.
Namespace overrides require an actual embedded package view. Embed glob patterns
are checked against source paths, including Go's hidden-file rules and `all:`.
Conditional assignments resolve only when every possible filesystem agrees;
different possible roots remain unresolved. The independent
compiled fixture test verifies layouts, inline `render`, namespace templates and
application override precedence against the real framework.

Scan, refresh fingerprinting and source access share the selected template inputs.
The source viewer returns the successful scan's captured contents so displayed
offsets stay consistent during invalid edits. Arbitrary `.txt` files are excluded.
