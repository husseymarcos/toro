import Foundation
import XCTest
@testable import ToroKit

/// In-memory `HealthKitSyncStore` double for `HealthKitSyncTests`.
/// Records every call so tests can prove the toggles gate in
/// front of the store, and answers the de-duplication query from
/// the workouts actually saved through it (like the real store,
/// whose metadata query sees earlier writes).
final class StubHealthKitSyncStore: HealthKitSyncStore, @unchecked Sendable {
    private let lock = NSLock()
    private var saved: [HealthWorkoutExport] = []
    private var existsChecks = 0
    private var bodyweightQueries: [Date] = []
    private var sleepQueries: [(from: Date, to: Date)] = []
    private var heartRateQueries: [(from: Date, to: Date)] = []
    private var stepQueries: [(from: Date, to: Date)] = []
    private var distanceQueries: [(from: Date, to: Date)] = []
    private var authorizationRequests: [HealthAuthorizationRequest] = []

    var available = true
    var bodyweightKgResult: Double?
    var sleepIntervalsResult: [HealthSleepInterval] = []
    var heartRateSamplesResult: [HealthTimedValue] = []
    var stepSamplesResult: [HealthTimedValue] = []
    var walkingDistanceSamplesResult: [HealthTimedValue] = []

    func isAvailable() async -> Bool { available }

    var savedWorkouts: [HealthWorkoutExport] {
        lock.lock()
        defer { lock.unlock() }
        return saved
    }

    var recordedExistsChecks: Int {
        lock.lock()
        defer { lock.unlock() }
        return existsChecks
    }

    var recordedBodyweightQueries: [Date] {
        lock.lock()
        defer { lock.unlock() }
        return bodyweightQueries
    }

    var recordedSleepQueryCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return sleepQueries.count
    }

    var recordedHeartRateQueryCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return heartRateQueries.count
    }

    var recordedAuthorizationRequests: [HealthAuthorizationRequest] {
        lock.lock()
        defer { lock.unlock() }
        return authorizationRequests
    }

    func requestAuthorization(_ request: HealthAuthorizationRequest) async throws {
        lock.withLock { authorizationRequests.append(request) }
    }

    func savedWorkoutExists(toroWorkoutID: UUID) async throws -> Bool {
        lock.withLock {
            existsChecks += 1
            return saved.contains { $0.toroWorkoutID == toroWorkoutID }
        }
    }

    func saveWorkout(_ workout: HealthWorkoutExport) async throws {
        lock.withLock { saved.append(workout) }
    }

    func latestBodyweightKg(atOrBefore date: Date) async throws -> Double? {
        lock.withLock { bodyweightQueries.append(date) }
        return bodyweightKgResult
    }

    func sleepIntervals(from start: Date, to end: Date) async throws -> [HealthSleepInterval] {
        lock.withLock { sleepQueries.append((from: start, to: end)) }
        return sleepIntervalsResult
    }

    func heartRateSamples(from start: Date, to end: Date) async throws -> [HealthTimedValue] {
        lock.withLock { heartRateQueries.append((from: start, to: end)) }
        return heartRateSamplesResult
    }

    var recordedStepQueryCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return stepQueries.count
    }

    var recordedDistanceQueryCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return distanceQueries.count
    }

    func stepSamples(from start: Date, to end: Date) async throws -> [HealthTimedValue] {
        lock.withLock { stepQueries.append((from: start, to: end)) }
        return stepSamplesResult
    }

    func walkingDistanceSamples(from start: Date, to end: Date) async throws -> [HealthTimedValue] {
        lock.withLock { distanceQueries.append((from: start, to: end)) }
        return walkingDistanceSamplesResult
    }
}

/// HealthKit sync rules (#63): export mapping and UUID-metadata
/// de-duplication, plus the bodyweight/sleep/HR importers, all
/// over a stubbed store (the simulator's real HealthKit grant is
/// limited, so the stub is the strong proof; the app build covers
/// the real adapter compiling).
@MainActor
final class HealthKitSyncTests: XCTestCase {
    private let start = Date(timeIntervalSince1970: 1_767_254_400)
    private var end: Date { start.addingTimeInterval(1800) }

    // MARK: - Fixtures

    private func completedWorkout(
        id: UUID = UUID(), discipline: Discipline = .run,
        status: WorkoutStatus = .completed,
        startedAt: Date? = nil, endedAt: Date? = nil, durationSec: Int? = nil,
        deletedAt: Date? = nil
    ) -> WorkoutDTO {
        WorkoutDTO(
            id: id, discipline: discipline, title: "Session",
            status: status,
            startedAt: startedAt ?? start, endedAt: endedAt ?? end,
            durationSec: durationSec ?? 1800,
            createdAt: start, updatedAt: end, deletedAt: deletedAt,
            clientUpdatedAt: end
        )
    }

