#!/usr/bin/env bash
# Source this file from repository scripts. Never modifies the user's shell setup.
if ! command -v go >/dev/null 2>&1; then
  if [[ -x "$HOME/.laravel/go/bin/go" ]]; then
    export PATH="$HOME/.laravel/go/bin:$PATH"
  else
    printf '%s\n' 'Go 1.27 or newer is required: https://go.dev/dl/' >&2
    return 1 2>/dev/null || exit 1
  fi
fi
export GOCACHE="${GOCACHE:-${TMPDIR:-/tmp}/brain-go-cache/build}"
export GOMODCACHE="${GOMODCACHE:-${TMPDIR:-/tmp}/brain-go-cache/mod}"
