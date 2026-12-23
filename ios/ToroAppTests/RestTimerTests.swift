import XCTest
import ToroKit
@testable import ToroApp

/// Records ActivityKit calls instead of touching the system, so the
/// rest-timer lifecycle is provable in unit tests.
final class FakeRestActivityBackend: RestActivityBackend {
    typealias Handle = Int

    var areActivitiesEnabled = true
    private(set) var starts: [(RestTimerAttributes, RestTimerContentState)] = []
    private(set) var updates: [RestTimerContentState] = []
    private(set) var ends: [(RestTimerContentState, Bool)] = []
    /// When set, `end` suspends until the gate is released, so tests
    /// can interleave a Skip mid-replacement.
    var endGate: (() async -> Void)?

    func start(
        attributes: RestTimerAttributes,
        state: RestTimerContentState
    ) -> Int? {
        guard areActivitiesEnabled else { return nil }
        starts.append((attributes, state))
        return starts.count
    }

    func update(_ handle: Int, state: RestTimerContentState) async {
        updates.append(state)
    }

    func end(
        _ handle: Int,
        state: RestTimerContentState,
        dismissImmediately: Bool
    ) async {
        if let endGate {
            await endGate()
        }
        ends.append((state, dismissImmediately))
    }
}

@MainActor
final class RestTimerControllerTests: XCTestCase {
    private let epoch = Date(timeIntervalSince1970: 0)
    private let workoutID = UUID()

    private func timer(restSec: Int? = 180) -> RestTimer {
        RestTimer.start(restSec: restSec, at: epoch)!
    }

    // Acceptance: starts on set completion, updates on ±15 s, ends
    // on skip/finish.
    func testStartAdjustFinishLifecycle() async {
        let backend = FakeRestActivityBackend()
        let controller = RestTimerController(backend: backend)

        await controller.start(
            timer: timer(), workoutID: workoutID,
            exerciseName: "Bench Press", nextSetLabel: "Set 2")
        XCTAssertTrue(controller.isActive)
        XCTAssertEqual(backend.starts.count, 1)
        XCTAssertEqual(backend.starts.first?.0.workoutID, workoutID)
        XCTAssertEqual(backend.starts.first?.0.exerciseName, "Bench Press")
        XCTAssertEqual(backend.starts.first?.0.nextSetLabel, "Set 2")
        XCTAssertEqual(
            backend.starts.first?.1.endsAt, epoch.addingTimeInterval(180))

        // +15 s pushes the new end at once; −15 s moves it back.
        let now = epoch.addingTimeInterval(30)
        let extended = await controller.adjust(by: 15, at: now)
        XCTAssertEqual(extended?.endsAt, epoch.addingTimeInterval(195))
        XCTAssertEqual(backend.updates.last?.endsAt, epoch.addingTimeInterval(195))

        let trimmed = await controller.adjust(by: -15, at: now)
        XCTAssertEqual(trimmed?.endsAt, epoch.addingTimeInterval(180))
        XCTAssertEqual(backend.updates.last?.endsAt, epoch.addingTimeInterval(180))
        XCTAssertEqual(backend.updates.count, 2)

        await controller.finish()
        XCTAssertFalse(controller.isActive)
        XCTAssertNil(controller.currentTimer)
        XCTAssertEqual(backend.ends.count, 1)
        XCTAssertEqual(backend.ends.first?.0.endsAt, epoch.addingTimeInterval(180))
        XCTAssertEqual(backend.ends.first?.1, true)

        // Adjusts and finishes after the end are inert; a new rest
        // can start fresh afterwards.
        let afterEnd = await controller.adjust(by: 15, at: now)
        XCTAssertNil(afterEnd)
        await controller.finish()
        XCTAssertEqual(backend.updates.count, 2)
        XCTAssertEqual(backend.ends.count, 1)

        await controller.start(
            timer: timer(restSec: 90), workoutID: workoutID,
            exerciseName: "Row", nextSetLabel: "Set 2")
        XCTAssertEqual(backend.starts.count, 2)
        XCTAssertTrue(controller.isActive)
    }

    func testStartReplacesRunningRest() async {
        let backend = FakeRestActivityBackend()
        let controller = RestTimerController(backend: backend)

        await controller.start(
            timer: timer(), workoutID: workoutID,
            exerciseName: "Bench Press", nextSetLabel: "Set 2")
        await controller.start(
            timer: timer(restSec: 60), workoutID: workoutID,
            exerciseName: "Bench Press", nextSetLabel: "Set 3")

        XCTAssertEqual(backend.starts.count, 2)
        XCTAssertEqual(backend.ends.count, 1, "Previous rest ends immediately")
        XCTAssertEqual(backend.ends.first?.1, true)
        XCTAssertEqual(controller.currentTimer?.endsAt, epoch.addingTimeInterval(60))
        XCTAssertTrue(controller.isActive)
    }

