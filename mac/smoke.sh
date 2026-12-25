#!/bin/bash
# Opens the built app, checks that the kit answers, then ends it and checks the kit has stopped too.
set -euo pipefail
cd "$(dirname "$0")/.."
data="$(mktemp -d)"
export PARTICIPANTS_DATA="$data" PARTICIPANTS_ADDR=127.0.0.1:18321
"$(cat dist/app-path)/Contents/MacOS/ResearchParticipants" &
pid=$!
answers() { curl -fsS http://127.0.0.1:18321/healthz >/dev/null 2>&1; }
for _ in $(seq 60); do answers && break; sleep 0.5; done
answers || { echo "the app did not start the kit"; exit 1; }
sleep 3
if [ -n "${1:-}" ]; then screencapture -x "$1" || true; fi
# Even a forced quit must not leave the server running.
kill -9 $pid
for _ in $(seq 20); do answers || { echo "started and stopped"; exit 0; }; sleep 0.5; done
echo "the kit kept running after the app was killed"; exit 1
