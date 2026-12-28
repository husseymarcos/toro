import Foundation
import Observation
import SwiftData

// The one Apple Health module: preferences, authorization, and
// every import/export operation behind a single observable type
// the app injects through the SwiftUI environment. Views read
// `importEnabled`/`exportEnabled` and call operations; they never
// touch the raw preference keys, thread `enabled:` flags, or name
// the concrete HealthKit adapter.
//
// The store seam stays `HealthKitSyncStore` (the app's
// `HKHealthStore` adapter in production, a stub in tests) and the
// pure rules stay in `HealthKitSync`/`StepBuckets`; this module
// owns the state those rules were parameterized by. Preferences
// persist through `HealthPreferenceStoring`, defaulting to
// `UserDefaults` under the long-standing `health.importEnabled` /
// `health.exportEnabled` keys, so existing user settings carry
// over unchanged.

/// Boolean preference storage for Apple Health toggles. The
/// production adapter is `UserDefaults`-backed; tests use the
/// in-memory store (or an isolated `UserDefaults` suite).
public protocol HealthPreferenceStoring: Sendable {
    func bool(forKey key: String) -> Bool
    func setBool(_ value: Bool, forKey key: String)
}

/// `UserDefaults`-backed preferences. `UserDefaults` is safe to
/// call from any thread, hence the unchecked `Sendable`.
public struct UserDefaultsHealthPreferenceStore: HealthPreferenceStoring, @unchecked Sendable {
    private let defaults: UserDefaults

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    public func bool(forKey key: String) -> Bool {
        defaults.bool(forKey: key)
    }

    public func setBool(_ value: Bool, forKey key: String) {
        defaults.set(value, forKey: key)
    }
}

/// In-memory preferences for tests and previews, mirroring
/// `InMemoryTokenStore`.
public final class InMemoryHealthPreferenceStore: HealthPreferenceStoring, @unchecked Sendable {
    private let lock = NSLock()
    private var values: [String: Bool] = [:]

    public init() {}

    public func bool(forKey key: String) -> Bool {
        lock.withLock { values[key] ?? false }
    }

    public func setBool(_ value: Bool, forKey key: String) {
        lock.withLock { values[key] = value }
    }
}

/// Apple Health state and operations (#63, #80): the import/export
/// toggles, the authorization requests they trigger when turned
/// on, and the gated sync operations themselves — step import
/// with local persistence and outbox enqueue, readiness defaults,
/// run heart-rate import, and best-effort workout export. Every
/// operation checks its toggle here, so callers never thread an
/// `enabled:` flag and a disabled toggle is a no-op before the
/// store is touched.
@MainActor
@Observable
public final class AppleHealth {
    /// Preference keys, unchanged from the `@AppStorage` era so
    /// settings users already chose are preserved.
    public static let importEnabledKey = "health.importEnabled"
    public static let exportEnabledKey = "health.exportEnabled"

    /// Import from Apple Health (readiness defaults, run HR,
    /// steps). Observable: Settings and every consumer update
    /// when the toggle changes.
    public private(set) var importEnabled: Bool
    /// Export finished workouts to Apple Health.
    public private(set) var exportEnabled: Bool

    @ObservationIgnored
    private let store: any HealthKitSyncStore
    @ObservationIgnored
    private let preferences: any HealthPreferenceStoring

    public init(
        store: any HealthKitSyncStore,
        preferences: any HealthPreferenceStoring = UserDefaultsHealthPreferenceStore()
    ) {
        self.store = store
        self.preferences = preferences
        importEnabled = preferences.bool(forKey: Self.importEnabledKey)
        exportEnabled = preferences.bool(forKey: Self.exportEnabledKey)
    }

    // MARK: - Toggles and authorization

    /// Persists the import toggle and, on the off→on transition,
    /// requests the read authorizations import needs — the
    /// contextual permission moment (#63). Authorization failure
    /// is best-effort like the Settings screen's old `try?`: the
    /// toggle stays on and operations simply find no data until
    /// access is granted.
    public func setImportEnabled(_ enabled: Bool) async {
        let turnedOn = enabled && !importEnabled
        importEnabled = enabled
        preferences.setBool(enabled, forKey: Self.importEnabledKey)
        if turnedOn {
            try? await store.requestAuthorization(
                [.readiness, .readHeartRate, .readSteps])
        }
    }

