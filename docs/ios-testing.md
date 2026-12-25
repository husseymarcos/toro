# iOS testing & CI

Fast feedback on every change, simulator evidence nightly. The
split exists because a cold simulator boot on GitHub's macOS
runners costs 5–7 minutes before the first test runs — a UI
shard takes 4–12 minutes even when its tests pass in 1–3
minutes. Nothing simulator-bound may gate a pull request or
`main`.

## Which gate runs where

Defined in `.github/workflows/ios.yml`:

| Event | Jobs |
|---|---|
| `pull_request` | `unit` (ToroKit) + `build` (compile-only, no simulator boot) |
| `push` to `main` | `unit` only (~1 minute); skipped when a pull request already passed on the same tree |
| `merge_group` | `unit` only (fast merge-queue gate) |
| `schedule` (nightly) | `unit` + `ui` shards (tabs / runs / logger); skipped when the commit already had a full run |
| `workflow_dispatch` | `unit` + `ui` shards — run manually to prove a UI fix before the nightly |

Rules that keep it fast:

- Never add simulator steps to `pull_request` or `push`
  triggers, and never widen the `ui` job condition beyond
  `schedule` / `workflow_dispatch`.
- The nightly gate compares git trees, so merging a branch that
  already had a full run does not repeat it.
- Branch pushes do not trigger runs; `pull_request` covers them.
- Job time budgets are enforced in `ios.yml` (`unit` 120s,
  `build` 300s). Raise one only with timings in the PR.
- Workflows themselves are linted by `actionlint`
  (`.github/workflows/workflow-lint.yml`).
- The PR `build` compiles arm64 only. The generic simulator
  destination otherwise builds x86_64 too, doubling the compile
  CPU for Intel simulators nobody here runs.

## Commands

```sh
# Unit tests: no simulator, the PR/main gate
swift test --package-path ios/ToroKit

# Compile the app and its tests
scripts/ios.sh build

# One UI test, or several in one go
scripts/ios.sh ui testFeedbackSheetCapturesScreenshotAndSubmits

# Rerun without rebuilding, when no source changed
scripts/ios.sh ui --no-build testFeedbackSheetCapturesScreenshotAndSubmits

# Shut the test simulator down when you are done
scripts/ios.sh stop
```

### One heavy run at a time

`scripts/ios.sh` queues builds and UI tests behind one lock per
Mac, across all worktrees, and runs them on its own "Toro Tests"
simulator. Without it, parallel agents pushed this 10-core Mac to
a load average of 236 and terminated each other's app mid-test.

- Do not call `xcodebuild` directly for local builds or tests.
- "Queued behind …" means another worktree is running. Wait for
  it; do not start a second copy or kill the first.
- Never `simctl shutdown` or `erase` a simulator you did not boot.
- `swift test` is short and needs no simulator, so it is not queued.
  Prefer it, with `--filter`, while iterating.

## Xcode compilation cache

The PR build and simulator shards persist Xcode’s content-addressable
store (CAS). Each runner starts with fresh DerivedData. The cache key
includes the runner OS, architecture, Xcode build and source hash.
After a source change, Actions restores the latest compatible archive
and Xcode checks the inputs of each compilation before reusing it.
ToroKit’s separate SwiftPM unit job still caches its own `.build`.

To check reuse locally, run the PR `build` job's `xcodebuild` command twice with a new
`-derivedDataPath` each time and the same absolute CAS path. Look for
`Cache hit` and `Cache miss` in the second build log. For CI comparisons,
include cache restore and post-job save time in the job duration.

### GitHub Actions benchmark

[Run 49330884935](https://github.com/husseymarcos/toro/actions/runs/49330884935)
used fresh macOS runners for each job. Both follow-up jobs restored
the cold build’s cache independently. The edit added a private constant
to `ContentView.swift`. Job times include setup and cache transfers,
excluding queue time. Compile times cover the Xcode step.

| Scenario | DerivedData job | CAS job | DerivedData compile | CAS compile |
|---|---:|---:|---:|---:|
| Cold | 137s | 136s | 116s | 120s |
| Unchanged | 88s | 88s | 72s | 70s |
| Swift edit | 128s | 69s | 95s | 54s |

CAS logged 386 hits unchanged and 370 after the edit. With one job
per configuration, runner and transfer variability limit how much
of the 59-second improvement we can attribute to caching.

### Local benchmark at `9a5f7f2`

M2 Pro, Xcode 27.2 (27B52), XcodeGen 2.49.1. Each trial started with
empty build directories, restored the selected archive if available,
refreshed source timestamps, and regenerated the project. Times include
local zstd extraction, `build-for-testing` and compression on cache key
changes. They exclude checkout, project generation and network transfers.

| Persisted files | Cold | Unchanged | Edit 1 | Edit 2 | Final archive |
|---|---:|---:|---:|---:|---:|
| DerivedData | 31.0s | 13.8s | 15.1s | 21.0s | 212 MB |
| CAS | 24.5s | 6.5s | 13.2s | 15.3s | 234 MB |
| Both | 29.0s | 13.2s | 15.5s | 15.6s | 446 MB |

Each edit appended a private constant to `ContentView.swift` in a
temporary checkout. The second edit reversed the order of the three
configurations. CAS alone had the lowest elapsed time in both trials.
The cold runs shared the machine’s OS caches and ran only once each.

## Reclaiming disk

Deleting a worktree leaves its Xcode DerivedData behind.
`scripts/prune-derived-data.sh` lists the folders whose checkout is
gone; add `--delete` to remove them.

## Synchronization rules (enforced in CI)

The `unit` job greps `ios/ToroAppUITests/` and fails on fixed
sleeps and Tab-keystroke focus tricks. Both flake on slow CI
simulators: the wait never matches the machine's speed.

- Wait on conditions: `waitForExistence(timeout:)` and
  predicate expectations (`exists == false`,
  `value ENDSWITH %@`).
- `settle(seconds:)` in `ToroAppUITests.swift` is only a pause
  *between* condition re-checks in the polling helpers, and
  after transitions before screenshots. It is never the wait.
- Typing: `element.typeText` does not focus fields on CI
  simulators (iOS 26) and records a hard error. Use the
  `typesIntoField` pattern instead: scroll until hittable,
  tap, wait for the keyboard with `waitForExistence`, type
  via `app.typeText`, verify with a predicate expectation.
- Moving between fields: dismiss the keyboard with the Done
  accessory (`tapKeyboardDone`), then focus the next field
  with `typesIntoField`. Never Tab between fields — focus
  loss is silent and timing-dependent.
- Prefer ToroKit unit tests for logic/state; keep
  `ToroAppUITests` as screenshot smoke tests.

## Sheets: carry the payload with the presentation

Use `.sheet(item:)` with an `Identifiable` payload (see
`FeedbackPresentation` in `ContentView.swift`). With
`.sheet(isPresented:)` plus a separate `@State` set in the
same turn, the sheet content is built from the stale value
(`nil` on first present) — which is how the feedback sheet
lost its screenshot toggle on `main` (run 49315442644).
`FeedbackSheetView` only offers the toggle when
`screenshotData != nil`.

## Not yet wired (known follow-ups)

- `ToroAppTests` (run session/recorder logic) compile in the
  PR `build-for-testing` step, but no CI job runs them. Move
  the logic to ToroKit or run them in the nightly workflow.
- `testReadinessCheckinSaveAndEdit` is in no CI shard (the
  tabs shard runs `testCapturesEachTab` and the feedback
  test). Form-logic coverage belongs in ToroKit unit tests;
  wire the UI test into a shard once it types via
  `typesIntoField` like the logger test does.
