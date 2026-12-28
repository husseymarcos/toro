import Foundation
import SwiftData

// Hourly step buckets (issue #80), kept free of any HealthKit
// import so the bucketing maths is unit-testable with a
// stubbed store on any Mac (`swift test`, no simulator), like
// the #63 sync rules. The real `HKHealthStore` adapter in the
// app target supplies step and distance samples through
// `HealthKitSyncStore`; this file owns turning them into
// hourly buckets with deterministic ids, and persisting them
// locally so the sync engine can push them (ADR-0001).
//
// Buckets are context only: nothing here feeds the training
// load model (#62). Daily totals are sums over a day's hourly
// buckets, derived on read.

/// One local hour of step counts from Apple Health: steps and
/// walking distance recorded in that hour of that local day.
public struct HourlyStepBucket: Equatable, Sendable {
    public var date: CalendarDay
    public var hour: Int
    public var steps: Int
    public var distanceM: Double?

    public init(date: CalendarDay, hour: Int, steps: Int, distanceM: Double? = nil) {
        self.date = date
        self.hour = hour
        self.steps = steps
        self.distanceM = distanceM
    }
}

/// Step-bucket rules (#80): sample bucketing, deterministic
/// bucket ids, the gated import, and local persistence.
public enum StepBuckets {
    /// The persisted row id for one (day, hour) bucket.
    /// Deterministic: re-importing the same hour always shapes
    /// the same UUID, so the upsert replaces the same stored
    /// row instead of duplicating the hour. Derived from an
    /// FNV-1a hash of the day+hour key, expanded with
    /// SplitMix64 (a stable local derivation, not RFC 4122
    /// name-based UUIDs — the id only needs to be stable and
    /// unique per bucket).
    public static func bucketID(date: CalendarDay, hour: Int) -> UUID {
        let key = "toro.stepBucket.\(date.formatted).\(hour)"
        var hash: UInt64 = 0xcbf29ce484222325
        for byte in key.utf8 {
            hash ^= UInt64(byte)
            hash = hash &* 0x100000001b3
        }
        var state = hash
        func nextWord() -> UInt64 {
            state &+= 0x9e3779b97f4a7c15
            var z = state
            z = (z ^ (z >> 30)) &* 0xbf58476d1ce4e5b9
            z = (z ^ (z >> 27)) &* 0x94d049bb133111eb
            return z ^ (z >> 31)
        }
        var bytes: [UInt8] = []
        for _ in 0..<2 {
            var word = nextWord()
            for _ in 0..<8 {
                bytes.append(UInt8(truncatingIfNeeded: word))
                word >>= 8
            }
        }
        // Version/variant bits so the id reads as a proper UUID.
        bytes[6] = (bytes[6] & 0x0f) | 0x50
        bytes[8] = (bytes[8] & 0x3f) | 0x80
        let hex = bytes.map { String(format: "%02x", $0) }.joined()
        // Break the UUID grouping into distinct sub-expressions:
        // CI's Swift compiler times out type-checking the
        // array-literal of slice expressions in one go.
        func slice(_ start: Int, _ length: Int) -> String {
            let lower = hex.index(hex.startIndex, offsetBy: start)
            let upper = hex.index(lower, offsetBy: length)
            return String(hex[lower..<upper])
        }
        let parts: [String] = [
            slice(0, 8), slice(8, 4), slice(12, 4), slice(16, 4), slice(20, 12),
        ]
        let formatted = parts.joined(separator: "-")
        return UUID(uuidString: formatted) ?? UUID()
    }

