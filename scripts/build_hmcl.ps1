param([switch]$Offline)
$ErrorActionPreference = 'Stop'
$base = Split-Path -Parent $PSScriptRoot
Push-Location $base
try {
    $env:PYTHONUTF8 = '1'
    $env:CGO_ENABLED = '0'
    if (Test-Path -LiteralPath '.tools/go/bin/go.exe') {
        $env:PATH = "$base\.tools\go\bin;$env:PATH"
        $env:GOPATH = "$base\.tools\gopath"
        $env:GOCACHE = "$base\.tools\gocache"
        $env:GOENV = 'off'
        $env:GOTOOLCHAIN = 'local'
    }
    if (!(Test-Path HMCL/HMCLTunnel/build.gradle.kts)) { throw 'Check out the separate HTunnel launcher fork under HMCL/ first.' }
    $launcher = "$base\dist\hmcl"
    New-Item -ItemType Directory -Force $launcher | Out-Null
    go -C client build -trimpath -o "$launcher\htunneld.exe" ./cmd/htunneld
    if ($LASTEXITCODE) { throw 'Daemon build failed' }
    $env:GRADLE_USER_HOME = "$base\.tools\gradle-home"
    $env:VERSION_ROOT = '3.18.HTunnel'
    $bundle = Join-Path $launcher 'bundle'
    New-Item -ItemType Directory -Force "$bundle\licenses" | Out-Null
    Copy-Item -LiteralPath "$launcher\htunneld.exe" -Destination $bundle
    (Get-FileHash "$bundle\htunneld.exe" -Algorithm SHA256).Hash.ToLowerInvariant() |
        Set-Content "$bundle\htunneld.sha256" -Encoding ASCII
    Copy-Item -LiteralPath "$(go env GOROOT)\LICENSE" -Destination "$bundle\licenses\Go.txt"
    foreach ($module in @('github.com/Microsoft/go-winio', 'golang.org/x/crypto', 'golang.org/x/sys')) {
        $dir = go -C client list -m -f '{{.Dir}}' $module
        if ($LASTEXITCODE) { throw "Missing Go dependency: $module" }
        Copy-Item -Force -LiteralPath "$dir\LICENSE" -Destination "$bundle\licenses\$(Split-Path $dir -Leaf).txt"
    }
    Copy-Item -LiteralPath HMCL/LICENSE -Destination "$bundle\licenses\HMCL.txt"
    $env:HTUNNEL_BUNDLE_DIR = $bundle
    Push-Location HMCL
    try {
        $options = @(':HMCL:makeExecutables')
        if ($Offline) { $options += '--offline' }
        .\gradlew.bat @options
        if ($LASTEXITCODE) { throw 'HMCL build failed' }
        $jar = @(Get-ChildItem HMCL/build/libs -Filter 'HMCL-3.18.HTunnel*.jar')
        if ($jar.Count -ne 1) { throw 'Expected a single launcher JAR' }
        Copy-Item -LiteralPath $jar[0].FullName -Destination "$launcher\HMCL-HTunnel.jar"
        Copy-Item -LiteralPath ([IO.Path]::ChangeExtension($jar[0].FullName, 'exe')) -Destination "$launcher\HMCL-HTunnel.exe"
    } finally {
        Pop-Location
        Remove-Item Env:HTUNNEL_BUNDLE_DIR
    }
    python scripts/package_hmcl.py
    if ($LASTEXITCODE) { throw 'HMCL packaging failed' }
} finally { Pop-Location }
