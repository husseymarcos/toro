import XCTest
@testable import ToroKit

final class RunEngineTests: XCTestCase {
    // Acceptance: unit tests drive full interval sessions from synthetic samples.
    func testFullIntervalSessionFromSyntheticSamples() {
        let steps = [
            EnduranceStep(index: 0, type: .warmup, targetType: .time, targetValue: 60,
                          paceMinSecPerKm: 290, paceMaxSecPerKm: 330),
            EnduranceStep(index: 1, type: .interval, targetType: .time, targetValue: 30,
                          paceMinSecPerKm: 230, paceMaxSecPerKm: 260),
            EnduranceStep(index: 2, type: .recovery, targetType: .time, targetValue: 30,
                          paceMinSecPerKm: 330, paceMaxSecPerKm: 370),
            EnduranceStep(index: 3, type: .interval, targetType: .time, targetValue: 30,
                          paceMinSecPerKm: 230, paceMaxSecPerKm: 260),
            EnduranceStep(index: 4, type: .recovery, targetType: .time, targetValue: 30,
                          paceMinSecPerKm: 330, paceMaxSecPerKm: 370),
            EnduranceStep(index: 5, type: .interval, targetType: .time, targetValue: 30,
                          paceMinSecPerKm: 230, paceMaxSecPerKm: 260),
            EnduranceStep(index: 6, type: .recovery, targetType: .time, targetValue: 30,
                          paceMinSecPerKm: 330, paceMaxSecPerKm: 370),
            EnduranceStep(index: 7, type: .interval, targetType: .time, targetValue: 30,
                          paceMinSecPerKm: 230, paceMaxSecPerKm: 260),
            EnduranceStep(index: 8, type: .recovery, targetType: .time, targetValue: 30,
                          paceMinSecPerKm: 330, paceMaxSecPerKm: 370),
            EnduranceStep(index: 9, type: .cooldown, targetType: .time, targetValue: 60,
                          paceMinSecPerKm: 320, paceMaxSecPerKm: 360),
        ]
        var segments: [(duration: TimeInterval, speed: Double)] = [(60, speed(forPace: 294))]
        for _ in 0..<4 {
            segments.append((30, speed(forPace: 238)))
            segments.append((30, speed(forPace: 345)))
        }
        segments.append((60, speed(forPace: 333)))

        let engine = RunEngine(steps: steps)
        let events = run(engine, timeline(segments: segments))

        let started = events.compactMap { pair -> (TimeInterval, EnduranceStep)? in
            if case .stepStarted(let step) = pair.1 { return (pair.0, step) }
            return nil
        }
        XCTAssertEqual(started.map { $0.1.type },
                       [.warmup, .interval, .recovery, .interval, .recovery,
                        .interval, .recovery, .interval, .recovery, .cooldown])
        XCTAssertEqual(started.map { $0.1.index }, Array(0..<10))
        XCTAssertEqual(started.map { $0.0 }, [0, 60, 90, 120, 150, 180, 210, 240, 270, 300])

        let completed = events.compactMap { pair -> EnduranceStep? in
            if case .stepCompleted(let step) = pair.1 { return step }
            return nil
        }
        XCTAssertEqual(completed.map(\.index), Array(0..<10))

        let finishedTimes = events.compactMap { pair -> TimeInterval? in
            if case .finished = pair.1 { return pair.0 }
            return nil
        }
        XCTAssertEqual(finishedTimes, [360])
        XCTAssertTrue(engine.isFinished)
        XCTAssertNil(engine.currentStep)
        XCTAssertEqual(engine.ingest(sample(at: 361, meters: 1300)), [])
    }

