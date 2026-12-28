import Foundation
import SwiftData
import XCTest
@testable import ToroKit

/// The unified `AppleHealth` module: toggle persistence under
/// the legacy `health.*` keys, authorization on the off→on
/// transition, and every operation gated by the module's own
/// toggles — over the stubbed store and in-memory preferences,
/// plus an isolated `UserDefaults` suite proving the production
/// adapter preserves existing user settings.
@MainActor
final class AppleHealthTests: XCTestCase {
    private let start = Date(timeIntervalSince1970: 1_767_254_400)
    private var end: Date { start.addingTimeInterval(1800) }

    // MARK: - Helpers

    /// A module seeded through its preferences (as a relaunched
    /// app would load them), without any setter calls.
    private func makeHealth(
        store: StubHealthKitSyncStore = StubHealthKitSyncStore(),
        importEnabled: Bool = false,
        exportEnabled: Bool = false
    ) -> (health: AppleHealth, preferences: InMemoryHealthPreferenceStore) {
        let preferences = InMemoryHealthPreferenceStore()
        preferences.setBool(importEnabled, forKey: AppleHealth.importEnabledKey)
        preferences.setBool(exportEnabled, forKey: AppleHealth.exportEnabledKey)
        return (AppleHealth(store: store, preferences: preferences), preferences)
    }