    private func telemetry(
        workoutId: UUID, distanceM: Double? = 5000, avgHr: Double? = 152,
        routePolyline: String? = nil
    ) -> EnduranceTelemetryDTO {
        EnduranceTelemetryDTO(
            id: UUID(), workoutId: workoutId, distanceM: distanceM,
            avgHr: avgHr, routePolyline: routePolyline,
            createdAt: end, updatedAt: end, clientUpdatedAt: end
        )
    }

    /// A date at an exact local wall-clock time in `timeZone`.
    private func localDate(
        _ timeZone: TimeZone, day: Int, hour: Int, minute: Int = 0
    ) -> Date {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        return calendar.date(from: DateComponents(
            year: 2026, month: 12, day: day, hour: hour, minute: minute))!
    }

    // MARK: - Export mapping

    func testRunExportCarriesRouteAndPausesFromRecording() throws {
        let id = UUID()
        let recorded = RecordedRun(
            samples: [
                RunSample(
                    timestamp: start, latitude: 40.0, longitude: -73.0,
                    horizontalAccuracyMeters: 5),
                RunSample(
                    timestamp: start.addingTimeInterval(900),
                    latitude: 40.005, longitude: -73.0,
                    horizontalAccuracyMeters: 5),
                RunSample(
                    timestamp: end, latitude: 40.01, longitude: -73.0,
                    horizontalAccuracyMeters: 5, startsNewSegment: true),
            ],
            startedAt: start, endedAt: end,
            // The runner stopped at +600 and resumed at +1500; GPS
            // fixes bracket that span (900 is the last fix before
            // the pause, `end` the first after), so deriving the
            // pause from fix times would misplace both boundaries.
            pauses: [HealthTimeInterval(
                start: start.addingTimeInterval(600),
                end: start.addingTimeInterval(1500))])
        let export = try XCTUnwrap(HealthKitSync.makeExport(
            workout: completedWorkout(id: id),
            telemetry: telemetry(workoutId: id),
            recorded: recorded))
        XCTAssertEqual(export.kind, .run)
        XCTAssertEqual(export.toroWorkoutID, id)
        XCTAssertEqual(export.distanceM, 5000)
        XCTAssertEqual(export.route.map(\.timestamp), recorded.samples.map(\.timestamp))
        XCTAssertEqual(export.route.first?.latitude, 40.0)
        XCTAssertEqual(
            export.pauses,
            [HealthTimeInterval(
                start: start.addingTimeInterval(600),
                end: start.addingTimeInterval(1500))],
            "pauses are the recording's exact spans, not fix times")
        // No avg-HR metadata is written: Health derives the
        // statistic from the associated original samples.
        XCTAssertEqual(
            export.metadata[HealthKitSync.workoutIDMetadataKey], id.uuidString,
            "the Toro UUID rides in metadata — the de-duplication key")
    }

    func testRunWithoutRecordingExportsNoRoute() {
        let id = UUID()
        let export = HealthKitSync.makeExport(
            workout: completedWorkout(id: id),
            telemetry: telemetry(
                workoutId: id, avgHr: nil, routePolyline: "_p~iF~ps|U"))
        XCTAssertNotNil(export)
        XCTAssertTrue(
            export?.route.isEmpty ?? false,
            "without the recording there are no timed route points")
        XCTAssertTrue(export?.pauses.isEmpty ?? false)
    }

    func testLiftExportIgnoresTelemetryAndRoute() {
        let id = UUID()
        let export = HealthKitSync.makeExport(
            workout: completedWorkout(id: id, discipline: .lift),
            telemetry: telemetry(workoutId: id))
        XCTAssertEqual(export?.kind, .lift)
        XCTAssertNil(export?.distanceM)
        XCTAssertTrue(export?.route.isEmpty ?? false)
    }

