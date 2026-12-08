#!/usr/bin/env bash
# One entry point for the maintained implementation and pinned-case acceptance gates.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
source scripts/go-env.sh
allow_pending=false
case "${1:-}" in
  ""|--full) ;;
  --implementation-only) allow_pending=true ;;
  *) printf '%s\n' 'Usage: ./scripts/verify.sh [--full|--implementation-only]' >&2; exit 2 ;;
esac
mkdir -p artifacts
printf '%s\n' 'Checking verification gates with negative evidence…'
python3 scripts/test_verification_gates.py
printf '%s\n' 'Checking Go formatting and vet…'
formatting="$(find . -type d \( -name .git -o -name .tools -o -name node_modules \) -prune -o -type f -name '*.go' -print0 | xargs -0 gofmt -l)"
if [[ -n "$formatting" ]]; then printf '%s\n' "$formatting" >&2; exit 1; fi
go vet ./...
printf '%s\n' 'Running Go tests with race detection…'
go test -race -count=1 -json ./... > artifacts/go-tests.jsonl
python3 scripts/go_test_results.py artifacts/go-tests.jsonl
printf '%s\n' 'Checking real framework fixtures and development-only integration…'
(cd fixtures/laravel && go vet ./... && go test -race -count=1 -json ./...) > artifacts/framework-tests.jsonl
python3 scripts/go_test_results.py artifacts/framework-tests.jsonl
(cd fixtures/paired && go vet ./... && go test ./...)
./scripts/check-dev-only.sh --results "$root/artifacts"
printf '%s\n' 'Building the viewer and checking native graph rendering…'
(cd frontend && npm ci --ignore-scripts && npm run build)
go build -trimpath -o artifacts/laravel-brain ./cmd/laravel-brain
artifacts/laravel-brain scan --full --project fixtures/laravel --store artifacts/lifecycle.json
artifacts/laravel-brain scan --full --project fixtures/paired --store artifacts/paired.json
(cd frontend && npm test -- --reporter=default --reporter=json --outputFile="$root/artifacts/frontend-tests.json")
python3 scripts/check-ui-fidelity.py
python3 scripts/compare-oracle.py
printf '%s\n' 'Checking the standalone package outside the checkout…'
python3 scripts/smoke-package.py artifacts/laravel-brain
printf '%s\n' 'Checking MCP with the official SDK…'
(cd scripts/mcp-client && npm ci --ignore-scripts)
node scripts/mcp-client/verify.mjs artifacts/laravel-brain
node scripts/mcp-client/verify.mjs artifacts/laravel-brain --http
printf '%s\n' 'Checking the fresh CLI scaffold against native execution…'
./scripts/verify-release.sh artifacts/laravel-brain
if [[ -n "${BRAIN_UPSTREAM_PATH:-}" ]]; then
  [[ "$(git -C "$BRAIN_UPSTREAM_PATH" rev-parse HEAD)" == 07df09a40269db5bdac7ec242141bb825eae4e51 ]]
  python3 scripts/check-parity.py --upstream "$BRAIN_UPSTREAM_PATH" --require-complete
  php_bin="${BRAIN_UPSTREAM_PHP:-php}"
  (cd "$BRAIN_UPSTREAM_PATH" && "$php_bin" vendor/bin/pest --compact)
  "$php_bin" scripts/upstream-oracle.php "$BRAIN_UPSTREAM_PATH" artifacts/upstream-lifecycle.json
  python3 scripts/compare-oracle.py --php artifacts/upstream-lifecycle.json
fi
printf '%s\n' 'Checking original test-case acceptance…'
if "$allow_pending"; then
  python3 scripts/check-parity.py --test-results artifacts/go-tests.jsonl
  printf '%s\n' 'Implementation checks passed. This mode does not certify the pending parity audit.'
else
  python3 scripts/check-parity.py --test-results artifacts/go-tests.jsonl --require-complete
  python3 scripts/check-acceptance.py --results go=artifacts/go-tests.jsonl --results framework=artifacts/framework-tests.jsonl --results release=artifacts/release-tests.jsonl --results integration=artifacts/integration-tests.jsonl --results integration-disabled=artifacts/integration-disabled-tests.jsonl --vitest-results frontend=artifacts/frontend-tests.json
  printf '%s\n' 'PASS: maintained checks, original-case mappings and independent regression acceptance passed.'
fi
