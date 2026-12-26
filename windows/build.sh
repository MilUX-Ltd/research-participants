#!/bin/bash
# Builds the Windows download. It runs on any system: windows/build.sh 0.1.0
# "Research Participants.exe" is what people double-click. participants.exe is the
# same program for typing commands.
set -euo pipefail
cd "$(dirname "$0")/.."
version="${1:?give a version, for example 0.1.0}"
mkdir -p dist
work="$(mktemp -d dist/windows.XXXXXX)"
# The icon, the version and the manifest go in a file that only Windows builds use.
trap 'rm -f cmd/participants/rsrc_windows_amd64.syso' EXIT
go run github.com/tc-hib/go-winres@v0.3.3 make --in windows/winres.json --arch amd64 --out cmd/participants/rsrc --file-version "$version.0" --product-version "$version.0"

build() { CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$version $1" -o "$work/$2" ./cmd/participants; }
build "" participants.exe
build "-H windowsgui -X main.window=yes" "Research Participants.exe"
# Notepad understands these as they are.
cp LICENSE "$work/Licence.txt"
cp THIRD_PARTY.md "$work/Third-party software.txt"

zip="Research-Participants-$version-windows.zip"
rm -f "dist/$zip"
if command -v zip >/dev/null; then (cd "$work" && zip -qr "../$zip" .); else (cd "$work" && 7z a -bso0 "../$zip" ./*); fi
echo "Built dist/$zip"
