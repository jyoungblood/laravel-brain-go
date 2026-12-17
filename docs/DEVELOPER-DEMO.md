# Developer demo and verification

Brain is a local development tool. Native integration is opt-in through the
`braindev` build tag; see the [development-only setup](USAGE.md#optional-native-laravel-integration).

## Try the demo

From a repository checkout, with Go 1.27 or newer. No Node, PHP, database or application setup is needed.

```sh
./scripts/demo.sh
```

Open **http://127.0.0.1:5175/_laravel-brain/**. The demo uses a bundled Laravel Go fixture. Explore its routes, models and lifecycle graph; select a node to inspect its source. Stop with Ctrl+C.

## Verify the package

```sh
./scripts/verify.sh
```

This checks formatting, vet, Go race tests, native fixtures, the viewer, package smoke tests, MCP and original-case acceptance. It needs Go, Node/npm and Python 3. The [verification guide](VERIFICATION.md) covers optional live-database and pinned PHP reference checks.

Tests, demo scripts and fixtures stay together in this repository. The fixtures have no Brain dependency; the standalone executable scans them without running the application.

## Use your own project

```sh
go install ./cmd/laravel-brain
laravel-brain serve --project /absolute/path/to/go-app --watch
```

The viewer assets are bundled. Scanning reads source; it does not compile or run the target application. Runtime-selected values and unsupported reflection remain uncertain. Graphs use local JSON snapshots; no database is required.

Select a project containing `go.mod`. Framework compatibility checks cover Laravel Go 0.2.0, 0.3.0 and 0.4.0.

| Next step | Guide |
| --- | --- |
| CLI, native integration, MCP or database metadata | [Usage](USAGE.md) |
| Supported behavior and exclusions | [Framework support](FRAMEWORK.md) |
| Make a change or prepare a release | [Contributing](../CONTRIBUTING.md) |
| Architecture and lessons for future ports | [Porting findings](POLYFORGE-FINDINGS.md) |
