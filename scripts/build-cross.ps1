# Multi-platform cross-build for gotunnel-server and gotunnel-client (PowerShell).
# Requires: Go 1.21+ on PATH.
#
# Usage:
#   .\scripts\build-cross.ps1
#   $env:VERSION='v1.0.0'; $env:OUT='dist\cross'; .\scripts\build-cross.ps1

$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

$Version = 'dev'
if ($env:VERSION) {
    $Version = $env:VERSION
}
elseif (Get-Command git -ErrorAction SilentlyContinue) {
    $g = git describe --tags --always --dirty 2>$null
    if ($LASTEXITCODE -eq 0 -and $g) { $Version = $g }
}

$OutRel = if ($env:OUT) { $env:OUT } else { 'dist/cross' }
$Out = [System.IO.Path]::GetFullPath((Join-Path $Root $OutRel))
New-Item -ItemType Directory -Force -Path $Out | Out-Null

$Ldflags = "-s -w -X main.version=$Version"
$Platforms = @(
    @{ OS = 'linux';   Arch = 'amd64' },
    @{ OS = 'linux';   Arch = 'arm64' },
    @{ OS = 'darwin';  Arch = 'amd64' },
    @{ OS = 'darwin';  Arch = 'arm64' },
    @{ OS = 'windows'; Arch = 'amd64' },
    @{ OS = 'windows'; Arch = 'arm64' }
)

Write-Host "version=$Version output=$Out"

foreach ($p in $Platforms) {
    $goos = $p.OS
    $goarch = $p.Arch
    $ext = if ($goos -eq 'windows') { '.exe' } else { '' }

    $serverOut = Join-Path $Out "gotunnel-server_${goos}_${goarch}${ext}"
    $clientOut = Join-Path $Out "gotunnel-client_${goos}_${goarch}${ext}"

    Write-Host "==> server $goos/$goarch"
    $env:CGO_ENABLED = '0'
    $env:GOOS = $goos
    $env:GOARCH = $goarch
    & go build -trimpath -ldflags $Ldflags -o $serverOut ./cmd/server
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    Write-Host "==> client $goos/$goarch"
    & go build -trimpath -ldflags $Ldflags -o $clientOut ./cmd/client
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

foreach ($k in @('GOOS', 'GOARCH', 'CGO_ENABLED')) {
    Remove-Item "Env:$k" -ErrorAction SilentlyContinue
}
Write-Host "done: $Out"
