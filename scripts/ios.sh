#!/bin/bash
# Local iOS builds and UI tests, one at a time per machine.
#
#   scripts/ios.sh build                     compile the app and its tests
#   scripts/ios.sh ui <test> [<test>...]     build, then run these UI tests
#   scripts/ios.sh ui --no-build <test>...   rerun without rebuilding
#   scripts/ios.sh stop                      shut down the test simulator
#
# Every worktree shares one lock and one simulator ("Toro Tests"), so parallel
# agents queue instead of overloading the Mac or killing each other's app.
# The lock frees itself when the run and everything it started have ended.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CACHES="$HOME/Library/Caches"
LOCK="$CACHES/toro-ios.lock"
SIM_NAME="Toro Tests"
# Stays inside ios/, where DerivedData/ is already ignored by git.
DERIVED="$ROOT/ios/DerivedData"

usage() { sed -n '2,12s/^# \{0,1\}//p' "$0"; exit 64; }

COMMAND="${1:-}"
case "$COMMAND" in
  build|stop) [ $# -eq 1 ] || usage ;;
  ui) [ $# -ge 2 ] && [ "${*: -1}" != "--no-build" ] || usage ;;
  *) usage ;;
esac

# xcodebuild inherits descriptor 9, so the lock outlives a killed script until
# the build it started has really ended.
mkdir -p "$CACHES"
exec 9>> "$LOCK"
if ! /usr/bin/lockf -s -t 0 9; then
  echo "Queued behind: $(cat "$LOCK.owner" 2>/dev/null || echo 'another run')" >&2
  /usr/bin/lockf 9
fi
echo "$COMMAND in $ROOT (pid $$)" > "$LOCK.owner"

# Prints the shared simulator's UDID, creating it on the newest iOS runtime.
simulator() {
  local id runtime type
  id=$(xcrun simctl list devices available -j | python3 -c '
import json, sys
for devices in json.load(sys.stdin)["devices"].values():
    for d in devices:
        if d["name"] == sys.argv[1]:
            print(d["udid"]); sys.exit()
' "$SIM_NAME")
  if [ -z "$id" ]; then
    read -r runtime type < <(xcrun simctl list runtimes available -j | python3 -c '
import json, sys
ios = [r for r in json.load(sys.stdin)["runtimes"] if r.get("platform") == "iOS"]
r = max(ios, key=lambda r: [int(p) for p in r["version"].split(".")])
phones = [d for d in r["supportedDeviceTypes"] if d["productFamily"] == "iPhone"]
print(r["identifier"], phones[-1]["identifier"])
')
    id=$(xcrun simctl create "$SIM_NAME" "$type" "$runtime")
  fi
  echo "$id"
}

run_xcodebuild() {
  xcodebuild "$@" \
    -project "$ROOT/ios/Toro.xcodeproj" -scheme Toro \
    -derivedDataPath "$DERIVED" -destination "id=$SIM_ID"
}

SIM_ID=$(simulator)

if [ "$COMMAND" = stop ]; then
  xcrun simctl shutdown "$SIM_ID" 2>/dev/null || true
  exit
fi

shift
if [ "${1:-}" = "--no-build" ]; then
  shift
else
  xcodegen generate --quiet --spec "$ROOT/ios/project.yml"
  mkdir -p "$DERIVED"
  # -quiet prints a stray "error:" on cached builds, so keep the log in a file.
  if ! run_xcodebuild build-for-testing \
    COMPILATION_CACHE_ENABLE_CACHING=YES \
    COMPILATION_CACHE_CAS_PATH="$CACHES/toro-xcode-cas" \
    CODE_SIGNING_ALLOWED=NO COMPILER_INDEX_STORE_ENABLE=NO > "$DERIVED/build.log" 2>&1
  then
    grep -E 'error:|BUILD FAILED' "$DERIVED/build.log" >&2 || tail -20 "$DERIVED/build.log" >&2
    echo "Build failed. Full log: $DERIVED/build.log" >&2
    exit 65
  fi
  echo "Build succeeded."
fi
[ "$COMMAND" = ui ] || exit 0

ONLY=()
for test in "$@"; do
  ONLY+=("-only-testing:ToroAppUITests/ToroAppUITests/$test")
done
xcrun simctl bootstatus "$SIM_ID" -b > /dev/null
run_xcodebuild test-without-building "${ONLY[@]}"
