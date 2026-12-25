#!/bin/bash
# Builds "Research Participants.app" and a zip of it. Run on a Mac: mac/build.sh 0.1.0
# Set EXTRA_LDFLAGS to change what the program is linked with; only tests need it.
# Set SIGN_IDENTITY to a Developer ID to sign for distribution; the default signs for local use.
set -euo pipefail
cd "$(dirname "$0")/.."
version="${1:?give a version, for example 0.1.0}"
mkdir -p dist
work="$(mktemp -d dist/build.XXXXXX)"
app="$work/Research Participants.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$work/icon.iconset"

for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version ${EXTRA_LDFLAGS:-}" -o "$work/participants-$arch" ./cmd/participants
done
lipo -create -output "$app/Contents/MacOS/participants" "$work/participants-arm64" "$work/participants-amd64"
for arch in arm64 x86_64; do
  swiftc -O -target "$arch-apple-macos13" -o "$work/app-$arch" mac/main.swift
done
lipo -create -output "$app/Contents/MacOS/ResearchParticipants" "$work/app-arm64" "$work/app-x86_64"

for size in 16 32 128 256 512; do
  sips -z $size $size mac/icon.png --out "$work/icon.iconset/icon_${size}x${size}.png" >/dev/null
  sips -z $((size * 2)) $((size * 2)) mac/icon.png --out "$work/icon.iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns -o "$app/Contents/Resources/icon.icns" "$work/icon.iconset"
cp LICENSE THIRD_PARTY.md "$app/Contents/Resources/"
sed "s/VERSION/$version/g" mac/Info.plist > "$app/Contents/Info.plist"

identity="${SIGN_IDENTITY:--}"
flags=(--force --sign "$identity")
if [ "$identity" != "-" ]; then flags+=(--options runtime --timestamp); fi
codesign "${flags[@]}" "$app/Contents/MacOS/participants"
codesign "${flags[@]}" "$app"
codesign --verify --deep --strict "$app"
ditto -c -k --keepParent "$app" "dist/Research-Participants-$version-mac.zip"
echo "$app" > dist/app-path
echo "Built dist/Research-Participants-$version-mac.zip"
