import XCTest
@testable import ToroKit

/// Rest timer (#36): end-date arithmetic with injected dates (the
/// backgrounding acceptance), ±15 s adjusts, the rest_sec default,
/// and the one-shot 10 s/zero alerts.
final class RestTimerTests: XCTestCase {
    private let epoch = Date(timeIntervalSince1970: 0)

    // Acceptance: timer correct after the app is backgrounded for
    // the whole rest. No ticks are counted — injecting a later
    // `now` past `endsAt` must read as expired, and injecting one
    // mid-rest must read exactly the seconds left.
    func testRemainingComesFromEndDateNotTicks() {
        let timer = RestTimer.start(restSec: 180, at: epoch)!
        XCTAssertEqual(timer.remaining(at: epoch), 180)
        XCTAssertEqual(timer.remaining(at: epoch.addingTimeInterval(60)), 120)
        XCTAssertEqual(timer.remaining(at: epoch.addingTimeInterval(179)), 1)
        XCTAssertFalse(timer.isExpired(at: epoch.addingTimeInterval(179)))

        // Backgrounded for the whole rest (and beyond): still zero.
        XCTAssertEqual(timer.remaining(at: epoch.addingTimeInterval(180)), 0)
        XCTAssertTrue(timer.isExpired(at: epoch.addingTimeInterval(180)))
        XCTAssertEqual(timer.remaining(at: epoch.addingTimeInterval(600)), 0)
        XCTAssertEqual(timer.remainingText(at: epoch.addingTimeInterval(600)), "0:00")
    }

    func testStartFallsBackToDefaultAndSkipsZeroRest() {
        let unset = RestTimer.start(restSec: nil, at: epoch)
        XCTAssertEqual(unset?.duration, RestTimer.defaultRestSeconds)
        XCTAssertEqual(unset?.endsAt, epoch.addingTimeInterval(90))

        XCTAssertEqual(RestTimer.start(restSec: 120, at: epoch)?.duration, 120)
        XCTAssertNil(RestTimer.start(restSec: 0, at: epoch), "Zero rest starts no timer")
        XCTAssertNil(RestTimer.start(restSec: -30, at: epoch))
    }

    func testAdjustMovesEndByDeltaAndClampsAtNow() {
        let timer = RestTimer.start(restSec: 90, at: epoch)!
        let now = epoch.addingTimeInterval(30)

        let extended = timer.adjusted(by: RestTimer.adjustStep, at: now)
        XCTAssertEqual(extended.endsAt, epoch.addingTimeInterval(105))
        XCTAssertEqual(extended.remaining(at: now), 75)
        XCTAssertEqual(extended.startedAt, epoch)

        let trimmed = timer.adjusted(by: -RestTimer.adjustStep, at: now)
        XCTAssertEqual(trimmed.endsAt, epoch.addingTimeInterval(75))
        XCTAssertEqual(trimmed.remaining(at: now), 45)

        // Trimming past expiry expires at `now`, never in the past.
        let lateNow = epoch.addingTimeInterval(85)
        let expired = timer.adjusted(by: -RestTimer.adjustStep, at: lateNow)
        XCTAssertEqual(expired.endsAt, lateNow)
        XCTAssertTrue(expired.isExpired(at: lateNow))

        // Extending an expired rest by more than the overrun re-arms it.
        let rearmed = expired.adjusted(
            by: RestTimer.adjustStep, at: epoch.addingTimeInterval(90))
        XCTAssertEqual(rearmed.remaining(at: epoch.addingTimeInterval(90)), 10)
    }

    func testAlertsFireOnceAtTenSecondsAndAtZeroAndRearm() {
        var alerts = RestTimerAlerts()
        let timer = RestTimer.start(restSec: 30, at: epoch)!

        XCTAssertEqual(alerts.alerts(for: timer, at: epoch), [])
        XCTAssertEqual(
            alerts.alerts(for: timer, at: epoch.addingTimeInterval(19)), [])
        XCTAssertEqual(
            alerts.alerts(for: timer, at: epoch.addingTimeInterval(20)),
            [.tenSecondsRemaining])
        // Same crossing observed again: no repeat.
        XCTAssertEqual(
            alerts.alerts(for: timer, at: epoch.addingTimeInterval(21)), [])
        XCTAssertEqual(
            alerts.alerts(for: timer, at: epoch.addingTimeInterval(29)), [])
        XCTAssertEqual(
            alerts.alerts(for: timer, at: epoch.addingTimeInterval(30)),
            [.finished])
        XCTAssertEqual(
            alerts.alerts(for: timer, at: epoch.addingTimeInterval(60)), [])

        // Extending back above 10 s re-arms the warning: endsAt
        // 30+60=90, so 59 s left at t=31 re-arms and 10 s left at
        // t=80 fires again.
        let extended = timer.adjusted(by: 60, at: epoch.addingTimeInterval(30))
        XCTAssertEqual(
            alerts.alerts(for: extended, at: epoch.addingTimeInterval(31)), [])
        XCTAssertEqual(
            alerts.alerts(for: extended, at: epoch.addingTimeInterval(80)),
            [.tenSecondsRemaining])
    }

    func testAttributesRoundTripThroughCodable() throws {
        let workoutID = UUID()
        let attributes = RestTimerAttributes(
            workoutID: workoutID, exerciseName: "Bench Press",
            nextSetLabel: "Set 2", startedAt: epoch)

        let data = try JSONEncoder().encode(attributes)
        let decoded = try JSONDecoder().decode(RestTimerAttributes.self, from: data)

        XCTAssertEqual(decoded.workoutID, workoutID)
        XCTAssertEqual(decoded.exerciseName, "Bench Press")
        XCTAssertEqual(decoded.nextSetLabel, "Set 2")
        XCTAssertEqual(decoded.startedAt, epoch)
    }
}
