#!/bin/bash
# Updates a real app on a real Mac: installs 0.0.1, publishes a signed 0.0.2 on this
# computer, presses the button, and checks that 0.0.2 opened with the same data.
# The key is made here and thrown away.
set -euo pipefail
cd "$(dirname "$0")/.."
work="$(mktemp -d)"
port=18322 site=18323
pkg=github.com/milux-ltd/research-participants/internal/update
ssh-keygen -q -t ed25519 -N "" -C test -f "$work/key"
trust="-X '$pkg.publicKey=$(cat "$work/key.pub")' -X $pkg.releases=http://127.0.0.1:$site"
EXTRA_LDFLAGS="$trust" mac/build.sh 0.0.1
# Someone who owns the app, in a folder they may not change.
mkdir "$work/Applications" && ditto "$(cat dist/app-path)" "$work/Applications/Research Participants.app"
chmod 555 "$work/Applications"
app="$work/Applications/Research Participants.app"
EXTRA_LDFLAGS="$trust" mac/build.sh 0.0.2
mkdir -p "$work/site/latest/download" "$work/site/download/v0.0.2"
mv dist/Research-Participants-0.0.2-mac.zip "$work/site/download/v0.0.2/" && mv dist/Research-Participants-0.0.1-mac.zip "$work/"
UPDATE_SIGNING_KEY="$(cat "$work/key")" go run -ldflags "$trust" ./internal/update/sign 0.0.2 "$work/site/download/v0.0.2"
mv "$work/site/download/v0.0.2/"update-mac.json* "$work/site/latest/download/"
python3 -m http.server $site --bind 127.0.0.1 --directory "$work/site" >/dev/null 2>&1 &
web=$!
cleanup() { chmod 755 "$work/Applications"; kill $web 2>/dev/null || true; pkill -f "$work/Applications" || true; }
trap cleanup EXIT

inside() { defaults read "$app/Contents/Info" CFBundleShortVersionString; }
url="http://127.0.0.1:$port"
answers() { curl -fsS "$url/healthz" >/dev/null 2>&1; }
wait_for() { for _ in $(seq 120); do "$@" && return 0; sleep 0.5; done; echo "gave up waiting: $*"; exit 1; }
send() {
  curl -sS --fail-with-body -o "$work/page" -b "$work/jar" -c "$work/jar" -H "Origin: $url" -L "$@" && return 0
  echo "$1 was refused:"; sed -n '/role="alert"/p' "$work/page" | sed 's/<[^>]*>/ /g'; return 1
}
published() { curl -fsS "http://127.0.0.1:$site/latest/download/update-mac.json" >/dev/null 2>&1; }
wait_for published
spctl --status || true
# Opened the way a person opens it, so that macOS makes its usual checks.
open -n --env PARTICIPANTS_DATA="$work/data" --env PARTICIPANTS_ADDR=127.0.0.1:$port "$app"
wait_for answers
send "$url/setup" --data-urlencode "name=Ada" -d "email=ada@example.org" --data-urlencode "password=correct horse battery staple" --data-urlencode "again=correct horse battery staple"
send "$url/policy/controls" -d update_checks=on
send "$url/updates/look" -d now=1
send "$url/updates" && grep -q "Update to 0.0.2" "$work/page"
send "$url/updates/install" -d version=0.0.2 || true
updated() { [ "$(inside)" = 0.0.2 ]; }
wait_for updated
signed_in() { send "$url/settings" 2>/dev/null && send "$url/updates" && grep -q "You have version 0.0.2" "$work/page"; }
wait_for signed_in
codesign --verify --deep --strict "$app"
# The way back in, made by the bundled program as the app's menu makes it.
link="$(PARTICIPANTS_DATA="$work/data" PARTICIPANTS_ADDR=127.0.0.1:$port "$app/Contents/MacOS/participants" new-password | grep -o 'http://.*')"
send "$link" && grep -q "ada@example.org" "$work/page"
if xattr -r "$app" | grep -q com.apple.quarantine; then echo "the new app is quarantined"; exit 1; fi
one_left() { [ "$(pgrep -f "$work/Applications.*MacOS/ResearchParticipants" | wc -l | tr -d ' ')" = 1 ]; }
wait_for one_left
if [ -n "${1:-}" ]; then screencapture -x "$1" || true; fi
echo "updated from 0.0.1 to 0.0.2, reopened, and kept its data"
