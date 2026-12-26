#!/usr/bin/env bash
# Run from the Flutter project on the native target host.
set -euo pipefail
cd "$(dirname "$0")"
flutter pub get
build_helper() {
  CGO_ENABLED=0 go -C ../client build -trimpath -ldflags="-s -w" -o "$1" ./cmd/htunnel-ui
}
case "${1:-linux}" in
  linux)
    flutter build linux --release --no-pub
    for bundle in build/linux/*/release/bundle; do
      build_helper "$PWD/$bundle/htunnel-ui"
    done
    ;;
  macos)
    flutter build macos --release --no-pub
    app=build/macos/Build/Products/Release/htunnel.app
    helper="$app/Contents/MacOS/htunnel-ui"
    build_helper "$PWD/$helper"
    codesign --force --sign - --entitlements macos/helper.entitlements "$helper"
    codesign --force --sign - --entitlements macos/Runner/Release.entitlements "$app"
    codesign --verify --deep --strict "$app"
    ;;
  ios)
    mkdir -p ios/Frameworks
    sdk=$(xcrun --sdk iphoneos --show-sdk-path)
    CGO_ENABLED=1 GOOS=ios GOARCH=arm64 CC="$(xcrun --sdk iphoneos -f clang)" \
      CGO_CFLAGS="-isysroot $sdk -arch arm64 -miphoneos-version-min=15.0" \
      CGO_LDFLAGS="-isysroot $sdk -arch arm64 -miphoneos-version-min=15.0" \
      go -C ../client build -trimpath -buildmode=c-archive -o "$PWD/ios/Frameworks/libhtunnel.a" ./cmd/htunnel-mobile
    flutter build ios --release --no-codesign --no-pub
    ;;
  *) echo "Use linux, macos or ios" >&2; exit 2 ;;
esac