    func testNonExportableWorkoutsMapToNil() {
        XCTAssertNil(HealthKitSync.makeExport(
            workout: completedWorkout(status: .planned), telemetry: nil))
        XCTAssertNil(HealthKitSync.makeExport(
            workout: completedWorkout(deletedAt: end), telemetry: nil))
        XCTAssertNil(HealthKitSync.makeExport(
            workout: completedWorkout(discipline: .bike), telemetry: nil))
        // No start, no scheduled day, no span: nothing to write.
        let dateless = WorkoutDTO(
            id: UUID(), discipline: .lift, title: "No dates",
            status: .completed, createdAt: start, updatedAt: start,
            clientUpdatedAt: start)
        XCTAssertNil(HealthKitSync.makeExport(
            workout: dateless, telemetry: nil))
        // End not after start is not a workout span.
        XCTAssertNil(HealthKitSync.makeExport(
            workout: completedWorkout(startedAt: end, endedAt: start),
            telemetry: nil))
    }

    // MARK: - Export de-duplication

    func testExportDeduplicatesByWorkoutUUID() async throws {
        let store = StubHealthKitSyncStore()
        let export = try XCTUnwrap(HealthKitSync.makeExport(
            workout: completedWorkout(), telemetry: nil))

        let first = try await HealthKitSync.export(
            export, store: store, enabled: true)
        XCTAssertEqual(first, .saved)

        // The same workout exported again (retry or later backfill)
        // must not write a second copy.
        let second = try await HealthKitSync.export(
            export, store: store, enabled: true)
        XCTAssertEqual(second, .skippedDuplicate)
        XCTAssertEqual(store.savedWorkouts.map(\.toroWorkoutID), [export.toroWorkoutID])
    }

    func testExportHonorsToggleAndAvailability() async throws {
        let store = StubHealthKitSyncStore()
        let export = try XCTUnwrap(HealthKitSync.makeExport(
            workout: completedWorkout(), telemetry: nil))

        let disabled = try await HealthKitSync.export(
            export, store: store, enabled: false)
        XCTAssertEqual(disabled, .disabled)
        XCTAssertEqual(store.recordedExistsChecks, 0, "toggle gates before the store")
        XCTAssertTrue(store.savedWorkouts.isEmpty)

        store.available = false
        let unavailable = try await HealthKitSync.export(
            export, store: store, enabled: true)
        XCTAssertEqual(unavailable, .unavailable)
        XCTAssertTrue(store.savedWorkouts.isEmpty)
    }

    // MARK: - Readiness import

    func testReadinessDefaultsImportBodyweightAndSleep() async throws {
        let timeZone = TimeZone(secondsFromGMT: -3 * 3600)!
        let day = CalendarDay(year: 2026, month: 12, day: 23)
        let store = StubHealthKitSyncStore()
        store.bodyweightKgResult = 81.5
        store.sleepIntervalsResult = [
            // Last night: 23:00 → 06:00 local, ending on `day` (7 h).
            HealthSleepInterval(
                start: localDate(timeZone, day: 22, hour: 23),
                end: localDate(timeZone, day: 23, hour: 6)),
            // A 30 min nap also ending on `day`: its own shorter
            // sleep period, so it does not pad the main night.
            HealthSleepInterval(
                start: localDate(timeZone, day: 23, hour: 13),
                end: localDate(timeZone, day: 23, hour: 13, minute: 30)),
            // The night before ends on day 22: not today's sleep.
            HealthSleepInterval(
                start: localDate(timeZone, day: 21, hour: 23),
                end: localDate(timeZone, day: 22, hour: 6)),
            // Degenerate interval: ignored, never negative hours.
            HealthSleepInterval(
                start: localDate(timeZone, day: 23, hour: 10),
                end: localDate(timeZone, day: 23, hour: 9)),
        ]

        let now = localDate(timeZone, day: 23, hour: 8)
        let defaults = try await HealthKitSync.readinessDefaults(
            for: day, now: now, timeZone: timeZone, store: store, enabled: true)
        XCTAssertEqual(defaults.bodyweightKg, 81.5)
        XCTAssertEqual(defaults.sleepHours ?? -1, 7.0, accuracy: 0.001)
        XCTAssertEqual(store.recordedBodyweightQueries, [now])
        XCTAssertEqual(store.recordedSleepQueryCount, 1)
    }

