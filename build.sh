#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"
mkdir -p dist

ext=""
goos="$(go env GOOS 2>/dev/null || true)"
uname_s="$(uname -s 2>/dev/null || true)"
if [[ "$goos" == "windows" || "$uname_s" == MINGW* || "$uname_s" == MSYS* || "$uname_s" == CYGWIN* ]]; then
  ext=".exe"
fi

if [[ "$ext" == ".exe" ]]; then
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

ldflags="-s -w"
if [[ "$ext" == ".exe" ]]; then
  ldflags="$ldflags -H=windowsgui"
fi

go build -trimpath -ldflags "$ldflags" -o "dist/artisan-runner${ext}" ./

echo "Built: tools/artisan-runner/dist/artisan-runner${ext}"