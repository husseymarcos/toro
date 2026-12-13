import XCTest
@testable import ToroKit

final class VoiceCoachTests: XCTestCase {
    // Acceptance: unit tests for phrase output per event.

    private func stepsFixture() -> [EnduranceStep] {
        // Six 400 m intervals at 4:00–4:20/km, like the brief's example.
        var steps = [
            EnduranceStep(index: 0, type: .warmup, targetType: .time, targetValue: 300,
                          paceMinSecPerKm: 290, paceMaxSecPerKm: 330),
        ]
        for i in 0..<6 {
            steps.append(EnduranceStep(
                index: 1 + i * 2, type: .interval, targetType: .distance, targetValue: 400,
                paceMinSecPerKm: 240, paceMaxSecPerKm: 260))
            steps.append(EnduranceStep(
                index: 2 + i * 2, type: .recovery, targetType: .time, targetValue: 60))
        }
        steps.append(EnduranceStep(index: 13, type: .cooldown, targetType: .time, targetValue: 300,
                                   paceMinSecPerKm: 320, paceMaxSecPerKm: 360))
        return steps
    }

    func testStepStartedPhrases() {
        let steps = stepsFixture()
        let coach = VoiceCoach(steps: steps)

        // The brief's example: second of six intervals, mid-range pace 4:10.
        XCTAssertEqual(coach.phrase(for: .stepStarted(steps[3])),
                       "Interval 2 of 6, 400 meters at 4:10")
        XCTAssertEqual(coach.phrase(for: .stepStarted(steps[1])),
                       "Interval 1 of 6, 400 meters at 4:10")
        // Warmup: 300 s is "5 minutes", mid-range of 290–330 is 310 (5:10).
        XCTAssertEqual(coach.phrase(for: .stepStarted(steps[0])),
                       "Warmup, 5 minutes at 5:10")
        // Recovery with no pace range: no "at" clause.
        XCTAssertEqual(coach.phrase(for: .stepStarted(steps[2])),
                       "Recovery, 1 minute")
        XCTAssertEqual(coach.phrase(for: .stepStarted(steps[13])),
                       "Cooldown, 5 minutes at 5:40")
    }

    func testStepStartedSteadyAndTimeInterval() {
        let steady = EnduranceStep(index: 0, type: .steady, targetType: .distance,
                                   targetValue: 1000, paceMaxSecPerKm: 330)
        let timeInterval = EnduranceStep(index: 1, type: .interval, targetType: .time,
                                         targetValue: 90, paceMinSecPerKm: 240)
        let coach = VoiceCoach(steps: [steady, timeInterval])

        // Single pace bound uses that bound; 90 s stays seconds.
        XCTAssertEqual(coach.phrase(for: .stepStarted(steady)), "Steady, 1000 meters at 5:30")
        XCTAssertEqual(coach.phrase(for: .stepStarted(timeInterval)),
                       "Interval 1 of 1, 90 seconds at 4:00")
    }

    func testIntervalWithoutStepsOmitsNumbering() {
        let step = EnduranceStep(index: 5, type: .interval, targetType: .distance, targetValue: 400)
        XCTAssertEqual(VoiceCoach().phrase(for: .stepStarted(step)), "Interval, 400 meters")
    }

    func testStepEndingSoonPhrases() {
        let coach = VoiceCoach(steps: stepsFixture())
        let distanceStep = EnduranceStep(index: 0, type: .interval, targetType: .distance, targetValue: 400)
        let timeStep = EnduranceStep(index: 1, type: .interval, targetType: .time, targetValue: 60)

        XCTAssertEqual(coach.phrase(for: .stepEndingSoon(distanceStep, remaining: 100)),
                       "100 meters to go")
        XCTAssertEqual(coach.phrase(for: .stepEndingSoon(distanceStep, remaining: 1)),
                       "1 meter to go")
        XCTAssertEqual(coach.phrase(for: .stepEndingSoon(timeStep, remaining: 10)),
                       "10 seconds to go")
        XCTAssertEqual(coach.phrase(for: .stepEndingSoon(timeStep, remaining: 1)),
                       "1 second to go")
    }

    func testStepCompletedIsNotSpoken() {
        let coach = VoiceCoach(steps: stepsFixture())
        XCTAssertNil(coach.phrase(for: .stepCompleted(stepsFixture()[1])))
    }

    func testPaceDriftPhrases() {
        let coach = VoiceCoach()
        XCTAssertEqual(coach.phrase(for: .paceDrift(.speedUp)), "Speed up slightly")
        XCTAssertEqual(coach.phrase(for: .paceDrift(.slowDown)), "Slow down slightly")
        XCTAssertEqual(coach.phrase(for: .paceDrift(.onTarget)), "On target")
    }

    func testSplitPhrases() {
        let coach = VoiceCoach()
        // The brief's example: 302 s/km formats as 5:02.
        XCTAssertEqual(coach.phrase(for: .split(km: 1, pace: 302)), "1 km, 5:02")
        XCTAssertEqual(coach.phrase(for: .split(km: 5, pace: 250)), "5 km, 4:10")
        XCTAssertEqual(coach.phrase(for: .split(km: 10, pace: 359.6)), "10 km, 6:00")
    }

    func testFinishedPhrase() {
        XCTAssertEqual(VoiceCoach().phrase(for: .finished), "Workout complete. Well done.")
    }

    func testVoiceCuesOffSilencesEverything() {
        let events: [RunEvent] = [
            .stepStarted(stepsFixture()[1]),
            .stepEndingSoon(stepsFixture()[1], remaining: 100),
            .paceDrift(.speedUp),
            .split(km: 1, pace: 302),
            .finished,
        ]
        let coach = VoiceCoach(steps: stepsFixture(),
                               settings: VoiceCoachSettings(voiceCuesEnabled: false))
        XCTAssertEqual(events.map { coach.phrase(for: $0) }, [nil, nil, nil, nil, nil])
        XCTAssertEqual(coach.phrases(for: events), [])
    }

    func testSplitsOffSilencesOnlySplits() {
        let coach = VoiceCoach(settings: VoiceCoachSettings(splitAnnouncementsEnabled: false))
        XCTAssertNil(coach.phrase(for: .split(km: 1, pace: 302)))
        XCTAssertEqual(coach.phrase(for: .paceDrift(.onTarget)), "On target")
        XCTAssertEqual(coach.phrase(for: .finished), "Workout complete. Well done.")
    }

    func testPhrasesForBatchSkipsSilentEvents() {
        let steps = stepsFixture()
        let coach = VoiceCoach(steps: steps)
        let events: [RunEvent] = [
            .stepStarted(steps[0]),
            .stepCompleted(steps[0]),
            .stepStarted(steps[1]),
            .paceDrift(.onTarget),
        ]
        XCTAssertEqual(coach.phrases(for: events), [
            "Warmup, 5 minutes at 5:10",
            "Interval 1 of 6, 400 meters at 4:10",
            "On target",
        ])
    }

    func testFormatPace() {
        XCTAssertEqual(VoiceCoach.formatPace(250), "4:10")
        XCTAssertEqual(VoiceCoach.formatPace(302), "5:02")
        XCTAssertEqual(VoiceCoach.formatPace(3600), "60:00")
        XCTAssertEqual(VoiceCoach.formatPace(59.4), "0:59")
    }
}