    func testReadinessDefaultsMergeStagedSleepAndDropBadWeight() async throws {
        let timeZone = TimeZone(secondsFromGMT: 0)!
        let day = CalendarDay(year: 2026, month: 12, day: 23)
        let store = StubHealthKitSyncStore()
        store.bodyweightKgResult = 0
        // One night as per-stage segments spanning midnight, plus
        // a second source overlapping the same night. Merged, the
        // night is 23:00 -> 06:00 = 7 h; summing stages by their
        // end date would drop the pre-midnight stages, and summing
        // sources would count the overlap twice.
        store.sleepIntervalsResult = [
            HealthSleepInterval(
                start: localDate(timeZone, day: 22, hour: 23),
                end: localDate(timeZone, day: 23, hour: 1)),
            HealthSleepInterval(
                start: localDate(timeZone, day: 23, hour: 1),
                end: localDate(timeZone, day: 23, hour: 4)),
            HealthSleepInterval(
                start: localDate(timeZone, day: 23, hour: 4),
                end: localDate(timeZone, day: 23, hour: 6)),
            HealthSleepInterval(
                start: localDate(timeZone, day: 22, hour: 23, minute: 30),
                end: localDate(timeZone, day: 23, hour: 5, minute: 30)),
        ]

        let defaults = try await HealthKitSync.readinessDefaults(
            for: day, now: localDate(timeZone, day: 23, hour: 8),
            timeZone: timeZone, store: store, enabled: true)
        XCTAssertNil(defaults.bodyweightKg, "a 0 kg sample is not a default")
        XCTAssertEqual(defaults.sleepHours ?? -1, 7.0, accuracy: 0.001)
    }

    func testReadinessDefaultsHonorToggleAndAvailability() async throws {
        let store = StubHealthKitSyncStore()
        store.bodyweightKgResult = 80
        let day = CalendarDay(year: 2026, month: 12, day: 23)

        let disabled = try await HealthKitSync.readinessDefaults(
            for: day, store: store, enabled: false)
        XCTAssertEqual(disabled, HealthReadinessDefaults())
        XCTAssertTrue(store.recordedBodyweightQueries.isEmpty)
        XCTAssertEqual(store.recordedSleepQueryCount, 0)

        store.available = false
        let unavailable = try await HealthKitSync.readinessDefaults(
            for: day, store: store, enabled: true)
        XCTAssertEqual(unavailable, HealthReadinessDefaults())
    }

    // MARK: - Heart-rate import

    func testHeartRateImportAveragesOnlySamplesInsideWindow() async throws {
        let store = StubHealthKitSyncStore()
        store.heartRateSamplesResult = [
            HealthTimedValue(value: 90, date: start.addingTimeInterval(-60)),
            HealthTimedValue(value: 140, date: start),
            HealthTimedValue(value: 160, date: start.addingTimeInterval(900)),
            HealthTimedValue(value: 150, date: end),
            HealthTimedValue(value: 180, date: end.addingTimeInterval(60)),
        ]

        // The production composition (ActiveRunView): fetch the
        // window's samples, average them for the telemetry.
        let samples = try await HealthKitSync.heartRateSamples(
            from: start, to: end, store: store, enabled: true)
        XCTAssertEqual(samples.count, 5)
        XCTAssertEqual(
            HealthKitSync.average(samples, from: start, to: end) ?? -1,
            150, accuracy: 0.001)
    }

    func testHeartRateImportEmptyWhenDisabledOrNoSamples() async throws {
        let store = StubHealthKitSyncStore()
        let empty = try await HealthKitSync.heartRateSamples(
            from: start, to: end, store: store, enabled: true)
        XCTAssertTrue(empty.isEmpty)
        XCTAssertNil(HealthKitSync.average(empty, from: start, to: end))

        store.heartRateSamplesResult = [
            HealthTimedValue(value: 140, date: start.addingTimeInterval(60)),
        ]
        let disabled = try await HealthKitSync.heartRateSamples(
            from: start, to: end, store: store, enabled: false)
        XCTAssertTrue(disabled.isEmpty)
        XCTAssertEqual(
            store.recordedHeartRateQueryCount, 1,
            "only the enabled call reached the store")
    }

    // MARK: - Run completion carries imported HR

    func testRunCompletionStoresImportedAvgHr() {
        let recorded = RecordedRun(
            samples: [
                RunSample(
                    timestamp: start, latitude: 40.0, longitude: -73.0,
                    horizontalAccuracyMeters: 5),
                RunSample(
                    timestamp: end, latitude: 40.01, longitude: -73.0,
                    horizontalAccuracyMeters: 5),
            ],
            startedAt: start, endedAt: end)
        let imported = RunCompletion.make(
            prior: nil, workoutID: UUID(), recorded: recorded,
            rpe: nil, shoeId: nil, telemetryID: UUID(), now: end,
            avgHr: 152)
        XCTAssertEqual(imported.telemetry.avgHr, 152)

        let withoutImport = RunCompletion.make(
            prior: nil, workoutID: UUID(), recorded: recorded,
            rpe: nil, shoeId: nil, telemetryID: UUID(), now: end)
        XCTAssertNil(withoutImport.telemetry.avgHr)
    }
}
