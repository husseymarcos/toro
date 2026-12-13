import XCTest
@testable import ToroKit

final class RunLiveActivityTests: XCTestCase {
    private let epoch = Date(timeIntervalSince1970: 0)

    private func state(
        stepType: EnduranceStep.StepType? = .interval,
        stepIndex: Int? = 1,
        isPaused: Bool = false
    ) -> RunActivityContentState {
        RunActivityContentState(
            stepType: stepType,
            stepIndex: stepIndex,
            stepCount: 5,
            targetType: stepType == nil ? nil : .time,
            remainingValue: stepType == nil ? nil : 42,
            elapsedSeconds: 600,
            distanceMeters: 2000,
            paceSecPerKm: 300,
            isPaused: isPaused
        )
    }

    // Acceptance: updates at most every 5 s and on step change.
    func testUpdaterThrottlesToFiveSecondsAndSendsStepChangesImmediately() {
        var updater = RunLiveActivityUpdater()
        let first = state()

        XCTAssertEqual(updater.nextUpdate(for: first, now: epoch), first)
        XCTAssertNil(updater.nextUpdate(for: first, now: epoch.addingTimeInterval(4)))
        XCTAssertEqual(
            updater.nextUpdate(for: first, now: epoch.addingTimeInterval(5)), first)

        // Step change sends immediately, inside the throttle window.
        let nextStep = state(stepIndex: 2)
        XCTAssertEqual(
            updater.nextUpdate(for: nextStep, now: epoch.addingTimeInterval(6)), nextStep)

        // Pause change also sends immediately; routine updates resume after.
        let paused = state(stepIndex: 2, isPaused: true)
        XCTAssertEqual(
            updater.nextUpdate(for: paused, now: epoch.addingTimeInterval(7)), paused)
        XCTAssertNil(updater.nextUpdate(for: paused, now: epoch.addingTimeInterval(9)))
        XCTAssertEqual(
            updater.nextUpdate(for: paused, now: epoch.addingTimeInterval(12)), paused)
    }

    func testUpdaterResetSendsAgainAndHonoursCustomInterval() {
        var updater = RunLiveActivityUpdater(minimumUpdateInterval: 30)
        let first = state()

        XCTAssertEqual(updater.nextUpdate(for: first, now: epoch), first)
        XCTAssertNil(updater.nextUpdate(for: first, now: epoch.addingTimeInterval(29)))
        updater.reset()
        XCTAssertEqual(
            updater.nextUpdate(for: first, now: epoch.addingTimeInterval(30)), first)
    }

    func testFormatting() {
        XCTAssertEqual(RunActivityFormatting.paceText(secPerKm: nil), "—")
        XCTAssertEqual(RunActivityFormatting.paceText(secPerKm: 312), "5:12/km")
        XCTAssertEqual(RunActivityFormatting.paceText(secPerKm: 360), "6:00/km")

        XCTAssertEqual(RunActivityFormatting.durationText(seconds: 47), "0:47")
        XCTAssertEqual(RunActivityFormatting.durationText(seconds: 1934), "32:14")
        XCTAssertEqual(RunActivityFormatting.durationText(seconds: 3734), "1:02:14")
        XCTAssertEqual(RunActivityFormatting.durationText(seconds: -5), "0:00")

        XCTAssertEqual(RunActivityFormatting.distanceText(meters: 400), "400 m")
        XCTAssertEqual(RunActivityFormatting.distanceText(meters: 1234), "1.2 km")

        XCTAssertEqual(
            RunActivityFormatting.remainingText(value: 90, targetType: .time), "1:30")
        XCTAssertEqual(
            RunActivityFormatting.remainingText(value: 400, targetType: .distance), "400 m")
        XCTAssertEqual(
            RunActivityFormatting.remainingText(value: nil, targetType: .time), "—")
        XCTAssertEqual(
            RunActivityFormatting.remainingText(value: 90, targetType: nil), "—")

        XCTAssertEqual(
            RunActivityFormatting.stepTitle(type: .interval, index: 1, count: 5),
            "Interval 2 of 5")
        XCTAssertEqual(
            RunActivityFormatting.stepTitle(type: .warmup, index: nil, count: 0), "Warmup")
    }

    func testContentStateMakeMapsStepAndClamps() {
        let step = EnduranceStep(
            index: 2, type: .recovery, targetType: .distance, targetValue: 300)
        let made = RunActivityContentState.make(
            step: step, stepCount: 6, remainingValue: -10,
            elapsedSeconds: 900, distanceMeters: 3000,
            paceSecPerKm: 330, isPaused: true)

        XCTAssertEqual(made.stepType, .recovery)
        XCTAssertEqual(made.stepIndex, 2)
        XCTAssertEqual(made.stepCount, 6)
        XCTAssertEqual(made.targetType, .distance)
        XCTAssertEqual(made.remainingValue, 0)
        XCTAssertTrue(made.isPaused)

        let free = RunActivityContentState.make(
            step: nil, stepCount: 0, remainingValue: nil,
            elapsedSeconds: 60, distanceMeters: 500,
            paceSecPerKm: 300, isPaused: false)
        XCTAssertNil(free.stepType)
        XCTAssertNil(free.stepIndex)
        XCTAssertNil(free.remainingValue)
    }

