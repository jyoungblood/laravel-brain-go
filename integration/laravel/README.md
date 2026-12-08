# Optional Laravel integration

The standalone CLI is the simplest development setup. This separate module is only needed to serve Brain inside a Laravel Go application.

Install the integration module from your application's directory:

```sh
go get github.com/jyoungblood/laravel-brain-go/integration/laravel@v0.1.0
```

Put its import plus `Options.Packages` entry in an application file marked `//go:build braindev`. Provide an untagged counterpart returning no development packages. The complete pattern is in `testdata/app`. Its local `replace` directives are only for this repository's tests; do not copy them into your application.

Run the application with `go run -tags braindev .`, `APP_ENV=local`, and a loopback `APP_URL` such as `http://127.0.0.1:8000`. Open `/_laravel-brain/`. Registration scans source with the active `braindev` tag; the viewer can explicitly rescan through its API. Add application-specific tags with `Options.BuildTags` when needed. The same selection applies to HTTP and MCP rescans and change fingerprints.

Ordinary builds contain no Brain code when the import is tagged as shown. Accidentally importing this module in an ordinary build still fails registration. Tagged builds refuse production/staging environments, non-loopback URLs and non-loopback clients. Do not put `braindev` in production build flags.

Verification: `../../scripts/check-dev-only.sh` from this directory. The check tests both variants and uses `go list -deps` on a real tiny application to prove that ordinary application builds exclude the scanner, viewer, and transports.
