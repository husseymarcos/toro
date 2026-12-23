import Foundation
import SwiftData
import XCTest
@testable import ToroKit

/// Hourly step buckets (#80): sample bucketing into local
/// hours, deterministic bucket ids, the gated import over a
/// stubbed store, and local persistence — the same stubbed-
/// store proof pattern as HealthKitSyncTests (#63).
@MainActor
final class StepsTests: XCTestCase {
    private let buenosAires = TimeZone(identifier: "America/Argentina/Buenos_Aires")!

    /// A date at an exact local wall-clock time in `timeZone`.
    private func localDate(
        _ timeZone: TimeZone, day: Int, hour: Int, minute: Int = 0
    ) -> Date {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        return calendar.date(from: DateComponents(
            year: 2026, month: 12, day: day, hour: hour, minute: minute))!
    }

    // MARK: - Bucketing

    func testBucketsSumSamplesIntoLocalHours() {
        let tz = buenosAires
        let steps = [
            HealthTimedValue(value: 120, date: localDate(tz, day: 9, hour: 8, minute: 10)),
            HealthTimedValue(value: 200, date: localDate(tz, day: 9, hour: 8, minute: 45)),
            HealthTimedValue(value: 50, date: localDate(tz, day: 9, hour: 9)),
            // Negative junk never counts.
            HealthTimedValue(value: -30, date: localDate(tz, day: 9, hour: 9, minute: 30)),
        ]
        let distance = [
            HealthTimedValue(value: 100.5, date: localDate(tz, day: 9, hour: 8, minute: 15)),
            HealthTimedValue(value: 149.5, date: localDate(tz, day: 9, hour: 8, minute: 50)),
        ]

        let buckets = StepBuckets.buckets(
            steps: steps, distance: distance,
            from: localDate(tz, day: 9, hour: 0), to: localDate(tz, day: 9, hour: 23, minute: 59),
            timeZone: tz)

        XCTAssertEqual(buckets, [
            HourlyStepBucket(
                date: CalendarDay(year: 2026, month: 12, day: 9),
                hour: 8, steps: 320, distanceM: 250),
            HourlyStepBucket(
                date: CalendarDay(year: 2026, month: 12, day: 9),
                hour: 9, steps: 50, distanceM: nil),
        ])
    }

    func testBucketsUseLocalDayNotUTC() {
        // 01:30 in Buenos Aires (UTC-3) is 04:30 UTC the same
        // calendar day here, but 23:30 local the night before
        // must file under the previous local day.
        let tz = buenosAires
        let lateNight = localDate(tz, day: 8, hour: 23, minute: 30)
        let buckets = StepBuckets.buckets(
            steps: [HealthTimedValue(value: 10, date: lateNight)],
            distance: [],
            from: localDate(tz, day: 8, hour: 0), to: localDate(tz, day: 9, hour: 0),
            timeZone: tz)

        XCTAssertEqual(buckets, [
            HourlyStepBucket(
                date: CalendarDay(year: 2026, month: 12, day: 8),
                hour: 23, steps: 10, distanceM: nil),
        ])
    }

    func testBucketsExcludeSamplesOutsideRange() {
        let tz = buenosAires
        let from = localDate(tz, day: 9, hour: 8)
        let to = localDate(tz, day: 9, hour: 9)
        let buckets = StepBuckets.buckets(
            steps: [
                HealthTimedValue(value: 999, date: localDate(tz, day: 9, hour: 7)),
                HealthTimedValue(value: 10, date: localDate(tz, day: 9, hour: 8, minute: 30)),
            ],
            distance: [],
            from: from, to: to, timeZone: tz)

        XCTAssertEqual(buckets.map(\.steps), [10])
    }

    func testBucketIDsAreDeterministicAndDistinctPerHour() {
        let day = CalendarDay(year: 2026, month: 12, day: 9)
        let first = StepBuckets.bucketID(date: day, hour: 8)
        XCTAssertEqual(first, StepBuckets.bucketID(date: day, hour: 8))
        XCTAssertNotEqual(first, StepBuckets.bucketID(date: day, hour: 9))
        XCTAssertNotEqual(
            first,
            StepBuckets.bucketID(
                date: CalendarDay(year: 2026, month: 12, day: 10), hour: 8))
    }

    func testDailyTotalsSumHourlyBuckets() {
        let totals = StepBuckets.dailyTotals([
            HourlyStepBucket(
                date: CalendarDay(year: 2026, month: 12, day: 9),
                hour: 8, steps: 320, distanceM: 250),
            HourlyStepBucket(
                date: CalendarDay(year: 2026, month: 12, day: 9),
                hour: 9, steps: 50, distanceM: nil),
            HourlyStepBucket(
                date: CalendarDay(year: 2026, month: 12, day: 8),
                hour: 18, steps: 200, distanceM: 150),
        ])

        XCTAssertEqual(totals.count, 2)
        XCTAssertEqual(totals[0].date, CalendarDay(year: 2026, month: 12, day: 8))
        XCTAssertEqual(totals[0].steps, 200)
        XCTAssertEqual(totals[0].distanceM, 150)
        XCTAssertEqual(totals[1].date, CalendarDay(year: 2026, month: 12, day: 9))
        XCTAssertEqual(totals[1].steps, 370)
        XCTAssertEqual(totals[1].distanceM, 250)
    }

