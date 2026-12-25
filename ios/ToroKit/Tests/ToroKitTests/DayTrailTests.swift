import Foundation
import XCTest
import ToroKit

final class DayTrailTests: XCTestCase {
    private let today = CalendarDay(year: 2026, month: 12, day: 24)
    private let buenosAires = TimeZone(secondsFromGMT: -3 * 3600)!

    private func uuid(_ n: Int) -> UUID {
        UUID(uuidString: String(format: "00000000-0000-4000-8000-%012d", n))!
    }

    /// UTC time on 24 December 2026; hours past 23 roll over.
    private func utc(_ hour: Int) -> Date {
        today.date.addingTimeInterval(TimeInterval(hour * 3600))
    }

    private func workout(
        _ n: Int, _ discipline: Discipline = .lift, status: WorkoutStatus = .planned,
        day: CalendarDay? = nil, started: Date? = nil, ended: Date? = nil,
        created: Int = 0, deleted: Bool = false
    ) -> WorkoutDTO {
        WorkoutDTO(
            id: uuid(n), discipline: discipline, title: "W\(n)",
            scheduledDate: day ?? today, status: status,
            startedAt: started, endedAt: ended,
            createdAt: utc(created), updatedAt: utc(created),
            deletedAt: deleted ? utc(1) : nil, clientUpdatedAt: utc(created))
    }

    private func trail(
        _ workouts: [WorkoutDTO] = [], checkedIn: Bool = false,
        steps: Int = 0, goal: Int? = nil
    ) -> DayTrail {
        DayTrail(
            workouts: workouts, checkedIn: checkedIn, steps: steps,
            stepGoal: goal, today: today, timeZone: buenosAires)
    }

    func testOpenDayGoesFromCheckinToFinish() {
        XCTAssertEqual(trail().stops.map(\.kind), [.checkin, .finish])
        XCTAssertEqual(trail().current.kind, .checkin)
        XCTAssertEqual(trail(checkedIn: true).current.kind, .finish)
    }

    func testPlannedSessionsFollowPlanOrder() {
        let day = trail([workout(2, created: 2), workout(1, .run, created: 1)], checkedIn: true)
        XCTAssertEqual(
            day.stops.map(\.kind),
            [.checkin, .workout(uuid(1)), .workout(uuid(2)), .finish])
        XCTAssertEqual(day.current.kind, .workout(uuid(1)))
    }

    func testFinishingTheSecondSessionFirstKeepsThePathContiguous() {
        let day = trail([
            workout(1, .run, created: 1),
            workout(2, status: .completed, started: utc(14), ended: utc(15), created: 2),
        ], checkedIn: true)
        XCTAssertEqual(
            day.stops.map(\.kind),
            [.checkin, .workout(uuid(2)), .workout(uuid(1)), .finish])
        XCTAssertEqual(day.currentIndex, 2)
        XCTAssertEqual(day.completedSessionCount, 1)
    }

    func testActiveLiftComesBeforePlannedEvenFromAnotherDay() {
        let yesterday = CalendarDay(year: 2026, month: 12, day: 23)
        let day = trail([
            workout(1, .run), workout(2, day: yesterday, started: utc(12), created: 5),
        ])
        XCTAssertEqual(day.current.kind, .workout(uuid(2)))
        XCTAssertEqual(day.sessionCount, 2)
    }

    func testSkippedCheckinDoesNotBlockTheFinish() {
        let day = trail([workout(1, status: .completed, started: utc(14), ended: utc(15))])
        XCTAssertEqual(day.current.kind, .finish)
        XCTAssertFalse(day.stops[0].isDone)
    }

    func testCompletedDayIsTheLocalDayItEnded() {
        // 22:00 on the 24th in UTC-3 is already the 25th in UTC.
        let late = workout(1, status: .completed, started: utc(24), ended: utc(25))
        XCTAssertEqual(trail([late]).completedSessionCount, 1)
        // 23:00 on the 23rd in UTC-3 is the 24th in UTC.
        let yesterday = workout(2, status: .completed, started: utc(1), ended: utc(2))
        XCTAssertEqual(trail([yesterday]).sessionCount, 0)
    }

    func testStepGoalIsAStopOnlyWithoutSessions() {
        let walking = trail(checkedIn: true, steps: 4210, goal: 8000)
        XCTAssertEqual(walking.current.kind, .steps)
        XCTAssertEqual(trail(checkedIn: true, steps: 8000, goal: 8000).current.kind, .finish)
        XCTAssertFalse(trail([workout(1)], goal: 8000).stops.contains { $0.kind == .steps })
    }

    func testIgnoresDeletedSkippedAndOtherDays() {
        let tomorrow = CalendarDay(year: 2026, month: 12, day: 25)
        let day = trail([
            workout(1, deleted: true), workout(2, status: .skipped), workout(3, day: tomorrow),
        ])
        XCTAssertEqual(day.sessionCount, 0)
    }
}
