# Windows x64. Build probes and the standalone CLI, never the Alpha server.
$ErrorActionPreference = 'Stop'
$env:DOTNET_GENERATE_ASPNET_CERTIFICATE = 'false'
$env:DOTNET_CLI_TELEMETRY_OPTOUT = '1'
$env:CGO_ENABLED = '0'
$base = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Push-Location $base
try {
    if (Test-Path -LiteralPath '.tools/go/bin/go.exe') {
        $env:PATH = "$base\.tools\go\bin;$env:PATH"
        $env:GOPATH = "$base\.tools\gopath"
        $env:GOCACHE = "$base\.tools\gocache"
        $env:GOENV = 'off'
        $env:GOTOOLCHAIN = 'local'
    }
    New-Item -ItemType Directory -Force -Path dist/r1/probe | Out-Null
    Push-Location client
    try {
        go mod verify
        if ($LASTEXITCODE) { throw 'go mod verify failed' }
        go test -count=1 ./...
        if ($LASTEXITCODE) { throw 'Go tests failed' }
        go vet ./...
        if ($LASTEXITCODE) { throw 'go vet failed' }
        foreach ($app in 'htunnel','htunneld') {
            go build -trimpath -o "../dist/r1/$app.exe" "./cmd/$app"
            if ($LASTEXITCODE) { throw "Build failed for $app" }
        }
    } finally { Pop-Location }

    $jna = Get-ChildItem -Path .tools/gradle-home/caches -Recurse -Filter jna-5.19.1.jar -ErrorAction SilentlyContinue | Select-Object -First 1 -ExpandProperty FullName
    if (!$jna) {
        $jna = "$base\dist\r1\jna-5.19.1.jar"
        if (!(Test-Path -LiteralPath $jna)) {
            curl.exe -fsSL --max-time 60 https://repo.maven.apache.org/maven2/net/java/dev/jna/jna/5.19.1/jna-5.19.1.jar -o $jna
            if ($LASTEXITCODE) { throw 'JNA download failed' }
        }
    }
    if ((Get-FileHash -LiteralPath $jna).Hash -ne '4FB141DD8EF6B0585FFCEEA4BC49602FBC6312FA977E2C488794EA3E6AAFECAE') { throw 'Unexpected JNA file' }
    javac --release 17 -encoding UTF-8 -cp "$jna;dist/v1/gson-2.15.0.jar" -d dist/r1/probe docs/protocol/probes/java/PipeProbe.java
    if ($LASTEXITCODE) { throw 'Java probe build failed' }
    dotnet build docs/protocol/probes/dotnet -c Release -o dist/r1/probe --nologo
    if ($LASTEXITCODE) { throw 'C# probe build failed' }
    python tests/legacy/r0.py
    if ($LASTEXITCODE) { throw 'IPC verification failed' }
    python tests/r1.py
    if ($LASTEXITCODE) { throw 'V1 verification failed' }
} finally { Pop-Location }
