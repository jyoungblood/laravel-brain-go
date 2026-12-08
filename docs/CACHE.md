# Source cache boundaries

Go source identity is an import path plus a declared name. The scanner does not search for an arbitrary `Thing.php` basename with a caller-supplied directory precedence, and it has no PHP controller-prefix fallback. Root module declarations and explicit in-project replacement modules determine identity. `SourceDirectories` filters the source walk with project-relative patterns; it does not make PHP class filename prefixes.

Every scan walks the selected project tree once and resolves each source file once. Directory patterns are matched against that walk; there is no per-class filesystem glob expansion requiring the PHP static glob memo. New files appear on the next scan, while already published graphs remain immutable. A missing selected directory contributes no nodes.

`scanner.Cache` reuses immutable ASTs by SHA-256 content identity. The same cache serves repeated fresh analyzer runs; it is an explicit application-owned object rather than mutable package-global state. Separate roots and options remain isolated. Same-length changes with unchanged modification time trigger reparsing. Global symbol and semantic passes run on every scan so unchanged callers cannot retain stale callees. Tests inspect actual pointer reuse, parse counts, rendered source text and cold-build graph equivalence.

The optional scoped guard proves unchanged outgoing call signatures before accepting a scoped result. It still runs global semantic passes and reports `graphRecomputed: true`. This is syntax reuse and safe result reuse, not a claim that all semantic analysis is incremental.
