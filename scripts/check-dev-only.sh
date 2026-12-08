#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
source "$root/scripts/go-env.sh"
results=""
if [[ "${1:-}" == --results && -n "${2:-}" && "$#" == 2 ]]; then
 results="$2"
 mkdir -p "$results"
 results="$(cd "$results" && pwd)"
elif [[ "$#" != 0 ]]; then
 printf '%s\n' 'Usage: check-dev-only.sh [--results DIRECTORY]' >&2
 exit 2
else
 results="$(mktemp -d)"
 trap 'rm -rf "$results"' EXIT
fi
(
 cd "$root/integration/laravel"
 go test -race -count=1 -json ./... > "$results/integration-disabled-tests.jsonl"
 go test -race -count=1 -tags braindev -json ./... > "$results/integration-tests.jsonl"
 python3 "$root/scripts/go_test_results.py" "$results/integration-disabled-tests.jsonl"
 python3 "$root/scripts/go_test_results.py" "$results/integration-tests.jsonl"
 go vet -tags braindev ./...
)
(
 cd "$root/integration/laravel/testdata/app"
 if go list -deps . | grep 'github.com/jyoungblood/laravel-brain-go' >/dev/null; then
  printf '%s\n' 'FAIL: ordinary app build includes Brain' >&2
  exit 1
 fi
 go list -deps -tags braindev . | grep 'github.com/jyoungblood/laravel-brain-go/scanner' >/dev/null
 build_dir="$(mktemp -d)"
 trap 'rm -rf "$build_dir"' EXIT
 go build -o "$build_dir/app" .
 go build -tags braindev -o "$build_dir/app-dev" .
)
printf '%s\n' 'PASS: development integration checked; ordinary app excludes Brain.'
