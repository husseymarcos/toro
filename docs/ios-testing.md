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
| `push` to `main` | `unit` only (~1 minute) |
| `merge_group` | `unit` only (fast merge-queue gate) |
| `schedule` (nightly) | `unit` + `ui` shards (tabs / runs / logger) |
| `workflow_dispatch` | `unit` + `ui` shards — run manually to prove a UI fix before the nightly |

Rules that keep it fast:

- Never add simulator steps to `pull_request` or `push`
  triggers, and never widen the `ui` job condition beyond
  `schedule` / `workflow_dispatch`.
- Branch pushes do not trigger runs; `pull_request` covers them.
- Job time budgets are enforced in `ios.yml` (`unit` 120s,
  `build` 300s). Raise one only with timings in the PR.
- Workflows themselves are linted by `actionlint`
  (`.github/workflows/workflow-lint.yml`).

## Commands

```sh
# Unit tests: no simulator, the PR/main gate
swift test --package-path ios/ToroKit

# Compile-only build (what the PR `build` job runs)
xcodegen generate --spec ios/project.yml
xcodebuild build-for-testing \
  -project ios/Toro.xcodeproj -scheme Toro \
  -derivedDataPath DerivedData \
  -destination 'generic/platform=iOS Simulator' \
  CODE_SIGNING_ALLOWED=NO COMPILER_INDEX_STORE_ENABLE=NO

# One UI test locally (pick an available iPhone on iOS 18+ first)
xcrun simctl list devices available
xcodebuild test \
  -project ios/Toro.xcodeproj -scheme Toro \
  -derivedDataPath DerivedData \
  -destination 'id=<SIMULATOR_UDID>' \
  -only-testing:ToroAppUITests/ToroAppUITests/testFeedbackSheetCapturesScreenshotAndSubmits \
  CODE_SIGNING_ALLOWED=NO
```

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
