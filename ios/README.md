# Toro iOS

Native SwiftUI app (iOS 18+) for Toro. The Xcode project is generated with
[XcodeGen](https://github.com/yonaskolb/XcodeGen): `project.yml` is the
source of truth and `Toro.xcodeproj` is generated and gitignored. Never
edit the generated project by hand — edit `project.yml` and regenerate.

## Layout

| Path | What |
|---|---|
| `project.yml` | XcodeGen project definition (targets, schemes, settings) |
| `Config.xcconfig` | Bundle identifiers (placeholder defaults, see below) |
| `ToroApp/` | App target: `@main` (forced dark, SwiftData container + server settings store), the four-tab shell (`ContentView`, `Tabs/`), Obsidian Ember components (`Components/`), the Today trail (`DayTrailView`; stop order and state live in ToroKit's `DayTrail`), the Settings list and its pages, including the server connection (`ConnectionView`, #28), GPS recorder controls hosted in Today (#41), the daily readiness check-in opened from the trail (#30; one check-in per day via `ReadinessCheckinStore` in ToroKit, committed atomically with its outbox writes), assets, entitlements (Info.plist is generated from `project.yml`). Design tokens are referenced in place from `design/generated/ToroTokens.swift` — never copy or hand-edit them here |
| `ToroWidgets/` | Widget/Live Activity extension (placeholder widget for now) |
| `ToroKit/` | Shared Swift package for pure logic; tests run without a simulator |
| `ToroAppTests/` | Hosted unit tests for the app target |
| `ToroAppUITests/` | UI tests that walk every tab and attach a screenshot per tab |

`ToroKit` is linked into both `ToroApp` and `ToroWidgets`. Activity
attributes shared by the app and the Live Activity UI belong in ToroKit
when the timer/run tickets add them.

## Sync foundation (#28)

`ToroKit` mirrors the backend contract ([ADR-0001](../docs/adr/0001-offline-sync-contract.md)):

- `DTOs/` — Codable request/response types for every OpenAPI schema
  (UUID ids, `created_at`/`updated_at`/`deleted_at`/`client_updated_at`),
  plus RFC 3339 date coding shared by all payloads.
- `Sync/` — the `ToroAPI` protocol and `ToroAPIClient` covering every
  `/api/*` endpoint (idempotent PUT upserts, `updated_since` delta
  pulls including soft-deleted rows, soft deletes, feedback patch and
  screenshot upload, telemetry upload, progression/summary reads, and
  the `GET /up` health check). `ServerSettingsStore` owns the server
  URL (`UserDefaults`) and the bearer token (Keychain only, via
  `TokenStoring`/`KeychainTokenStore`). `connect(serverURL:token:)`
  saves them only after `/up` and an authorized read both succeed.
  The app and the sync engine must share one store instance.
- `Models/` — SwiftData `@Model` types matching the DTOs, with
  DTO⇄model mapping and `ToroSchema.makeContainer()`.

ToroKit tests decode the example payloads extracted from
`openapi.yaml` (see `ToroKit/Tests/ToroKitTests/Fixtures/README.md`)
and exercise the client through a `URLProtocol` stub.

## Offline outbox sync (#29)

`Sync/` also holds the sync loop that drives that client:

- `@Observable SyncEngine` — local writes commit through
  `commit(in:triggerSync:_:)` (`AtomicCommit`): the mutation and
  its outbox snapshot land in one SwiftData save (rolled back
  together on failure), `pendingCount` refreshes inside the
  commit, and a sync can trigger right after. `enqueue(_:)` /
  `enqueueDelete(_:id:clientUpdatedAt:)` snapshot writes outside
  a commit (tests, reconciliation). Re-enqueueing a row
  coalesces into its existing entry.
- `syncNow()` replays entries in enqueue order as idempotent PUT
  upserts with exponential backoff (`SyncBackoff`), then pulls
  per-resource deltas with `updated_since` cursors (`SyncCursor`)
  and merges last-write-wins on `client_updated_at`. Permanent
  (4xx) rejections dead-letter instead of blocking the queue;
  unauthorized/config errors halt the push so fixing Settings
  unblocks it. Status is observable (`idle` / `syncing` / `offline`
  / `error`) with `pendingCount`, shown in Settings →
  Connection.
- Triggers: app foreground (`ContentView`), connectivity regained
  (`NWPathMonitorConnectivity` via `SyncEngine.start()`), and
  `BGAppRefreshTask` (`ToroApp/SyncBackgroundTask.swift`, identifier
  `com.example.toro.sync` in `BGTaskSchedulerPermittedIdentifiers`).
  The identifier is a fixed string, so overriding
  `TORO_BUNDLE_PREFIX` does not break it.

`SyncEngineTests` cover the acceptance criteria with a fake
`ToroAPI`: offline writes push once online, the queue survives
re-instantiation on a file-backed store, duplicate pushes are
harmless, and newer rows win last-write-wins in both directions.

## Active workout logger (#33)

The Today tab's trail starts a planned lift workout, starts an empty
one, or resumes the active one (a planned lift with `startedAt` set and no
`endedAt` — there is no in-progress status in the contract, so
killing the app mid-workout resumes the same on-disk rows).

- `ToroKit/WorkoutLogging.swift` — pure rules: previous-performance
  lookup (last completed session's completed sets per exercise),
  active-workout detection, start/finish transitions, and the set
  table's display strings. The schema has no target-weight field, so
  the target column shows the planned reps range and RIR with the
  previous weight as the suggested load.
- `ToroKit/WorkoutLogger.swift` — the mutations behind the screen.
  Each one saves the caller's `ModelContext` and snapshots the
  workout DTO into the outbox, so a full workout logs in airplane
  mode and syncs later. Adding an exercise seeds its sets from the
  last session (type, weight, reps per position).
- `ToroApp/WorkoutLoggerView.swift` + `ExercisePickerView.swift` —
  the exercise search (`ToroKit/ExerciseSearch.swift`) and custom
  exercises, and the set table (previous / target / kg / reps / RIR, set-type menu,
  one-tap done, add/remove set and exercise, finish). All numbers
  use monospaced digits and every control is at least 44pt tall.

`WorkoutLoggerTests` cover previous lookup, start/finish, the
offline-then-sync flow, kill-and-resume on a file-backed store, and
set/exercise reindexing; `ToroAppUITests.testWorkoutLoggerFlow…`
drives the screen end to end with screenshots.

## Prerequisites

- Xcode 16 or newer with an iOS 18 simulator runtime
- [XcodeGen](https://github.com/yonaskolb/XcodeGen): `brew install xcodegen`

## Build and test

```sh
cd ios
xcodegen generate
xcodebuild test -project Toro.xcodeproj -scheme Toro \
  -destination 'platform=iOS Simulator,name=iPhone 16 Pro,OS=latest'
```

ToroKit tests need no simulator:

```sh
# From ios/ (add one more ios/ prefix when run from the repository root)
swift test --package-path ToroKit
```

CI (`.github/workflows/ios.yml`) runs both on a macOS runner.

## Bundle IDs and signing

Bundle IDs come from one place: `Config.xcconfig`
(`TORO_BUNDLE_PREFIX`, default `com.example.toro`). A clean checkout
builds and tests on the Simulator with those placeholders and no
`DEVELOPMENT_TEAM`.

For a device or TestFlight build, create `Config.local.xcconfig`
(gitignored) containing only your overrides:

```xcconfig
TORO_BUNDLE_PREFIX = com.yourname.toro
DEVELOPMENT_TEAM = YOURTEAMID
```

Code signing, provisioning, and TestFlight upload are a separate human
ticket; nothing here commits a team ID.

## Declared capabilities

- Background modes `audio`, `location` and `fetch` in
  `ToroApp/Info.plist` (the last for the `BGAppRefreshTask` sync,
  #29), with both location usage strings, for background GPS (#41)
  and spoken cues (#40).
- `NSSupportsLiveActivities` in `ToroApp/Info.plist` for Live Activities.
- `ToroApp/ToroApp.entitlements` is intentionally empty until a ticket
  adds the first capability that needs one.