    // MARK: - Gated import over the stubbed store

    func testImportBucketsGatedByToggleAndAvailability() async throws {
        let tz = buenosAires
        let from = localDate(tz, day: 9, hour: 0)
        let to = localDate(tz, day: 9, hour: 23, minute: 59)
        let store = StubHealthKitSyncStore()
        store.stepSamplesResult = [
            HealthTimedValue(value: 100, date: localDate(tz, day: 9, hour: 8)),
        ]
        store.walkingDistanceSamplesResult = [
            HealthTimedValue(value: 80, date: localDate(tz, day: 9, hour: 8, minute: 30)),
        ]

        let disabled = try await StepBuckets.importBuckets(
            from: from, to: to, store: store, enabled: false, timeZone: tz)
        XCTAssertTrue(disabled.isEmpty)
        XCTAssertEqual(store.recordedStepQueryCount, 0)

        store.available = false
        let unavailable = try await StepBuckets.importBuckets(
            from: from, to: to, store: store, enabled: true, timeZone: tz)
        XCTAssertTrue(unavailable.isEmpty)
        XCTAssertEqual(store.recordedStepQueryCount, 0)

        store.available = true
        let imported = try await StepBuckets.importBuckets(
            from: from, to: to, store: store, enabled: true, timeZone: tz)
        XCTAssertEqual(imported, [
            HourlyStepBucket(
                date: CalendarDay(year: 2026, month: 12, day: 9),
                hour: 8, steps: 100, distanceM: 80),
        ])
        XCTAssertEqual(store.recordedStepQueryCount, 1)
        XCTAssertEqual(store.recordedDistanceQueryCount, 1)
    }

    // MARK: - Persistence

    func testPersistCreatesThenOnlyReturnsChangedRows() throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let now = localDate(buenosAires, day: 9, hour: 20)
        let bucket = HourlyStepBucket(
            date: CalendarDay(year: 2026, month: 12, day: 9),
            hour: 8, steps: 320, distanceM: 250)

        let created = try StepBuckets.persist([bucket], in: context, now: now)
        XCTAssertEqual(created.count, 1)
        XCTAssertEqual(created.first?.id, StepBuckets.bucketID(date: bucket.date, hour: 8))
        XCTAssertEqual(created.first?.steps, 320)

        // Re-importing the same hour unchanged is a no-op: no
        // DTO to enqueue, and the stored row keeps its write time.
        let again = try StepBuckets.persist([bucket], in: context, now: now.addingTimeInterval(3600))
        XCTAssertTrue(again.isEmpty)

        // A changed count updates the same row and returns it.
        var changedBucket = bucket
        changedBucket.steps = 400
        let changed = try StepBuckets.persist([changedBucket], in: context, now: now.addingTimeInterval(7200))
        XCTAssertEqual(changed.count, 1)
        XCTAssertEqual(changed.first?.steps, 400)
        XCTAssertEqual(changed.first?.id, created.first?.id)

        let rows = try context.fetch(FetchDescriptor<StepBucket>())
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(rows.first?.steps, 400)
    }

    func testStepGoalSaveAndClearRoundTrips() throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let now = localDate(buenosAires, day: 9, hour: 20)

        XCTAssertNil(StepGoalStore.liveGoal(in: try context.fetch(FetchDescriptor<AppSettings>())))

        let saved = try StepGoalStore.save(goal: 8000, in: context, now: now)
        XCTAssertEqual(saved.id, AppSettingsDTO.singletonID)
        XCTAssertEqual(saved.dailyStepGoal, 8000)
        XCTAssertEqual(
            StepGoalStore.liveGoal(in: try context.fetch(FetchDescriptor<AppSettings>())),
            8000)

        let cleared = try StepGoalStore.save(
            goal: nil, in: context, now: now.addingTimeInterval(60))
        XCTAssertNil(cleared.dailyStepGoal)
        XCTAssertNil(StepGoalStore.liveGoal(in: try context.fetch(FetchDescriptor<AppSettings>())))

        // Still one singleton row: clearing updates, never duplicates.
        XCTAssertEqual(try context.fetch(FetchDescriptor<AppSettings>()).count, 1)
    }

    func testSingletonIDMatchesBackendContract() {
        XCTAssertEqual(
            AppSettingsDTO.singletonID.uuidString.lowercased(),
            "5a17e771-0080-4000-8000-000000000080")
    }
}
