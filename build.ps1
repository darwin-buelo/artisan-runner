$ErrorActionPreference = 'Stop'

$here = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $here

New-Item -ItemType Directory -Force -Path dist | Out-Null

if (-not (Get-Command rsrc -ErrorAction SilentlyContinue)) {
  go install github.com/akavel/rsrc@latest
}

# Generate Windows resources (manifest) so Win32 common controls v6 are enabled.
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

go build -trimpath -ldflags "-s -w -H=windowsgui" -o (Join-Path dist 'artisan-runner.exe') .

Write-Host "Built: tools/artisan-runner/dist/artisan-runner.exe"