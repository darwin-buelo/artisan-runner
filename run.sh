#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

# Ensure the manifest resource exists for `go run` builds on Windows.
goos="$(go env GOOS 2>/dev/null || true)"
uname_s="$(uname -s 2>/dev/null || true)"
is_windows=false
if [[ "$goos" == "windows" || "$uname_s" == MINGW* || "$uname_s" == MSYS* || "$uname_s" == CYGWIN* ]]; then
  is_windows=true
fi

if [[ "$is_windows" == true ]]; then
  rsrc_cmd=""
  if command -v rsrc >/dev/null 2>&1; then
    rsrc_cmd="rsrc"
  else
    go install github.com/akavel/rsrc@latest
    rsrc_cmd="$(go env GOPATH)/bin/rsrc"
    if [[ -f "${rsrc_cmd}.exe" ]]; then
      rsrc_cmd="${rsrc_cmd}.exe"
    fi
  fi
  "$rsrc_cmd" -manifest artisan-runner.manifest -ico assets/artisan-runner.ico -o rsrc.syso
fi

go run .

