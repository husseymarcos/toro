#!/bin/bash
# Lists Xcode DerivedData folders whose Toro checkout no longer exists.
# Deletes them only with --delete.
set -euo pipefail

DERIVED="$HOME/Library/Developer/Xcode/DerivedData"
case "${1:-}" in
  ''|--delete) ;;
  *) echo "usage: $0 [--delete]" >&2; exit 64 ;;
esac

for dir in "$DERIVED"/Toro-*/; do
  # Without a recorded project path we cannot tell whose folder it is.
  project=$(plutil -extract WorkspacePath raw "$dir/info.plist" 2>/dev/null) || continue
  case "$project" in */ios/Toro.xcodeproj) ;; *) continue ;; esac
  # The project itself is generated, so check its checkout instead.
  [ -d "${project%/Toro.xcodeproj}" ] && continue
  du -sh "$dir"
  if [ "${1:-}" = "--delete" ]; then rm -rf "$dir"; fi
done
