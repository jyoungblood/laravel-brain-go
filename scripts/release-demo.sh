#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
source "$root/scripts/go-env.sh"
cd "$root"
exec go run ./cmd/laravel-brain serve --project "$root/fixtures/release-app" --store "$root/artifacts/release-demo.json" --port "${BRAIN_DEMO_PORT:-5175}" --watch