    func testAttributesRoundTripThroughCodable() throws {
        let id = UUID()
        let startedAt = Date(timeIntervalSince1970: 1234)
        let attributes = RunActivityAttributes(
            workoutID: id, title: "Interval run", startedAt: startedAt)

        let data = try JSONEncoder().encode(attributes)
        let decoded = try JSONDecoder().decode(RunActivityAttributes.self, from: data)

        XCTAssertEqual(decoded.workoutID, id)
        XCTAssertEqual(decoded.title, "Interval run")
        XCTAssertEqual(decoded.startedAt, startedAt)
    }

    func testEngineExposesStepProgressAndRemaining() {
        let engine = RunEngine(steps: [
            EnduranceStep(index: 0, type: .warmup, targetType: .time, targetValue: 60),
            EnduranceStep(index: 1, type: .interval, targetType: .distance, targetValue: 1000),
        ])
        XCTAssertNil(engine.currentStepProgress)
        XCTAssertNil(engine.currentStepRemaining)

        _ = engine.ingest(engineSample(at: 0, meters: 0))
        _ = engine.ingest(engineSample(at: 20, meters: 60))
        XCTAssertEqual(engine.currentStepProgress ?? -1, 20, accuracy: 0.001)
        XCTAssertEqual(engine.currentStepRemaining ?? -1, 40, accuracy: 0.001)

        // Cross into the distance step at t=60, 180 m covered.
        _ = engine.ingest(engineSample(at: 60, meters: 180))
        _ = engine.ingest(engineSample(at: 80, meters: 280))
        XCTAssertEqual(engine.currentStep?.index, 1)
        XCTAssertEqual(engine.currentStepProgress ?? -1, 100, accuracy: 0.001)
        XCTAssertEqual(engine.currentStepRemaining ?? -1, 900, accuracy: 0.001)

        _ = engine.ingest(engineSample(at: 300, meters: 1180))
        XCTAssertTrue(engine.isFinished)
        XCTAssertNil(engine.currentStepProgress)
        XCTAssertNil(engine.currentStepRemaining)
    }

    func testRollingPaceFromGPSSamples() {
        // 0.001° of latitude every 10 s is about 111.195 m, a pace of
        // roughly 90 s/km.
        let samples = (0...4).map { index in
            gpsSample(at: TimeInterval(index * 10), latitude: Double(index) * 0.001)
        }
        let pace = RunMetrics.rollingPaceSecPerKm(samples: samples)
        XCTAssertEqual(pace ?? -1, 89.93, accuracy: 0.5)

        // A longer window ending later only sees recent samples.
        let later = (5...8).map { index in
            gpsSample(at: TimeInterval(index * 10), latitude: Double(index) * 0.001)
        }
        let windowed = RunMetrics.rollingPaceSecPerKm(
            samples: samples + later, windowSeconds: 30)
        XCTAssertEqual(windowed ?? -1, 89.93, accuracy: 0.5)

        XCTAssertNil(RunMetrics.rollingPaceSecPerKm(samples: []))
        XCTAssertNil(RunMetrics.rollingPaceSecPerKm(samples: [samples[0]]))
        let stationary = (0...2).map { gpsSample(at: TimeInterval($0 * 10), latitude: 0) }
        XCTAssertNil(RunMetrics.rollingPaceSecPerKm(samples: stationary))
    }

    func testRollingPaceSkipsSegmentBreakLegs() {
        var samples = (0...2).map { index in
            gpsSample(at: TimeInterval(index * 10), latitude: Double(index) * 0.001)
        }
        // Runner travelled far while paused; the resume leg must not count.
        samples.append(gpsSample(
            at: 40, latitude: 0.05, startsNewSegment: true))
        samples.append(gpsSample(at: 50, latitude: 0.051))

        // The 20 s paused gap still dilutes elapsed time (3 legs of
        // 111.195 m over 50 s ≈ 149.9 s/km), but the 0.05° jump leg
        // contributes no distance.
        let pace = RunMetrics.rollingPaceSecPerKm(
            samples: samples, windowSeconds: 120)
        XCTAssertEqual(pace ?? -1, 149.89, accuracy: 0.5)
    }

    private func engineSample(at seconds: TimeInterval, meters: Double) -> RunEngineSample {
        RunEngineSample(
            timestamp: Date(timeIntervalSince1970: seconds), distanceMeters: meters)
    }

    private func gpsSample(
        at seconds: TimeInterval,
        latitude: Double,
        startsNewSegment: Bool = false
    ) -> RunSample {
        RunSample(
            timestamp: Date(timeIntervalSince1970: seconds),
            latitude: latitude,
            longitude: 0,
            horizontalAccuracyMeters: 5,
            startsNewSegment: startsNewSegment
        )
    }
}
