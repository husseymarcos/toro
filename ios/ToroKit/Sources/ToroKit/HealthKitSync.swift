import Foundation

// Apple Health sync rules (issue #63), kept free of any HealthKit
// import so the import/export logic is unit-testable with a stubbed
// store on any Mac (`swift test`, no simulator). The real
// `HKHealthStore` adapter lives in the app target and conforms to
// `HealthKitSyncStore`; this file owns the mapping, the export
// de-duplication, and the readiness/HR import maths.
//
// Authorization is requested only when the user turns a Health
// toggle on in Settings (the contextual permission moment). The
// operations below never prompt: with authorization granted they
// move data, without it the store simply has nothing to give.

/// Which HealthKit authorizations a caller wants to ask for.
public struct HealthAuthorizationRequest: OptionSet, Sendable {
    public var rawValue: Int
    public init(rawValue: Int) { self.rawValue = rawValue }

    /// Write workouts (and their routes) to HealthKit.
    public static let shareWorkouts = HealthAuthorizationRequest(rawValue: 1 << 0)
    /// Read body-mass samples for the readiness defaults.
    public static let readBodyweight = HealthAuthorizationRequest(rawValue: 1 << 1)
    /// Read sleep intervals for the readiness defaults.
    public static let readSleep = HealthAuthorizationRequest(rawValue: 1 << 2)
    /// Read heart-rate samples for a run's average HR.
    public static let readHeartRate = HealthAuthorizationRequest(rawValue: 1 << 3)
    /// Read step-count and walking-distance samples (#80).
    public static let readSteps = HealthAuthorizationRequest(rawValue: 1 << 4)

    public static let readiness: HealthAuthorizationRequest = [
        .readBodyweight, .readSleep,
    ]
    public static let all: HealthAuthorizationRequest = [
        .shareWorkouts, .readiness, .readHeartRate, .readSteps,
    ]
}

/// One timed quantity sample (bodyweight in kg, heart rate in bpm),
/// already converted to Toro's units by the store.
public struct HealthTimedValue: Equatable, Sendable {
    public var value: Double
    public var date: Date

    public init(value: Double, date: Date) {
        self.value = value
        self.date = date
    }
}

/// One asleep interval (any sleep stage), as stored by the source.
public struct HealthSleepInterval: Equatable, Sendable {
    public var start: Date
    public var end: Date

    public init(start: Date, end: Date) {
        self.start = start
        self.end = end
    }
}

/// A pause span inside a workout (pause start to resume), from
/// the recording's segment breaks.
public struct HealthTimeInterval: Equatable, Sendable {
    public var start: Date
    public var end: Date

    public init(start: Date, end: Date) {
        self.start = start
        self.end = end
    }
}

/// One route point of an exported run, stamped with the fix's
/// own time so pace and pauses survive the export intact.
public struct HealthRoutePoint: Equatable, Sendable {
    public var latitude: Double
    public var longitude: Double
    public var timestamp: Date

    public init(latitude: Double, longitude: Double, timestamp: Date) {
        self.latitude = latitude
        self.longitude = longitude
        self.timestamp = timestamp
    }
}

/// The workout kinds Toro exports (#63 scopes export to completed
/// lifts and runs; watch-recorded workouts are out of scope).
public enum HealthWorkoutKind: Equatable, Sendable {
    case lift, run
}

/// A completed Toro workout shaped for writing to Apple Health.
/// `metadata` always carries the Toro workout UUID under
/// `HealthKitSync.workoutIDMetadataKey`; that entry is the
/// de-duplication key for exports.
public struct HealthWorkoutExport: Equatable, Sendable {
    public var toroWorkoutID: UUID
    public var kind: HealthWorkoutKind
    public var startDate: Date
    public var endDate: Date
    public var distanceM: Double?
    public var route: [HealthRoutePoint]
    /// Pause spans inside the workout, for pause/resume events so
    /// the exported duration excludes paused time.
    public var pauses: [HealthTimeInterval]
    public var metadata: [String: String]

    public init(
        toroWorkoutID: UUID, kind: HealthWorkoutKind,
        startDate: Date, endDate: Date,
        distanceM: Double? = nil,
        route: [HealthRoutePoint] = [],
        pauses: [HealthTimeInterval] = [],
        metadata: [String: String] = [:]
    ) {
        self.toroWorkoutID = toroWorkoutID
        self.kind = kind
        self.startDate = startDate
        self.endDate = endDate
        self.distanceM = distanceM
        self.route = route
        self.pauses = pauses
        self.metadata = metadata
    }
}

/// Readiness values imported from Apple Health, offered as the
/// check-in form's defaults (never saved behind the user's back).
public struct HealthReadinessDefaults: Equatable, Sendable {
    public var bodyweightKg: Double?
    public var sleepHours: Double?

    public init(bodyweightKg: Double? = nil, sleepHours: Double? = nil) {
        self.bodyweightKg = bodyweightKg
        self.sleepHours = sleepHours
    }
}

