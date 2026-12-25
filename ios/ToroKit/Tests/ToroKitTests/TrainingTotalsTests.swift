import Foundation
import XCTest
import ToroKit

final class TrainingTotalsTests: XCTestCase {
    private let start = Date(timeIntervalSince1970: 1_800_000_000)

    private func workout(
        _ status: WorkoutStatus = .completed, duration: Int? = nil,
        ended: TimeInterval? = nil, deleted: Bool = false
    ) -> WorkoutDTO {
        WorkoutDTO(
            id: UUID(), discipline: .lift, title: "W", status: status,
            startedAt: start, endedAt: ended.map { start.addingTimeInterval($0) },
            durationSec: duration, createdAt: start, updatedAt: start,
            deletedAt: deleted ? start : nil, clientUpdatedAt: start)
    }

    func testCountsOnlyLiveCompletedWorkouts() {
        let totals = TrainingTotals(workouts: [
            workout(duration: 90), workout(duration: 90),
            workout(.planned, duration: 600), workout(duration: 600, deleted: true),
        ])
        XCTAssertEqual(totals.workouts, 2)
        // Seconds add up before rounding: 90 s + 90 s is 3 min, not 2.
        XCTAssertEqual(totals.minutes, 3)
    }

    func testFallsBackToStartAndEndWithoutADuration() {
        XCTAssertEqual(TrainingTotals(workouts: [workout(ended: 1800)]).minutes, 30)
        XCTAssertEqual(TrainingTotals(workouts: [workout()]).minutes, 0)
        XCTAssertEqual(TrainingTotals(workouts: [workout(ended: 20)]).minutes, 1)
    }
}

final class ReadinessAdviceTests: XCTestCase {
    private func easy(_ sleep: Double?, _ soreness: Int?, _ energy: Int?) -> Bool {
        ReadinessAdvice.shouldTakeItEasy(
            sleepHours: sleep, soreness15: soreness, energy15: energy)
    }

    func testOneBadSignalIsEnough() {
        XCTAssertTrue(easy(5.5, 1, 5))
        XCTAssertTrue(easy(8, 4, 5))
        XCTAssertTrue(easy(8, 1, 2))
    }

    func testLimitsAndMissingValues() {
        XCTAssertFalse(easy(6, 3, 3))
        XCTAssertFalse(easy(nil, nil, nil))
    }
}
