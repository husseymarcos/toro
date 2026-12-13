import XCTest
import ToroKit
@testable import ToroApp

/// Records ActivityKit calls instead of touching the system, so
/// lifecycle behaviour is provable in unit tests.
final class FakeRunActivityBackend: RunActivityBackend {
    typealias Handle = Int

    var areActivitiesEnabled = true
    private(set) var starts: [(RunActivityAttributes, RunActivityContentState)] = []
    private(set) var updates: [RunActivityContentState] = []
    private(set) var ends: [(RunActivityContentState, Bool)] = []

    func start(
        attributes: RunActivityAttributes,
        state: RunActivityContentState
    ) -> Int? {
        guard areActivitiesEnabled else { return nil }
        starts.append((attributes, state))
        return starts.count
    }

    func update(_ handle: Int, state: RunActivityContentState) async {
        updates.append(state)
    }

    func end(
        _ handle: Int,
        state: RunActivityContentState,
        dismissImmediately: Bool
    ) async {
        ends.append((state, dismissImmediately))
    }
}

@MainActor
final class RunLiveActivityControllerTests: XCTestCase {
    private let epoch = Date(timeIntervalSince1970: 0)

    private func state(stepIndex: Int = 0, isPaused: Bool = false) -> RunActivityContentState {
        RunActivityContentState(
            stepType: .interval, stepIndex: stepIndex, stepCount: 3,
            targetType: .time, remainingValue: 30,
            elapsedSeconds: 120, distanceMeters: 500,
            paceSecPerKm: 300, isPaused: isPaused)
    }

    func testStartUpdateFinishLifecycle() async {
        let backend = FakeRunActivityBackend()
        let controller = RunLiveActivityController(backend: backend)

        controller.start(title: "Interval run", startedAt: epoch, initialState: state())
        XCTAssertTrue(controller.isActive)
        XCTAssertEqual(backend.starts.count, 1)
        XCTAssertEqual(backend.starts.first?.0.title, "Interval run")
        XCTAssertEqual(backend.starts.first?.0.startedAt, epoch)

        // Starting again while active is a no-op.
        controller.start(title: "Again", startedAt: epoch, initialState: state())
        XCTAssertEqual(backend.starts.count, 1)

        // Routine updates throttle to 5 s; step changes go at once.
        await controller.update(state(), now: epoch.addingTimeInterval(4))
        XCTAssertTrue(backend.updates.isEmpty)
        await controller.update(state(), now: epoch.addingTimeInterval(5))
        XCTAssertEqual(backend.updates.count, 1)
        await controller.update(state(stepIndex: 1), now: epoch.addingTimeInterval(6))
        XCTAssertEqual(backend.updates.count, 2)
        XCTAssertEqual(backend.updates.last?.stepIndex, 1)

        await controller.finish(state(stepIndex: 2))
        XCTAssertFalse(controller.isActive)
        XCTAssertEqual(backend.ends.count, 1)
        XCTAssertEqual(backend.ends.first?.0.stepIndex, 2)
        XCTAssertEqual(backend.ends.first?.1, false)

        // Updates after finish are dropped; a new run can start fresh.
        await controller.update(state(), now: epoch.addingTimeInterval(60))
        XCTAssertEqual(backend.updates.count, 2)
        controller.start(title: "New run", startedAt: epoch, initialState: state())
        XCTAssertEqual(backend.starts.count, 2)
        await controller.finish(state(), dismissImmediately: true)
        XCTAssertEqual(backend.ends.last?.1, true)
    }

    func testDisabledActivitiesStayInert() async {
        let backend = FakeRunActivityBackend()
        backend.areActivitiesEnabled = false
        let controller = RunLiveActivityController(backend: backend)

        controller.start(title: "Interval run", startedAt: epoch, initialState: state())
        XCTAssertFalse(controller.isActive)
        await controller.update(state(), now: epoch.addingTimeInterval(10))
        await controller.finish(state())
        XCTAssertTrue(backend.starts.isEmpty)
        XCTAssertTrue(backend.updates.isEmpty)
        XCTAssertTrue(backend.ends.isEmpty)
    }
}

