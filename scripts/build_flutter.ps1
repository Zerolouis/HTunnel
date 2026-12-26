param([switch]$Android, [switch]$Offline, [switch]$NoWindows)
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
Push-Location $repo
try {
    if (Test-Path .tools/flutter/bin/flutter.bat) {
        $env:PATH = "$repo\.tools\flutter\bin;$env:PATH"
        $env:PUB_CACHE = "$repo\.tools\pub"
    }
    if (Test-Path .tools/go/bin/go.exe) {
        $env:PATH = "$repo\.tools\go\bin;$env:PATH"
        $env:GOPATH = "$repo\.tools\gopath"
        $env:GOCACHE = "$repo\.tools\gocache"
        $env:GOENV = 'off'
        $env:GOTOOLCHAIN = 'local'
    }
    $env:FLUTTER_SUPPRESS_ANALYTICS = 'true'
    $output = "$repo\release\flutter"
    New-Item -ItemType Directory -Force $output | Out-Null
    New-Item -ItemType Directory -Force dist/flutter | Out-Null
    Set-Location flutter_client
    $options = @()
    if ($Offline) { $options += '--offline' }
    flutter pub get @options
    if ($LASTEXITCODE) {
        # Hosts without Developer Mode can use local directory junctions.
        $plugins = Get-Content .flutter-plugins-dependencies -Raw | ConvertFrom-Json
        foreach ($platform in 'linux','windows') {
            $dir = "$platform/flutter/ephemeral/.plugin_symlinks"
            New-Item -ItemType Directory -Force $dir | Out-Null
            foreach ($plugin in $plugins.plugins.$platform) {
                $link = "$dir/$($plugin.name)"
                if (!(Test-Path -LiteralPath $link)) {
                    New-Item -ItemType Junction -Path $link -Target $plugin.path | Out-Null
                }
            }
        }
        flutter pub get @options
        if ($LASTEXITCODE) { throw 'pub get failed' }
    }
    flutter analyze --no-pub
    if ($LASTEXITCODE) { throw 'Dart analysis failed' }
    flutter test --no-pub
    if ($LASTEXITCODE) { throw 'Widget tests failed' }
    if (!$NoWindows) {
        flutter build windows --release --no-pub
        if ($LASTEXITCODE) { throw 'Windows build failed' }
        $env:CGO_ENABLED='0'
        $env:GOOS='windows'
        $env:GOARCH='amd64'
        go -C ../client build -trimpath -ldflags="-s -w" -o "$repo\dist\flutter\htunnel-ui.exe" ./cmd/htunnel-ui
        if ($LASTEXITCODE) { throw 'Windows control bridge failed' }
        go -C ../client build -trimpath -o "$repo\dist\flutter\htunneld.exe" ./cmd/htunneld
        if ($LASTEXITCODE) { throw 'Daemon build failed' }
        python ../scripts/package_flutter.py
        if ($LASTEXITCODE) { throw 'Windows packaging failed' }
    }
    if ($Android) {
        if (Test-Path "$repo\.tools\android\ndk") {
            $env:ANDROID_HOME="$repo\.tools\android"
            $env:ANDROID_SDK_ROOT=$env:ANDROID_HOME
        }
        $env:GOOS='android'
        $env:CGO_ENABLED='1'
        foreach ($arch in @('arm64-v8a,arm64,aarch64-linux-android','armeabi-v7a,arm,armv7a-linux-androideabi','x86_64,amd64,x86_64-linux-android')) {
            $abi,$goarch,$target = $arch.Split(',')
            $env:GOARCH=$goarch
            $env:GOARM='7'
            $env:CC="$env:ANDROID_HOME\ndk\28.2.13676358\toolchains\llvm\prebuilt\windows-x86_64\bin\$($target)24-clang.cmd"
            go -C ../client build -trimpath -ldflags="-s -w" -buildmode=c-shared -o "$repo\flutter_client\android\app\src\main\jniLibs\$abi\libhtunnel.so" ./cmd/htunnel-mobile
            if ($LASTEXITCODE) { throw "Android native build failed for $abi" }
        }
        flutter build apk --release --split-per-abi --no-pub
        if ($LASTEXITCODE) { throw 'Android build failed' }
        python ../scripts/package_flutter.py --android
        if ($LASTEXITCODE) { throw 'Android packaging failed' }
    }
} finally { Pop-Location }