    // Acceptance: drift cues not repeated within 45 s.
    func testDriftCuesNotRepeatedWithin45Seconds() {
        let engine = RunEngine(steps: [
            EnduranceStep(index: 0, type: .steady, targetType: .time, targetValue: 300,
                          paceMinSecPerKm: 290, paceMaxSecPerKm: 330)
        ])
        // Runner holds 6:00/km against a 4:50–5:30/km target: speedUp throughout.
        let events = run(engine, timeline(segments: [(150, speed(forPace: 360))]))
        let drifts = events.compactMap { pair -> (TimeInterval, PaceDrift)? in
            if case .paceDrift(let drift) = pair.1 { return (pair.0, drift) }
            return nil
        }
        XCTAssertEqual(drifts.map { $0.0 }, [1, 46, 91, 136])
        XCTAssertEqual(drifts.map { $0.1 }, [.speedUp, .speedUp, .speedUp, .speedUp])
        for (previous, next) in zip(drifts, drifts.dropFirst()) {
            XCTAssertGreaterThanOrEqual(next.0 - previous.0, 45)
        }
        XCTAssertFalse(drifts.contains { $0.0 == 0 }, "first sample has no pace yet")
    }

    func testDriftClassifications() {
        // Faster than the fastest allowed pace: slowDown.
        let fastEngine = RunEngine(steps: [
            EnduranceStep(index: 0, type: .steady, targetType: .time, targetValue: 120,
                          paceMinSecPerKm: 290, paceMaxSecPerKm: 330)
        ])
        let fastDrifts = drifts(in: run(fastEngine, timeline(segments: [(10, speed(forPace: 270))])))
        XCTAssertEqual(fastDrifts.first?.1, .slowDown)
        XCTAssertEqual(fastDrifts.first?.0, 1)

        // On target first, then a change of classification fires immediately.
        let engine = RunEngine(steps: [
            EnduranceStep(index: 0, type: .steady, targetType: .time, targetValue: 300,
                          paceMinSecPerKm: 290, paceMaxSecPerKm: 330)
        ])
        let events = run(engine, timeline(segments: [
            (20, speed(forPace: 300)),
            (80, speed(forPace: 270)),
        ]))
        let found = drifts(in: events)
        XCTAssertEqual(found.first?.0, 1)
        XCTAssertEqual(found.first?.1, .onTarget)
        XCTAssertEqual(found.filter { $0.1 == .onTarget }.count, 1)
        XCTAssertTrue(found.contains { $0.1 == .slowDown })
    }

    func testDriftWithSinglePaceBound() {
        // Only a fast bound: slower running is onTarget, never speedUp.
        let fastBoundOnly = RunEngine(steps: [
            EnduranceStep(index: 0, type: .steady, targetType: .time, targetValue: 120,
                          paceMinSecPerKm: 290)
        ])
        let slow = drifts(in: run(fastBoundOnly, timeline(segments: [(10, speed(forPace: 360))])))
        XCTAssertEqual(slow.map { $0.1 }, [.onTarget])

        // Only a slow bound: faster running is onTarget, never slowDown.
        let slowBoundOnly = RunEngine(steps: [
            EnduranceStep(index: 0, type: .steady, targetType: .time, targetValue: 120,
                          paceMaxSecPerKm: 330)
        ])
        let fast = drifts(in: run(slowBoundOnly, timeline(segments: [(10, speed(forPace: 270))])))
        XCTAssertEqual(fast.map { $0.1 }, [.onTarget])
    }

    // Acceptance: time- and distance-based steps both advance correctly.
    func testMixedTimeAndDistanceStepsAdvance() {
        let steps = [
            EnduranceStep(index: 0, type: .warmup, targetType: .time, targetValue: 60),
            EnduranceStep(index: 1, type: .interval, targetType: .distance, targetValue: 1000),
            EnduranceStep(index: 2, type: .cooldown, targetType: .time, targetValue: 60),
        ]
        let engine = RunEngine(steps: steps)
        let events = run(engine, timeline(segments: [
            (60, 3.4),   // 204 m warmup
            (200, 5.0),  // 1000 m interval at 5 m/s
            (60, 3.0),   // cooldown
        ]))

        let started = events.compactMap { pair -> (TimeInterval, Int)? in
            if case .stepStarted(let step) = pair.1 { return (pair.0, step.index) }
            return nil
        }
        XCTAssertEqual(started.map { $0.0 }, [0, 60, 260])
        XCTAssertEqual(started.map { $0.1 }, [0, 1, 2])

        let finished = events.compactMap { pair -> TimeInterval? in
            if case .finished = pair.1 { return pair.0 }
            return nil
        }
        XCTAssertEqual(finished, [320])
    }