/// What an export attempt did.
public enum HealthExportOutcome: Equatable, Sendable {
    case saved
    /// A workout carrying this Toro UUID already exists in Health;
    /// nothing was written again.
    case skippedDuplicate
    case disabled
    case unavailable
}

/// The store surface the sync rules need. The app's
/// `HKHealthStore` adapter and the tests' stub both conform.
public protocol HealthKitSyncStore: Sendable {
    func isAvailable() async -> Bool

    /// Asks for the given authorizations. Called from Settings when
    /// the user enables a Health toggle; never from sync operations.
    func requestAuthorization(_ request: HealthAuthorizationRequest) async throws

    /// Whether a workout whose metadata carries `toroWorkoutID`
    /// already exists in the store (the export de-duplication key).
    func savedWorkoutExists(toroWorkoutID: UUID) async throws -> Bool

    /// Writes one workout (with its route, when it has one).
    func saveWorkout(_ workout: HealthWorkoutExport) async throws

    /// The most recent body-mass sample at or before `date`, in kg.
    func latestBodyweightKg(atOrBefore date: Date) async throws -> Double?

    /// Asleep intervals overlapping `[start, end]`.
    func sleepIntervals(from start: Date, to end: Date) async throws -> [HealthSleepInterval]

    /// Heart-rate samples (bpm) in `[start, end]`, oldest first.
    func heartRateSamples(from start: Date, to end: Date) async throws -> [HealthTimedValue]

    /// Step-count samples (count per sample interval) starting
    /// in `[start, end]`, oldest first (#80).
    func stepSamples(from start: Date, to end: Date) async throws -> [HealthTimedValue]

    /// Walking/running-distance samples (metres per sample
    /// interval) starting in `[start, end]`, oldest first (#80).
    func walkingDistanceSamples(from start: Date, to end: Date) async throws -> [HealthTimedValue]
}

/// HealthKit sync rules (issue #63): export mapping with
/// UUID-metadata de-duplication, and the bodyweight/sleep/HR
/// importers that feed readiness defaults and run telemetry.
public enum HealthKitSync {
    /// Metadata key carrying the Toro workout UUID on every
    /// exported workout — the de-duplication key (#63).
    public static let workoutIDMetadataKey = "com.example.toro.workoutID"
    public static let disciplineMetadataKey = "com.example.toro.discipline"

    // MARK: - Export

    /// Shapes a completed lift/run workout for export, or nil when
    /// the workout is not exportable: not completed, soft-deleted,
    /// a discipline other than lift/run, or without a usable
    /// start/end span. Telemetry (distance, average HR) is read
    /// only for runs. A run's route and pauses come from the live
    /// `recorded` run when the caller has it (its samples carry
    /// real timestamps and segment breaks); the stored telemetry
    /// polyline has no per-point times, so without a recording the
    /// export carries no route rather than invented ones, and no
    /// pause events. Pauses are the recording's own pause/resume
    /// spans, never inferred from GPS fix times (reacquisition
    /// lag would misplace their boundaries).
    public static func makeExport(
        workout: WorkoutDTO, telemetry: EnduranceTelemetryDTO?,
        recorded: RecordedRun? = nil
    ) -> HealthWorkoutExport? {
        guard workout.status == .completed, workout.deletedAt == nil else {
            return nil
        }
        let kind: HealthWorkoutKind
        switch workout.discipline {
        case .lift: kind = .lift
        case .run: kind = .run
        case .bike, .swim, .brick: return nil
        }
        let start = workout.startedAt ?? workout.scheduledDate?.date
        let end = workout.endedAt
            ?? start.map { $0.addingTimeInterval(TimeInterval(workout.durationSec ?? 0)) }
        guard let start, let end, end > start else { return nil }

        let distanceM = kind == .run ? telemetry?.distanceM : nil
        let route: [HealthRoutePoint]
        let pauses: [HealthTimeInterval]
        if kind == .run, let recorded {
            route = recorded.samples.map {
                HealthRoutePoint(
                    latitude: $0.latitude, longitude: $0.longitude,
                    timestamp: $0.timestamp)
            }
            pauses = recorded.pauses.filter { $0.end > $0.start }
        } else {
            route = []
            pauses = []
        }

        var metadata = [workoutIDMetadataKey: workout.id.uuidString]
        metadata[disciplineMetadataKey] = workout.discipline.rawValue
        return HealthWorkoutExport(
            toroWorkoutID: workout.id,
            kind: kind,
            startDate: start,
            endDate: end,
            distanceM: distanceM,
            route: route,
            pauses: pauses,
            metadata: metadata
        )
    }

    /// Exports one workout unless the toggle is off, Health is
    /// unavailable, or a workout with the same Toro UUID metadata
    /// already exists — re-exporting the same workout (finish
    /// retries, future backfills) never writes a second copy.
    @discardableResult
    public static func export(
        _ workout: HealthWorkoutExport,
        store: any HealthKitSyncStore,
        enabled: Bool
    ) async throws -> HealthExportOutcome {
        guard enabled else { return .disabled }
        guard await store.isAvailable() else { return .unavailable }
        if try await store.savedWorkoutExists(toroWorkoutID: workout.toroWorkoutID) {
            return .skippedDuplicate
        }
        try await store.saveWorkout(workout)
        return .saved
    }

