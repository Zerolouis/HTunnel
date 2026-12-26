# Build Windows x64 htunnel.exe and its companion daemon. No machine-wide changes.
param([switch]$Integration)
$ErrorActionPreference = 'Stop'
$base = Split-Path -Parent $PSScriptRoot
Push-Location $base
try {
    $env:CGO_ENABLED = '0'
    if (Test-Path -LiteralPath '.tools/go/bin/go.exe') {
        $env:PATH = "$base\.tools\go\bin;$env:PATH"
        $env:GOPATH = "$base\.tools\gopath"
        $env:GOCACHE = "$base\.tools\gocache"
        $env:GOENV = 'off'
        $env:GOTOOLCHAIN = 'local'
    }
    New-Item -ItemType Directory -Force -Path dist/cli | Out-Null
    Push-Location client
    try {
        go mod verify
        if ($LASTEXITCODE) { throw 'Module verification failed' }
        go test -timeout 30s -count=1 ./...
        if ($LASTEXITCODE) { throw 'Go tests failed' }
        go vet ./...
        if ($LASTEXITCODE) { throw 'go vet failed' }
        go build -trimpath -o ../dist/cli/htunnel.exe ./cmd/htunnelctl
        if ($LASTEXITCODE) { throw 'CLI build failed' }
        go build -trimpath -o ../dist/cli/htunneld.exe ./cmd/htunneld
        if ($LASTEXITCODE) { throw 'Daemon build failed' }
    } finally { Pop-Location }
    if ($Integration) {
        python -u tests/r3.py
        if ($LASTEXITCODE) { throw 'Integration tests failed' }
        python -u tests/r3_auto.py
        if ($LASTEXITCODE) { throw 'Automatic startup tests failed' }
    }
} finally { Pop-Location }
