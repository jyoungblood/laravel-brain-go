# Laravel Go integration fixture

A small real Laravel Go v0.2.0 application. All backend packages compile against the pinned framework; no fake framework stubs are used. `go test -race ./...` runs isolated SQLite integration tests. It does not need the Laravel installer, Node, a running application, or an external database.

To run manually: copy `.env.example` to `.env`, create `storage`, run `go run . migrate`, then `go run .`. Never use its example key for real data. The Inertia page is a scanner fixture and protocol-tested; it has no separate application frontend build.