    func testDistanceStepsAdvanceOnDistance() {
        let steps = [
            EnduranceStep(index: 0, type: .warmup, targetType: .distance, targetValue: 400),
            EnduranceStep(index: 1, type: .interval, targetType: .distance, targetValue: 400),
            EnduranceStep(index: 2, type: .cooldown, targetType: .distance, targetValue: 200),
        ]
        let engine = RunEngine(steps: steps)
        let events = run(engine, timeline(segments: [
            (100, 4.0),
            (80, 5.0),
            (50, 4.0),
        ], interval: 2))

        let started = events.compactMap { pair -> (TimeInterval, Int)? in
            if case .stepStarted(let step) = pair.1 { return (pair.0, step.index) }
            return nil
        }
        XCTAssertEqual(started.map { $0.0 }, [0, 100, 180])
        XCTAssertEqual(started.map { $0.1 }, [0, 1, 2])
        let finished = events.compactMap { pair -> TimeInterval? in
            if case .finished = pair.1 { return pair.0 }
            return nil
        }
        XCTAssertEqual(finished, [230])
    }

    func testKilometreSplits() {
        let engine = RunEngine(steps: [
            EnduranceStep(index: 0, type: .steady, targetType: .time, targetValue: 1200)
        ])
        // 3.125 m/s in 16 s samples is exact in binary floating point:
        // 50 m per sample, one kilometre every 320 s at 320 s/km.
        let events = run(engine, timeline(segments: [(650, 3.125)], interval: 16))

        let splits = events.compactMap { pair -> (TimeInterval, Int, Double)? in
            if case .split(let km, let pace) = pair.1 { return (pair.0, km, pace) }
            return nil
        }
        XCTAssertEqual(splits.map { $0.0 }, [320, 640])
        XCTAssertEqual(splits.map { $0.1 }, [1, 2])
        for split in splits {
            XCTAssertEqual(split.2, 320, accuracy: 0.001)
        }
        XCTAssertTrue(drifts(in: events).isEmpty, "no pace range means no drift cues")
    }

    func testSplitPaceInterpolatesBetweenSamples() {
        let engine = RunEngine(steps: [
            EnduranceStep(index: 0, type: .steady, targetType: .time, targetValue: 1200)
        ])
        // 3 m/s with 100 s samples: kilometre boundaries fall inside segments.
        let events = run(engine, timeline(segments: [(1200, 3)], interval: 100))
        let splits = events.compactMap { pair -> (Int, Double)? in
            if case .split(let km, let pace) = pair.1 { return (km, pace) }
            return nil
        }
        XCTAssertEqual(splits.map { $0.0 }, [1, 2, 3])
        for split in splits {
            XCTAssertEqual(split.1, 1000.0 / 3.0, accuracy: 0.5)
        }
    }

    func testStepEndingSoonForTimeAndDistanceSteps() {
        let timeEngine = RunEngine(steps: [
            EnduranceStep(index: 0, type: .interval, targetType: .time, targetValue: 60)
        ])
        let timeEvents = run(timeEngine, timeline(segments: [(60, 3)]))
        let timeSoon = timeEvents.compactMap { pair -> (TimeInterval, Double)? in
            if case .stepEndingSoon(_, let remaining) = pair.1 { return (pair.0, remaining) }
            return nil
        }
        XCTAssertEqual(timeSoon.count, 1)
        XCTAssertEqual(timeSoon.first?.0 ?? -1, 50)
        XCTAssertEqual(timeSoon.first?.1 ?? -1, 10, accuracy: 0.001)

        let distanceEngine = RunEngine(steps: [
            EnduranceStep(index: 0, type: .interval, targetType: .distance, targetValue: 1000)
        ])
        let distanceEvents = run(distanceEngine, timeline(segments: [(200, 5)]))
        let distanceSoon = distanceEvents.compactMap { pair -> (TimeInterval, Double)? in
            if case .stepEndingSoon(_, let remaining) = pair.1 { return (pair.0, remaining) }
            return nil
        }
        XCTAssertEqual(distanceSoon.count, 1)
        XCTAssertEqual(distanceSoon.first?.0 ?? -1, 180)
        XCTAssertEqual(distanceSoon.first?.1 ?? -1, 100, accuracy: 0.001)
    }