    /// Persists the export toggle and, on the off→on transition,
    /// requests share authorization for workouts.
    public func setExportEnabled(_ enabled: Bool) async {
        let turnedOn = enabled && !exportEnabled
        exportEnabled = enabled
        preferences.setBool(enabled, forKey: Self.exportEnabledKey)
        if turnedOn {
            try? await store.requestAuthorization(.shareWorkouts)
        }
    }

    // MARK: - Step import

    /// Re-imports the trailing eight days of steps from Health:
    /// buckets the window's samples, persists only changed hours
    /// locally, enqueues exactly those rows in the sync outbox,
    /// and kicks a push — a no-change visit costs no sync churn.
    /// A disabled import toggle or unavailable Health is a no-op
    /// returning no changed rows. Returns the changed DTOs that
    /// were persisted and enqueued.
    @discardableResult
    public func importSteps(
        in context: ModelContext,
        syncEngine: SyncEngine,
        now: Date = Date(),
        timeZone: TimeZone = .current
    ) async throws -> [StepBucketDTO] {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        guard let start = calendar.date(
            byAdding: .day, value: -7, to: calendar.startOfDay(for: now))
        else { return [] }
        let imported = try await StepBuckets.importBuckets(
            from: start, to: now,
            store: store, enabled: importEnabled, timeZone: timeZone)
        guard !imported.isEmpty else { return [] }
        let changed = try StepBuckets.persist(imported, in: context, now: now)
        guard !changed.isEmpty else { return [] }
        try syncEngine.enqueueAll(try changed.map { try OutboxWrite.upsert($0) })
        await syncEngine.syncNow()
        return changed
    }

    // MARK: - Readiness import

    /// Bodyweight and sleep for `day`'s check-in defaults, gated
    /// by the import toggle (empty defaults when off).
    public func readinessDefaults(
        for day: CalendarDay,
        now: Date = Date(),
        timeZone: TimeZone = .current
    ) async throws -> HealthReadinessDefaults {
        try await HealthKitSync.readinessDefaults(
            for: day, now: now, timeZone: timeZone,
            store: store, enabled: importEnabled)
    }

    // MARK: - Heart-rate import

    /// Raw heart-rate samples in `[start, end]` (empty when the
    /// import toggle is off or Health is unavailable).
    public func heartRateSamples(
        from start: Date, to end: Date
    ) async throws -> [HealthTimedValue] {
        try await HealthKitSync.heartRateSamples(
            from: start, to: end, store: store, enabled: importEnabled)
    }

    /// Mean heart rate of the importable samples in the window,
    /// for a run's telemetry; nil when import is off or the
    /// window holds no sample.
    public func averageHeartRate(from start: Date, to end: Date) async throws -> Double? {
        let samples = try await heartRateSamples(from: start, to: end)
        return HealthKitSync.average(samples, from: start, to: end)
    }

    // MARK: - Workout export

    /// Exports one already-shaped workout, gated by the export
    /// toggle inside `HealthKitSync.export` (`.disabled` without
    /// touching the store). Re-exporting the same Toro UUID is
    /// de-duplicated there.
    @discardableResult
    public func export(_ workout: HealthWorkoutExport) async throws -> HealthExportOutcome {
        try await HealthKitSync.export(
            workout, store: store, enabled: exportEnabled)
    }

    /// Shapes and exports a completed workout in one call;
    /// returns nil (the exportable-shape check) when the workout
    /// is not exportable. Best-effort at the call site: wrap in
    /// `try?` and the local Toro save is never blocked by Health.
    @discardableResult
    public func export(
        workout: WorkoutDTO,
        telemetry: EnduranceTelemetryDTO?,
        recorded: RecordedRun? = nil
    ) async throws -> HealthExportOutcome? {
        guard let pending = HealthKitSync.makeExport(
            workout: workout, telemetry: telemetry, recorded: recorded)
        else { return nil }
        return try await export(pending)
    }
}