    /// Sums step and distance samples into hourly buckets.
    /// Each sample lands in the local hour its start falls in
    /// (HealthKit step/distance samples are discrete counts
    /// over an interval, so the start hour is the bucket);
    /// negative values are junk and skipped, and samples
    /// outside `[from, to]` never count. A bucket exists for
    /// every hour holding steps or a distance sample. Sorted
    /// by date, then hour.
    public static func buckets(
        steps: [HealthTimedValue],
        distance: [HealthTimedValue],
        from: Date,
        to: Date,
        timeZone: TimeZone = .current
    ) -> [HourlyStepBucket] {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone

        var byKey: [String: HourlyStepBucket] = [:]
        func key(for date: Date) -> (String, CalendarDay, Int) {
            let parts = calendar.dateComponents([.year, .month, .day, .hour], from: date)
            let day = CalendarDay(
                year: parts.year ?? 1970, month: parts.month ?? 1, day: parts.day ?? 1)
            let hour = parts.hour ?? 0
            return ("\(day.formatted)#\(hour)", day, hour)
        }

        for sample in steps where sample.value >= 0 && sample.date >= from && sample.date <= to {
            let (key, day, hour) = key(for: sample.date)
            var bucket = byKey[key] ?? HourlyStepBucket(date: day, hour: hour, steps: 0)
            bucket.steps += Int(sample.value.rounded())
            byKey[key] = bucket
        }
        for sample in distance where sample.value >= 0 && sample.date >= from && sample.date <= to {
            let (key, day, hour) = key(for: sample.date)
            var bucket = byKey[key] ?? HourlyStepBucket(date: day, hour: hour, steps: 0)
            bucket.distanceM = (bucket.distanceM ?? 0) + sample.value
            byKey[key] = bucket
        }

        return byKey.values
            .filter { $0.steps > 0 || $0.distanceM != nil }
            .sorted { ($0.date, $0.hour) < ($1.date, $1.hour) }
    }

    /// Buckets for `[from, to]` from the store (empty when
    /// disabled or unavailable). Never prompts: authorization
    /// is requested from Settings when the import toggle turns
    /// on (#63 pattern).
    public static func importBuckets(
        from start: Date,
        to end: Date,
        store: any HealthKitSyncStore,
        enabled: Bool,
        timeZone: TimeZone = .current
    ) async throws -> [HourlyStepBucket] {
        guard enabled, await store.isAvailable() else { return [] }
        let steps = try await store.stepSamples(from: start, to: end)
        let distance = try await store.walkingDistanceSamples(from: start, to: end)
        return buckets(steps: steps, distance: distance, from: start, to: end, timeZone: timeZone)
    }

    /// Daily totals summed over hourly buckets, grouped by
    /// local day, oldest first. Days with no bucket are absent
    /// (this is the "recorded days" view; dashboards zero-fill
    /// their own axes).
    public static func dailyTotals(
        _ buckets: [HourlyStepBucket]
    ) -> [(date: CalendarDay, steps: Int, distanceM: Double?)] {
        var byDay: [CalendarDay: (steps: Int, distanceM: Double?)] = [:]
        for bucket in buckets {
            var day = byDay[bucket.date] ?? (steps: 0, distanceM: nil)
            day.steps += bucket.steps
            if let distanceM = bucket.distanceM {
                day.distanceM = (day.distanceM ?? 0) + distanceM
            }
            byDay[bucket.date] = day
        }
        return byDay.keys.sorted().map { day in
            let total = byDay[day]!
            return (date: day, steps: total.steps, distanceM: total.distanceM)
        }
    }

    /// Upserts buckets into local rows by their deterministic
    /// id WITHOUT saving. Only created/changed rows are returned
    /// (as DTOs) so the caller stages exactly those for sync —
    /// re-importing an unchanged hour is a local no-op and never
    /// churns the outbox.
    @discardableResult
    public static func applyPersist(
        _ buckets: [HourlyStepBucket], in context: ModelContext, now: Date = Date()
    ) throws -> [StepBucketDTO] {
        let existing = try context.fetch(FetchDescriptor<StepBucket>())
        var byID: [UUID: StepBucket] = [:]
        for row in existing { byID[row.id] = row }

        var changed: [StepBucketDTO] = []
        for bucket in buckets {
            let id = bucketID(date: bucket.date, hour: bucket.hour)
            if let row = byID[id] {
                let unchanged = row.day == bucket.date && row.hour == bucket.hour
                    && row.steps == bucket.steps && row.distanceM == bucket.distanceM
                    && row.deletedAt == nil
                guard !unchanged else { continue }
                row.day = bucket.date
                row.hour = bucket.hour
                row.steps = bucket.steps
                row.distanceM = bucket.distanceM
                row.deletedAt = nil
                row.clientUpdatedAt = now
                row.updatedAt = now
                changed.append(row.dto)
            } else {
                let row = StepBucket(
                    id: id, date: bucket.date.date, hour: bucket.hour,
                    steps: bucket.steps, distanceM: bucket.distanceM,
                    clientUpdatedAt: now)
                context.insert(row)
                byID[id] = row
                changed.append(row.dto)
            }
        }
        return changed
    }

