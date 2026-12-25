#!/bin/sh
# Vet and test the backend, reusing compiled packages across git worktrees.
#
#   backend/scripts/check.sh                                   # everything
#   backend/scripts/check.sh ./tests/feature -run TestPadel    # go test args
#
# Go's build cache keys this module's packages by their absolute directory, so
# each new worktree recompiles all of them. -trimpath drops the directory from
# the key. It is passed as a flag, not through GOFLAGS, which would replace any
# GOFLAGS the developer set with `go env -w`.
set -eu
cd "$(dirname "$0")/.."

go vet -trimpath ./...

[ "$#" -gt 0 ] || set -- ./...
go test -trimpath "$@"