    private func completedWorkout(
        id: UUID = UUID(), status: WorkoutStatus = .completed
    ) -> WorkoutDTO {
        WorkoutDTO(
            id: id, discipline: .run, title: "Session", status: status,
            startedAt: start, endedAt: end, durationSec: 1800,
            createdAt: start, updatedAt: end, clientUpdatedAt: end)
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

    // MARK: - Toggles, persistence, authorization

    func testTogglesDefaultOffAndPersistThroughPreferences() async {
        let store = StubHealthKitSyncStore()
        let (health, preferences) = makeHealth(store: store)
        XCTAssertFalse(health.importEnabled)
        XCTAssertFalse(health.exportEnabled)

        await health.setImportEnabled(true)
        XCTAssertTrue(health.importEnabled)
        XCTAssertTrue(preferences.bool(forKey: "health.importEnabled"))

        await health.setExportEnabled(true)
        XCTAssertTrue(health.exportEnabled)
        XCTAssertTrue(preferences.bool(forKey: "health.exportEnabled"))

        // A relaunched module over the same preferences sees the
        // persisted toggles.
        let relaunched = AppleHealth(store: store, preferences: preferences)
        XCTAssertTrue(relaunched.importEnabled)
        XCTAssertTrue(relaunched.exportEnabled)

        await health.setImportEnabled(false)
        XCTAssertFalse(health.importEnabled)
        XCTAssertFalse(preferences.bool(forKey: AppleHealth.importEnabledKey))
    }

    func testSeededPreferencesLoadWithoutRequestingAuthorization() {
        let store = StubHealthKitSyncStore()
        let (health, _) = makeHealth(
            store: store, importEnabled: true, exportEnabled: true)
        XCTAssertTrue(health.importEnabled)
        XCTAssertTrue(health.exportEnabled)
        XCTAssertTrue(
            store.recordedAuthorizationRequests.isEmpty,
            "loading saved settings never prompts; only turning on does")
    }

    func testTurningOnRequestsAuthorizationOncePerTransition() async {
        let store = StubHealthKitSyncStore()
        let (health, _) = makeHealth(store: store)

        await health.setImportEnabled(true)
        XCTAssertEqual(
            store.recordedAuthorizationRequests,
            [[.readiness, .readHeartRate, .readSteps]])

        // Already on: no second prompt.
        await health.setImportEnabled(true)
        XCTAssertEqual(store.recordedAuthorizationRequests.count, 1)

        await health.setExportEnabled(true)
        XCTAssertEqual(
            store.recordedAuthorizationRequests,
            [[.readiness, .readHeartRate, .readSteps], .shareWorkouts])

        // Turning off never asks for anything.
        await health.setImportEnabled(false)
        await health.setExportEnabled(false)
        XCTAssertEqual(store.recordedAuthorizationRequests.count, 2)

        // Off→on again is a new contextual moment: ask again.
        await health.setImportEnabled(true)
        XCTAssertEqual(store.recordedAuthorizationRequests.count, 3)
    }

    func testUserDefaultsAdapterPreservesLegacyKeys() async {
        let suiteName = "AppleHealthTests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suiteName)!
        defer { defaults.removePersistentDomain(forName: suiteName) }
        // Settings chosen by an older build under the raw keys.
        defaults.set(true, forKey: "health.importEnabled")

        let store = StubHealthKitSyncStore()
        let health = AppleHealth(
            store: store,
            preferences: UserDefaultsHealthPreferenceStore(defaults: defaults))
        XCTAssertTrue(health.importEnabled)
        XCTAssertFalse(health.exportEnabled)

        await health.setExportEnabled(true)
        XCTAssertTrue(defaults.bool(forKey: "health.exportEnabled"))
        await health.setImportEnabled(false)
        XCTAssertFalse(defaults.bool(forKey: "health.importEnabled"))
    }

    func testPreferenceKeysAreTheLegacyOnes() {
        XCTAssertEqual(AppleHealth.importEnabledKey, "health.importEnabled")
        XCTAssertEqual(AppleHealth.exportEnabledKey, "health.exportEnabled")
    }

    // MARK: - Gated no-ops when disabled

    func testDisabledImportGatesReadinessAndHeartRate() async throws {
        let store = StubHealthKitSyncStore()
        store.bodyweightKgResult = 81.5
        store.heartRateSamplesResult = [
            HealthTimedValue(value: 150, date: start),
        ]
        let (health, _) = makeHealth(store: store)

        let defaults = try await health.readinessDefaults(
            for: CalendarDay(year: 2026, month: 12, day: 23))
        XCTAssertEqual(defaults, HealthReadinessDefaults())
        XCTAssertTrue(store.recordedBodyweightQueries.isEmpty)
        XCTAssertEqual(store.recordedSleepQueryCount, 0)

        let samples = try await health.heartRateSamples(from: start, to: end)
        XCTAssertTrue(samples.isEmpty)
        let average = try await health.averageHeartRate(from: start, to: end)
        XCTAssertNil(average)
        XCTAssertEqual(store.recordedHeartRateQueryCount, 0)
    }

    func testDisabledImportGatesStepImport() async throws {
        let store = StubHealthKitSyncStore()
        store.stepSamplesResult = [
            HealthTimedValue(value: 100, date: start),
        ]
        let (health, _) = makeHealth(store: store)
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let engine = SyncEngine(container: container, apiProvider: { nil })

        let changed = try await health.importSteps(
            in: context, syncEngine: engine, now: end)
        XCTAssertTrue(changed.isEmpty)
        XCTAssertEqual(store.recordedStepQueryCount, 0)
        XCTAssertEqual(store.recordedDistanceQueryCount, 0)
        XCTAssertEqual(try context.fetch(FetchDescriptor<StepBucket>()).count, 0)
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testDisabledExportIsANoOpBeforeTheStore() async throws {
        let store = StubHealthKitSyncStore()
        let (health, _) = makeHealth(store: store)

        let outcome = try await health.export(
            workout: completedWorkout(), telemetry: nil)
        XCTAssertEqual(outcome, .disabled)
        XCTAssertEqual(store.recordedExistsChecks, 0)
        XCTAssertTrue(store.savedWorkouts.isEmpty)
    }

    func testUnavailableHealthGatesEveryOperation() async throws {
        let store = StubHealthKitSyncStore()
        store.available = false
        store.bodyweightKgResult = 81.5
        let (health, _) = makeHealth(
            store: store, importEnabled: true, exportEnabled: true)

        let defaults = try await health.readinessDefaults(
            for: CalendarDay(year: 2026, month: 12, day: 23))
        XCTAssertEqual(defaults, HealthReadinessDefaults())

        let outcome = try await health.export(
            workout: completedWorkout(), telemetry: nil)
        XCTAssertEqual(outcome, .unavailable)
        XCTAssertTrue(store.savedWorkouts.isEmpty)
    }

    // MARK: - Step import + persist + enqueue

    func testStepImportPersistsAndEnqueuesChangedHoursOnly() async throws {
        let timeZone = TimeZone(identifier: "America/Argentina/Buenos_Aires")!
        let store = StubHealthKitSyncStore()
        store.stepSamplesResult = [
            HealthTimedValue(value: 120, date: localDate(timeZone, day: 9, hour: 8, minute: 10)),
            HealthTimedValue(value: 200, date: localDate(timeZone, day: 9, hour: 8, minute: 45)),
            // Outside the trailing-eight-days window (now is day 9).
            HealthTimedValue(value: 999, date: localDate(timeZone, day: 1, hour: 8)),
        ]
        store.walkingDistanceSamplesResult = [
            HealthTimedValue(value: 250, date: localDate(timeZone, day: 9, hour: 8, minute: 15)),
        ]
        let (health, _) = makeHealth(store: store, importEnabled: true)
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        // No server configured: the post-enqueue syncNow is a
        // no-op error, so the outbox entry stays pending to assert.
        let engine = SyncEngine(container: container, apiProvider: { nil })
        let now = localDate(timeZone, day: 9, hour: 20)

        let changed = try await health.importSteps(
            in: context, syncEngine: engine, now: now, timeZone: timeZone)
        XCTAssertEqual(changed.count, 1)
        XCTAssertEqual(changed.first?.steps, 320)
        XCTAssertEqual(changed.first?.distanceM, 250)
        XCTAssertEqual(
            changed.first?.id,
            StepBuckets.bucketID(
                date: CalendarDay(year: 2026, month: 12, day: 9), hour: 8))

        let rows = try context.fetch(FetchDescriptor<StepBucket>())
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(rows.first?.steps, 320)
        XCTAssertEqual(
            try context.fetch(FetchDescriptor<OutboxEntry>()).map(\.resourceId),
            changed.map(\.id),
            "exactly the changed hour is enqueued for sync")
        XCTAssertEqual(engine.pendingCount, 1)

        // Re-importing unchanged data persists and enqueues nothing.
        let again = try await health.importSteps(
            in: context, syncEngine: engine, now: now, timeZone: timeZone)
        XCTAssertTrue(again.isEmpty)
        XCTAssertEqual(try context.fetch(FetchDescriptor<OutboxEntry>()).count, 1)
        XCTAssertEqual(engine.pendingCount, 1)

        // A changed count updates the same row and coalesces the
        // same outbox entry instead of adding a second one.
        store.stepSamplesResult = [
            HealthTimedValue(value: 400, date: localDate(timeZone, day: 9, hour: 8, minute: 10)),
        ]
        store.walkingDistanceSamplesResult = []
        let updated = try await health.importSteps(
            in: context, syncEngine: engine, now: now, timeZone: timeZone)
        XCTAssertEqual(updated.count, 1)
        XCTAssertEqual(updated.first?.steps, 400)
        XCTAssertEqual(updated.first?.id, changed.first?.id)
        XCTAssertEqual(try context.fetch(FetchDescriptor<StepBucket>()).count, 1)
        XCTAssertEqual(try context.fetch(FetchDescriptor<OutboxEntry>()).count, 1)
    }

    // MARK: - Readiness defaults

    func testReadinessDefaultsFlowThroughModule() async throws {
        let timeZone = TimeZone(secondsFromGMT: -3 * 3600)!
        let day = CalendarDay(year: 2026, month: 12, day: 23)
        let store = StubHealthKitSyncStore()
        store.bodyweightKgResult = 81.5
        store.sleepIntervalsResult = [
            HealthSleepInterval(
                start: localDate(timeZone, day: 22, hour: 23),
                end: localDate(timeZone, day: 23, hour: 6)),
        ]
        let (health, _) = makeHealth(store: store, importEnabled: true)

        let defaults = try await health.readinessDefaults(
            for: day, now: localDate(timeZone, day: 23, hour: 8),
            timeZone: timeZone)
        XCTAssertEqual(defaults.bodyweightKg, 81.5)
        XCTAssertEqual(defaults.sleepHours ?? -1, 7.0, accuracy: 0.001)
        XCTAssertEqual(store.recordedBodyweightQueries.count, 1)
        XCTAssertEqual(store.recordedSleepQueryCount, 1)
    }

    // MARK: - Heart-rate import

    func testAverageHeartRateThroughModuleWindowsSamples() async throws {
        let store = StubHealthKitSyncStore()
        store.heartRateSamplesResult = [
            HealthTimedValue(value: 90, date: start.addingTimeInterval(-60)),
            HealthTimedValue(value: 140, date: start),
            HealthTimedValue(value: 160, date: start.addingTimeInterval(900)),
            HealthTimedValue(value: 150, date: end),
            HealthTimedValue(value: 180, date: end.addingTimeInterval(60)),
        ]
        let (health, _) = makeHealth(store: store, importEnabled: true)

        let samples = try await health.heartRateSamples(from: start, to: end)
        XCTAssertEqual(samples.count, 5)
        let average = try await health.averageHeartRate(from: start, to: end)
        XCTAssertEqual(average ?? -1, 150, accuracy: 0.001)
    }

    // MARK: - Workout export

    func testExportThroughModuleSavesOnceAndDeduplicates() async throws {
        let store = StubHealthKitSyncStore()
        let (health, _) = makeHealth(store: store, exportEnabled: true)
        let workout = completedWorkout()

        let first = try await health.export(workout: workout, telemetry: nil)
        XCTAssertEqual(first, .saved)
        XCTAssertEqual(store.savedWorkouts.map(\.toroWorkoutID), [workout.id])

        let second = try await health.export(workout: workout, telemetry: nil)
        XCTAssertEqual(second, .skippedDuplicate)
        XCTAssertEqual(store.savedWorkouts.count, 1)
    }

    func testExportThroughModuleSkipsNonExportableWorkouts() async throws {
        let store = StubHealthKitSyncStore()
        let (health, _) = makeHealth(store: store, exportEnabled: true)

        let outcome = try await health.export(
            workout: completedWorkout(status: .planned), telemetry: nil)
        XCTAssertNil(outcome)
        XCTAssertEqual(store.recordedExistsChecks, 0)
        XCTAssertTrue(store.savedWorkouts.isEmpty)
    }

    func testDirectExportIsGatedByModuleToggle() async throws {
        let store = StubHealthKitSyncStore()
        let (health, _) = makeHealth(store: store, exportEnabled: true)
        let pending = try XCTUnwrap(HealthKitSync.makeExport(
            workout: completedWorkout(), telemetry: nil))

        let saved = try await health.export(pending)
        XCTAssertEqual(saved, .saved)

        let (offHealth, _) = makeHealth(store: store)
        let disabled = try await offHealth.export(pending)
        XCTAssertEqual(disabled, .disabled)
        XCTAssertEqual(store.savedWorkouts.count, 1)
    }
}