    func testEmptyStepsFinishOnFirstSample() {
        let engine = RunEngine(steps: [])
        XCTAssertEqual(engine.ingest(sample(at: 0, meters: 0)), [.finished])
        XCTAssertTrue(engine.isFinished)
        XCTAssertEqual(engine.ingest(sample(at: 1, meters: 3)), [])
    }

    func testOutOfOrderSampleIsIgnored() {
        let engine = RunEngine(steps: [
            EnduranceStep(index: 0, type: .steady, targetType: .time, targetValue: 60)
        ])
        _ = engine.ingest(sample(at: 10, meters: 30))
        XCTAssertEqual(engine.ingest(sample(at: 5, meters: 10)), [])
        XCTAssertEqual(engine.currentStep?.index, 0)
        let events = engine.ingest(sample(at: 70, meters: 210))
        XCTAssertTrue(events.contains(.finished))
    }

    func testZeroTargetStepIsPassedThrough() {
        let steps = [
            EnduranceStep(index: 0, type: .warmup, targetType: .time, targetValue: 0),
            EnduranceStep(index: 1, type: .steady, targetType: .time, targetValue: 60),
        ]
        let engine = RunEngine(steps: steps)
        let first = engine.ingest(sample(at: 0, meters: 0))
        XCTAssertEqual(first, [
            .stepStarted(steps[0]),
            .stepCompleted(steps[0]),
            .stepStarted(steps[1]),
        ])
        let rest = run(engine, Array(timeline(segments: [(60, 3)], interval: 1).dropFirst()))
        XCTAssertTrue(rest.contains { if case .finished = $0.1 { true } else { false } })
    }

    func testCurrentPaceUsesRollingWindow() {
        let engine = RunEngine(steps: [
            EnduranceStep(index: 0, type: .steady, targetType: .time, targetValue: 600)
        ])
        XCTAssertNil(engine.currentPaceSecPerKm)
        _ = engine.ingest(sample(at: 0, meters: 0))
        XCTAssertNil(engine.currentPaceSecPerKm)
        _ = run(engine, Array(timeline(segments: [
            (10, speed(forPace: 300)),
            (40, speed(forPace: 240)),
        ]).dropFirst()))
        XCTAssertEqual(engine.currentPaceSecPerKm ?? -1, 240, accuracy: 1)
    }

    func testStepsAreWalkedInIndexOrder() {
        let steps = [
            EnduranceStep(index: 2, type: .cooldown, targetType: .time, targetValue: 10),
            EnduranceStep(index: 0, type: .warmup, targetType: .time, targetValue: 10),
            EnduranceStep(index: 1, type: .steady, targetType: .time, targetValue: 10),
        ]
        let engine = RunEngine(steps: steps)
        let first = engine.ingest(sample(at: 0, meters: 0))
        XCTAssertEqual(first, [.stepStarted(steps[1])])
        XCTAssertEqual(engine.currentStep, steps[1])
    }