    /// Upserts buckets and saves the context, without syncing.
    /// Local-only variant of `persistAndSync`.
    @discardableResult
    public static func persist(
        _ buckets: [HourlyStepBucket], in context: ModelContext, now: Date = Date()
    ) throws -> [StepBucketDTO] {
        let changed = try applyPersist(buckets, in: context, now: now)
        try context.save()
        return changed
    }

    /// Atomically commits an upsert of changed buckets and their
    /// sync writes in one save. Returns the changed DTOs; an
    /// unchanged re-import stages nothing.
    @discardableResult
    @MainActor
    public static func persistAndSync(
        _ buckets: [HourlyStepBucket], in context: ModelContext,
        syncEngine: SyncEngine, now: Date = Date(),
        triggerSync: Bool = true
    ) throws -> [StepBucketDTO] {
        try syncEngine.commit(
            in: context, triggerSync: triggerSync
        ) { context, stager in
            let changed = try applyPersist(buckets, in: context, now: now)
            for dto in changed {
                try stager.upsert(dto)
            }
            return changed
        }
    }
}

/// The fixed daily step goal (#80): one goal that stays
/// constant regardless of training days, kept on the singleton
/// app-settings row so iOS, web, and MCP read the same value.
public enum StepGoalStore {
    /// The live singleton's goal, nil when unset or never saved.
    public static func liveGoal(in settings: [AppSettings]) -> Int? {
        settings
            .filter { $0.deletedAt == nil && $0.id == AppSettingsDTO.singletonID }
            .first?
            .dailyStepGoal
    }

    /// Applies `goal` (nil clears it) on the singleton row,
    /// creating the row on first save, WITHOUT saving. Returns
    /// the row's DTO for the caller to stage.
    @discardableResult
    public static func applySave(
        goal: Int?, in context: ModelContext, now: Date = Date()
    ) throws -> AppSettingsDTO {
        let singleton = AppSettingsDTO.singletonID
        let existing = try context.fetch(FetchDescriptor<AppSettings>())
            .first { $0.id == singleton }
        let row: AppSettings
        if let existing {
            row = existing
            row.dailyStepGoal = goal
            row.deletedAt = nil
            row.clientUpdatedAt = now
            row.updatedAt = now
        } else {
            row = AppSettings(
                id: singleton, dailyStepGoal: goal, clientUpdatedAt: now)
            context.insert(row)
        }
        return row.dto
    }

    /// Saves `goal` (nil clears it) on the singleton row and
    /// saves the context, without syncing. Local-only variant of
    /// `saveAndSync`.
    @discardableResult
    public static func save(
        goal: Int?, in context: ModelContext, now: Date = Date()
    ) throws -> AppSettingsDTO {
        let dto = try applySave(goal: goal, in: context, now: now)
        try context.save()
        return dto
    }

    /// Atomically commits the goal save and its upsert in one
    /// save. Returns the saved DTO.
    @discardableResult
    @MainActor
    public static func saveAndSync(
        goal: Int?, in context: ModelContext, syncEngine: SyncEngine,
        now: Date = Date(), triggerSync: Bool = true
    ) throws -> AppSettingsDTO {
        try syncEngine.commit(
            in: context, triggerSync: triggerSync
        ) { context, stager in
            let dto = try applySave(goal: goal, in: context, now: now)
            try stager.upsert(dto)
            return dto
        }
    }
}

/// Re-imports the trailing eight days of steps from a Health
/// store; only changed hours commit locally and queue for sync
/// (one atomic save), then a sync runs. Callers check the Apple
/// Health import toggle first. The app runs it on Today appear
/// and repeats it when the steps card opens.
public enum StepsImport {
    @MainActor
    public static func run(
        in modelContext: ModelContext, syncEngine: SyncEngine,
        store: any HealthKitSyncStore
    ) async throws {
        let timeZone = TimeZone.current
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        guard let start = calendar.date(
            byAdding: .day, value: -7,
            to: calendar.startOfDay(for: Date()))
        else { return }
        let imported = try await StepBuckets.importBuckets(
            from: start, to: Date(),
            store: store, enabled: true, timeZone: timeZone)
        guard !imported.isEmpty else { return }
        let changed = try StepBuckets.persistAndSync(
            imported, in: modelContext, syncEngine: syncEngine,
            triggerSync: false)
        guard !changed.isEmpty else { return }
        await syncEngine.syncNow()
    }
}