@MainActor
final class RunLiveActivitySessionTests: XCTestCase {
    private let epoch = Date(timeIntervalSince1970: 0)

    private func fix(at seconds: TimeInterval, latitude: Double) -> RunSample {
        RunSample(
            timestamp: epoch.addingTimeInterval(seconds),
            latitude: latitude,
            longitude: 0,
            horizontalAccuracyMeters: 5
        )
    }

    private func waitUntil(
        _ condition: () -> Bool,
        timeout: TimeInterval = 3
    ) async -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if condition() { return true }
            try? await Task.sleep(for: .milliseconds(10))
        }
        return condition()
    }

    // Acceptance: starts with the run, reflects pause and step change,
    // ends on finish.
    func testStructuredSessionLifecycle() async {
        let backend = FakeRunActivityBackend()
        let controller = RunLiveActivityController(backend: backend)
        let steps = [
            EnduranceStep(index: 0, type: .warmup, targetType: .time, targetValue: 60),
            EnduranceStep(index: 1, type: .interval, targetType: .distance, targetValue: 1000),
        ]
        let session = RunLiveActivitySession(steps: steps, controller: controller)
        let recorder = RunRecorder()
        session.attach(to: recorder)

        recorder.beginRecording()
        // Feed samples across the 60 s warmup boundary synchronously,
        // before any await: the simulator may deliver a real fix once
        // this test suspends, and its current timestamp would make the
        // recorder filter reject these epoch-based synthetics.
        for index in 0...7 {
            recorder.ingest(fix(
                at: TimeInterval(index * 10), latitude: Double(index) * 0.001))
        }
        let started = await waitUntil { backend.starts.count == 1 }
        XCTAssertTrue(started)
        XCTAssertEqual(backend.starts.first?.0.title, "Structured run")
        let stepped = await waitUntil {
            backend.updates.contains { $0.stepIndex == 1 }
        }
        XCTAssertTrue(stepped, "step change should push an update immediately")

        recorder.pause()
        let pausedSeen = await waitUntil { backend.updates.last?.isPaused == true }
        XCTAssertTrue(pausedSeen)

        recorder.resume()
        _ = recorder.stop()
        let ended = await waitUntil { backend.ends.count == 1 }
        XCTAssertTrue(ended)
        XCTAssertEqual(backend.ends.first?.1, false, "finish lingers briefly")
        XCTAssertFalse(controller.isActive)
        session.detach()
    }

    func testFreeRunSessionUsesFreeRunTitleAndEndsOnStop() async {
        let backend = FakeRunActivityBackend()
        let controller = RunLiveActivityController(backend: backend)
        let session = RunLiveActivitySession(controller: controller)
        let recorder = RunRecorder()
        session.attach(to: recorder)

        recorder.beginRecording()
        let started = await waitUntil { backend.starts.count == 1 }
        XCTAssertTrue(started)
        XCTAssertEqual(backend.starts.first?.0.title, "Free run")
        XCTAssertNil(backend.starts.first?.1.stepType)

        recorder.ingest(fix(at: 0, latitude: 0))
        recorder.ingest(fix(at: 10, latitude: 0.001))
        _ = recorder.stop()
        let ended = await waitUntil { backend.ends.count == 1 }
        XCTAssertTrue(ended)
        session.detach()
    }

    func testDetachDismissesImmediately() async {
        let backend = FakeRunActivityBackend()
        let controller = RunLiveActivityController(backend: backend)
        let session = RunLiveActivitySession(controller: controller)
        let recorder = RunRecorder()
        session.attach(to: recorder)

        recorder.beginRecording()
        let started = await waitUntil { backend.starts.count == 1 }
        XCTAssertTrue(started)
        session.detach()
        let ended = await waitUntil { backend.ends.count == 1 }
        XCTAssertTrue(ended)
        XCTAssertEqual(backend.ends.first?.1, true, "discard dismisses at once")
    }
}