    func testDisabledActivitiesStillAdjustLocally() async {
        let backend = FakeRestActivityBackend()
        backend.areActivitiesEnabled = false
        let controller = RestTimerController(backend: backend)

        await controller.start(
            timer: timer(), workoutID: workoutID,
            exerciseName: "Bench Press", nextSetLabel: "Set 2")
        XCTAssertFalse(controller.isActive)
        XCTAssertEqual(controller.currentTimer?.endsAt, epoch.addingTimeInterval(180))

        // The in-app ±15 s controls must work without an activity.
        let adjusted = await controller.adjust(by: 15, at: epoch)
        XCTAssertEqual(adjusted?.endsAt, epoch.addingTimeInterval(195))
        XCTAssertEqual(controller.currentTimer, adjusted)

        await controller.finish()
        XCTAssertNil(controller.currentTimer)
        XCTAssertTrue(backend.starts.isEmpty)
        XCTAssertTrue(backend.updates.isEmpty)
        XCTAssertTrue(backend.ends.isEmpty)
    }

    /// A one-shot gate for the fake's suspended `end`.
    /// `waitUntilEntered` cooperatively yields until the gate is
    /// reached or a deadline passes (an XCTWaiter wait would block
    /// the MainActor these async tests run on), and `release` works
    /// even before the continuation registers — so a test that
    /// never reaches the gate fails an assertion instead of hanging.
    private func suspendingGate() -> (
        gate: () async -> Void, release: () -> Void,
        waitUntilEntered: () async -> Void, didEnter: () -> Bool
    ) {
        var continuation: CheckedContinuation<Void, Never>?
        var entered = false
        var released = false
        let gate: () async -> Void = {
            entered = true
            if !released {
                await withCheckedContinuation { continuation = $0 }
            }
        }
        let release: () -> Void = {
            released = true
            continuation?.resume()
            continuation = nil
        }
        let waitUntilEntered: () async -> Void = {
            let deadline = Date().addingTimeInterval(3)
            while !entered && Date() < deadline {
                await Task.yield()
            }
        }
        return (gate, release, waitUntilEntered, { entered })
    }

    // Skip landing while a replacement still awaits the old
    // activity's end must not resurrect the new rest afterwards.
    func testSkipDuringReplacementDoesNotResurrect() async {
        let backend = FakeRestActivityBackend()
        let controller = RestTimerController(backend: backend)
        await controller.start(
            timer: timer(), workoutID: workoutID,
            exerciseName: "Bench Press", nextSetLabel: "Set 2")
        XCTAssertEqual(backend.starts.count, 1)

        let (gate, release, waitUntilEntered, didEnter) = suspendingGate()
        backend.endGate = gate
        let replacement = Task {
            await controller.start(
                timer: self.timer(restSec: 60), workoutID: self.workoutID,
                exerciseName: "Bench Press", nextSetLabel: "Set 3")
        }
        await waitUntilEntered()
        XCTAssertTrue(didEnter(), "Replacement should be ending activity 1")

        controller.finishImmediately()
        release()
        await replacement.value

        XCTAssertEqual(backend.starts.count, 1, "Skipped replacement must not start")
        XCTAssertFalse(controller.isActive)
        XCTAssertNil(controller.currentTimer)
    }

    // Adjusting the replacement rest while the old activity is
    // still ending must not cancel its start: the activity begins
    // (or is updated) with the latest end date.
    func testAdjustDuringReplacementStillStartsActivity() async {
        let backend = FakeRestActivityBackend()
        let controller = RestTimerController(backend: backend)
        await controller.start(
            timer: timer(), workoutID: workoutID,
            exerciseName: "Bench Press", nextSetLabel: "Set 2")

        let (gate, release, waitUntilEntered, didEnter) = suspendingGate()
        backend.endGate = gate
        let replacement = Task {
            await controller.start(
                timer: self.timer(restSec: 60), workoutID: self.workoutID,
                exerciseName: "Bench Press", nextSetLabel: "Set 3")
        }
        await waitUntilEntered()
        XCTAssertTrue(didEnter(), "Replacement should be ending activity 1")

        // Synchronous adjust before the gate releases: the queued
        // start must pick up this latest end date.
        let adjusted = controller.adjustImmediately(by: 15, at: epoch)
        release()
        await replacement.value

        XCTAssertEqual(adjusted?.endsAt, epoch.addingTimeInterval(75))
        XCTAssertEqual(backend.starts.count, 2, "Replacement activity must start")
        XCTAssertEqual(
            backend.starts.last?.1.endsAt, epoch.addingTimeInterval(75),
            "Second start receives the adjusted end date")
        XCTAssertTrue(controller.isActive)
        XCTAssertEqual(controller.currentTimer?.endsAt, epoch.addingTimeInterval(75))
    }
}
