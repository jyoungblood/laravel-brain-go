# Contributing

Run `./scripts/verify.sh` before marking a change complete. During implementation,
`./scripts/verify.sh --implementation-only` runs the same implementation checks but
allows an unfinished original-case audit. It is not a completion certificate.

The backend uses native Go packages and standard syntax trees. Scans must never
execute the target application, a generator, a build command or a project script.
The pinned native fixtures compile independently against the actual framework.

Keep observable contracts stable: graph IDs, viewer metadata, transport responses,
unknown-value diagnostics and failure retention. Add focused behavior assertions,
including a negative case when inference can overreach. Preserve unknowns instead
of inventing runtime values. Separate structural associations from executable calls.

Every upstream case starts pending. Put reviewed mappings in the appropriate
`docs/dispositions-*.json`; covered cases need an executable Go test, exclusions
need native evidence. Run `python3 scripts/check-parity.py --write` to reconcile the
inventory. Never copy Rust coverage status or mark a nearby happy-path test as proof
of an unasserted case. Update the locked baseline only as a deliberate upstream change.

Frontend source is the original viewer with declared adaptations. Preserve attribution
and run `scripts/check-ui-fidelity.py` plus the real-node rendering tests after edits.
Browser acceptance is a human step for this project. Avoid unnecessary UI redesign.

Record reusable findings in the neighboring Polyforge repository's
`docs/research/laravel-brain-go-port.md`. Link concrete fixtures/tests and distinguish
portable package contracts from Go framework adapters and unsupported runtime behavior.
