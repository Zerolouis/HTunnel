# Windows server with embedded administration console.
param([switch]$SkipInstall)
$ErrorActionPreference = 'Stop'
$base = Split-Path -Parent $PSScriptRoot
Push-Location $base
try {
    if (Test-Path .tools/go/bin/go.exe) {
        $env:PATH = "$base\.tools\go\bin;$env:PATH"
        $env:GOPATH = "$base\.tools\gopath"
        $env:GOCACHE = "$base\.tools\gocache"
        $env:GOENV = 'off'
        $env:GOTOOLCHAIN = 'local'
    }
    if (!$SkipInstall) {
        npm.cmd --prefix server/admin ci --no-audit --no-fund
        if ($LASTEXITCODE) { throw 'Admin dependencies failed' }
    }
    npm.cmd --prefix server/admin run build
    if ($LASTEXITCODE -or !(Test-Path server/webdist/build/index.html)) { throw 'Admin build failed' }
    New-Item -ItemType Directory -Force dist/server | Out-Null
    go -C server test ./...
    if ($LASTEXITCODE) { throw 'Server tests failed' }
    go -C server build -trimpath -o ../dist/server/tunnelsrv.exe .
    if ($LASTEXITCODE) { throw 'Server build failed' }
} finally { Pop-Location }