    func testDriftCuesNotRepeatedAcrossAlternatingClassifications() {
        let engine = RunEngine(steps: [
            EnduranceStep(index: 0, type: .steady, targetType: .time, targetValue: 300,
                          paceMinSecPerKm: 290, paceMaxSecPerKm: 330)
        ], paceWindow: 3)
        var segments: [(duration: TimeInterval, speed: Double)] = []
        for _ in 0..<8 {
            segments.append((6, speed(forPace: 270)))
            segments.append((6, speed(forPace: 300)))
        }
        let found = drifts(in: run(engine, timeline(segments: segments)))
        XCTAssertTrue(found.contains { $0.1 == .slowDown })
        XCTAssertTrue(found.contains { $0.1 == .onTarget })
        for drift in [PaceDrift.speedUp, .slowDown, .onTarget] {
            let times = found.filter { $0.1 == drift }.map { $0.0 }
            for (earlier, later) in zip(times, times.dropFirst()) {
                XCTAssertGreaterThanOrEqual(later - earlier, 45, "\(drift) repeated within 45 s")
            }
        }
        XCTAssertGreaterThanOrEqual(found.filter { $0.1 == .slowDown }.count, 2)
    }

    func testTimeStepOvershootCarriesIntoNextStep() {
        let steps = [
            EnduranceStep(index: 0, type: .steady, targetType: .time, targetValue: 30),
            EnduranceStep(index: 1, type: .steady, targetType: .time, targetValue: 30),
        ]
        let engine = RunEngine(steps: steps)
        _ = engine.ingest(sample(at: 0, meters: 0))
        let crossing = engine.ingest(sample(at: 32, meters: 96))
        XCTAssertEqual(crossing, [.stepCompleted(steps[0]), .stepStarted(steps[1])])
        let finishing = engine.ingest(sample(at: 60, meters: 180))
        XCTAssertEqual(finishing, [.stepCompleted(steps[1]), .finished])
    }

    func testDistanceStepOvershootCarriesIntoNextStep() {
        let steps = [
            EnduranceStep(index: 0, type: .steady, targetType: .distance, targetValue: 100),
            EnduranceStep(index: 1, type: .steady, targetType: .distance, targetValue: 100),
        ]
        let engine = RunEngine(steps: steps)
        _ = engine.ingest(sample(at: 0, meters: 0))
        let crossing = engine.ingest(sample(at: 10, meters: 150))
        XCTAssertEqual(crossing, [
            .stepCompleted(steps[0]),
            .stepStarted(steps[1]),
            .stepEndingSoon(steps[1], remaining: 50),
        ])
        let finishing = engine.ingest(sample(at: 20, meters: 200))
        XCTAssertEqual(finishing, [.stepCompleted(steps[1]), .finished])
    }

    // MARK: - Helpers

    private func sample(at seconds: TimeInterval, meters: Double) -> RunEngineSample {
        RunEngineSample(timestamp: Date(timeIntervalSince1970: seconds), distanceMeters: meters)
    }

    private func speed(forPace paceSecPerKm: Double) -> Double {
        1000 / paceSecPerKm
    }

    /// Samples from t=0, advancing `interval` seconds at a time through
    /// constant-speed segments of (duration, metres per second).
    private func timeline(
        segments: [(duration: TimeInterval, speed: Double)],
        interval: TimeInterval = 1
    ) -> [RunEngineSample] {
        var samples = [sample(at: 0, meters: 0)]
        var now: TimeInterval = 0
        var distance = 0.0
        for segment in segments {
            var elapsed: TimeInterval = 0
            while elapsed < segment.duration {
                now += interval
                distance += segment.speed * interval
                elapsed += interval
                samples.append(sample(at: now, meters: distance))
            }
        }
        return samples
    }

    /// Feeds samples one by one, pairing each event with its sample time.
    private func run(_ engine: RunEngine, _ samples: [RunEngineSample])
        -> [(TimeInterval, RunEvent)]
    {
        samples.flatMap { sample in
            engine.ingest(sample).map { (sample.timestamp.timeIntervalSince1970, $0) }
        }
    }

    private func drifts(in events: [(TimeInterval, RunEvent)]) -> [(TimeInterval, PaceDrift)] {
        events.compactMap { pair -> (TimeInterval, PaceDrift)? in
            if case .paceDrift(let drift) = pair.1 { return (pair.0, drift) }
            return nil
        }
    }
}
