#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
source scripts/go-env.sh
mkdir -p artifacts
binary="${1:-$root/artifacts/laravel-brain-release}"
if [[ "$#" == 0 ]]; then
  go build -trimpath -o "$binary" ./cmd/laravel-brain
fi
binary="$(cd "$(dirname "$binary")" && pwd)/$(basename "$binary")"
rm -f artifacts/release-runtime.json
(
  cd fixtures/release-app
  go vet ./...
  BRAIN_RELEASE_RUNTIME="$root/artifacts/release-runtime.json" go test -race -count=1 -json ./... > "$root/artifacts/release-tests.jsonl"
  go list -deps . > "$root/artifacts/release-dependencies.txt"
)
if rg -q '^github.com/jyoungblood/laravel-brain-go(/|$)' artifacts/release-dependencies.txt; then
  printf '%s\n' 'FAIL: fresh application depends on Brain' >&2
  exit 1
fi
python3 scripts/go_test_results.py artifacts/release-tests.jsonl
"$binary" scan --full --project fixtures/release-app --store artifacts/release-snapshot.json
python3 scripts/compare-release.py artifacts/release-snapshot.json artifacts/release-runtime.json
python3 scripts/smoke-release.py "$binary"
printf '%s\n' 'PASS: fresh scaffold runtime, source comparison and standalone release checks.'
