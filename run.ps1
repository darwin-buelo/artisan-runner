$ErrorActionPreference = 'Stop'

$here = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $here

if (-not (Get-Command rsrc -ErrorAction SilentlyContinue)) {
  go install github.com/akavel/rsrc@latest
}

# Ensure the manifest resource exists for `go run` builds.
$rsrc = (Get-Command rsrc -ErrorAction SilentlyContinue)
if (-not $rsrc) {
  $gopath = (go env GOPATH)
  $rsrcPath = Join-Path $gopath 'bin\rsrc.exe'
  if (-not (Test-Path $rsrcPath)) {
    throw "rsrc not found at $rsrcPath"
  }
  & $rsrcPath -manifest artisan-runner.manifest -ico assets\\artisan-runner.ico -o rsrc.syso
} else {
  rsrc -manifest artisan-runner.manifest -ico assets\\artisan-runner.ico -o rsrc.syso
}

go run .