    // MARK: - Readiness import

    /// Bodyweight and sleep from Apple Health as defaults for
    /// `day`'s check-in: the latest body-mass sample at or before
    /// `now` (when it is a plausible weight), and the hours asleep
    /// in intervals ending on the local `day` (last night's sleep,
    /// attributed to the morning it ended). Empty when disabled,
    /// unavailable, or the store has nothing.
    public static func readinessDefaults(
        for day: CalendarDay,
        now: Date = Date(),
        timeZone: TimeZone = .current,
        store: any HealthKitSyncStore,
        enabled: Bool
    ) async throws -> HealthReadinessDefaults {
        guard enabled, await store.isAvailable() else { return HealthReadinessDefaults() }

        var defaults = HealthReadinessDefaults()
        if let kg = try await store.latestBodyweightKg(atOrBefore: now), kg > 0 {
            defaults.bodyweightKg = kg
        }
        let dayStart = localStart(of: day, timeZone: timeZone)
        let intervals = try await store.sleepIntervals(
            from: dayStart.addingTimeInterval(-24 * 3600),
            to: dayStart.addingTimeInterval(24 * 3600)
        )
        defaults.sleepHours = sleepHours(intervals, endingOn: day, timeZone: timeZone)
        return defaults
    }

    /// Hours in the main sleep period ending on the local `day`.
    /// Sources store sleep as per-stage segments, so intervals
    /// are first merged where they overlap (two sources recording
    /// the same night must not double-count), then grouped into
    /// sleep periods separated by more than an hour of wake. The
    /// longest period whose last segment ends on `day` wins: a
    /// staged night spanning midnight counts whole (not just the
    /// stages ending after midnight), while a same-day nap —
    /// its own shorter period ending that day — does not pad it.
    /// A period over 24 h is junk data and is dropped rather
    /// than clamped into a fabricated value.
    public static func sleepHours(
        _ intervals: [HealthSleepInterval],
        endingOn day: CalendarDay,
        timeZone: TimeZone = .current
    ) -> Double? {
        let valid = intervals
            .filter { $0.end > $0.start }
            .sorted { $0.start < $1.start }
        guard !valid.isEmpty else { return nil }

        var merged: [HealthSleepInterval] = []
        for interval in valid {
            if var last = merged.last, interval.start <= last.end {
                last.end = max(last.end, interval.end)
                merged[merged.count - 1] = last
            } else {
                merged.append(interval)
            }
        }

        var periods: [[HealthSleepInterval]] = []
        for interval in merged {
            if let period = periods.last, let last = period.last,
               interval.start.timeIntervalSince(last.end) <= 3600 {
                periods[periods.count - 1].append(interval)
            } else {
                periods.append([interval])
            }
        }

        let totals = periods
            .filter { period in
                guard let last = period.last else { return false }
                return localDay(of: last.end, timeZone: timeZone) == day
            }
            .map { period in
                period.reduce(0) { $0 + $1.end.timeIntervalSince($1.start) }
            }
        guard let total = totals.max(), total > 0, total <= 24 * 3600
        else { return nil }
        return total / 3600
    }

    // MARK: - Heart-rate import

    /// Mean heart rate (bpm) of the samples inside `[start, end]`,
    /// or nil when the window holds no sample. Samples outside the
    /// window never count toward a run's average.
    public static func average(
        _ samples: [HealthTimedValue], from start: Date, to end: Date
    ) -> Double? {
        let inside = samples.filter { $0.date >= start && $0.date <= end }
        guard !inside.isEmpty else { return nil }
        return inside.reduce(0) { $0 + $1.value } / Double(inside.count)
    }

    /// The raw heart-rate samples inside `[start, end]` (empty
    /// when disabled or unavailable), for associating with an
    /// exported workout so Health computes its own statistic.
    public static func heartRateSamples(
        from start: Date,
        to end: Date,
        store: any HealthKitSyncStore,
        enabled: Bool
    ) async throws -> [HealthTimedValue] {
        guard enabled, await store.isAvailable() else { return [] }
        return try await store.heartRateSamples(from: start, to: end)
    }

    // MARK: - Local-day helpers

    /// The local (device-calendar) day containing `date`, mirroring
    /// `ReadinessCheckinStore.today()`: Gregorian components in the
    /// given time zone, never the UTC wire day.
    private static func localDay(of date: Date, timeZone: TimeZone) -> CalendarDay {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        let parts = calendar.dateComponents([.year, .month, .day], from: date)
        return CalendarDay(
            year: parts.year ?? 1970, month: parts.month ?? 1, day: parts.day ?? 1)
    }

    /// Start of the local `day` in `timeZone`.
    private static func localStart(of day: CalendarDay, timeZone: TimeZone) -> Date {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        return calendar.date(from: DateComponents(
            year: day.year, month: day.month, day: day.day)) ?? day.date
    }
}
