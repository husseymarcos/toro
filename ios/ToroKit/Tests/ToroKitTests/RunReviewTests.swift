import Foundation
import SwiftData
import XCTest
@testable import ToroKit

/// Post-run review proof for #46: the target-vs-actual table over
/// the scripted interval fixture (the same paces as the GPX
/// end-to-end run in `RunCompletionTests`), the splits table with
/// its trailing partial kilometre, offline shoe mileage mirroring
/// the server's `total_km` rule, polyline decoding for the map,
/// and the local-only step-actuals storage on telemetry.
@MainActor
final class RunReviewTests: XCTestCase {
    private let start = Date(timeIntervalSince1970: 1_767_254_400)

    // MARK: - Fixture helpers

    private func intervalSteps() -> [EnduranceStep] {
        [
            EnduranceStep(index: 0, type: .warmup, targetType: .time, targetValue: 60,
                          paceMinSecPerKm: 290, paceMaxSecPerKm: 330),
            EnduranceStep(index: 1, type: .interval, targetType: .distance, targetValue: 400,
                          paceMinSecPerKm: 240, paceMaxSecPerKm: 260),
            EnduranceStep(index: 2, type: .recovery, targetType: .time, targetValue: 30,
                          paceMinSecPerKm: 330, paceMaxSecPerKm: 370),
            EnduranceStep(index: 3, type: .interval, targetType: .distance, targetValue: 400,
                          paceMinSecPerKm: 240, paceMaxSecPerKm: 260),
            EnduranceStep(index: 4, type: .cooldown, targetType: .time, targetValue: 60,
                          paceMinSecPerKm: 320, paceMaxSecPerKm: 360),
        ]
    }

    /// Samples every 5 s along the equator at the scripted paces,
    /// exactly like the GPX fixture in `RunCompletionTests`.
    private func scriptedSamples(
        segments: [(seconds: Double, pace: Double)]
    ) -> [RunSample] {
        let metersPerDegree = RunMetrics.earthRadiusMeters * .pi / 180
        var samples = [RunSample(
            timestamp: start, latitude: 0, longitude: 0, horizontalAccuracyMeters: 5)]
        var elapsed = 0.0
        var latitude = 0.0
        for segment in segments {
            var done = 0.0
            while done < segment.seconds {
                latitude += (1000 / segment.pace) * 5 / metersPerDegree
                elapsed += 5
                done += 5
                samples.append(RunSample(
                    timestamp: start.addingTimeInterval(elapsed),
                    latitude: latitude, longitude: 0,
                    horizontalAccuracyMeters: 5))
            }
        }
        return samples
    }

    private func recorded(segments: [(seconds: Double, pace: Double)]) -> RecordedRun {
        let samples = scriptedSamples(segments: segments)
        return RecordedRun(
            samples: samples, startedAt: samples[0].timestamp,
            endedAt: samples[samples.count - 1].timestamp)
    }

    /// The on-script fixture: mid-range pace in every step.
    private func onScriptRun() -> RecordedRun {
        recorded(segments: [(60, 310), (100, 250), (30, 350), (100, 250), (60, 340)])
    }

    private func plannedWorkout(id: UUID) -> WorkoutDTO {
        let steps = intervalSteps().map { step in
            EnduranceStepDTO(
                id: UUID(), workoutId: id, stepIndex: step.index,
                stepType: StepType(rawValue: step.type.rawValue)!,
                targetType: TargetType(rawValue: step.targetType.rawValue)!,
                targetValue: step.targetValue,
                paceMinSecKm: step.paceMinSecPerKm.map { Int($0) },
                paceMaxSecKm: step.paceMaxSecPerKm.map { Int($0) },
                createdAt: start, updatedAt: start, clientUpdatedAt: start)
        }
        return WorkoutDTO(
            id: id, discipline: .run, title: "Intervals", status: .planned,
            enduranceSteps: steps,
            createdAt: start, updatedAt: start, clientUpdatedAt: start)
    }

    // MARK: - Step actuals against targets

    func testStepActualsMatchScriptedPacesAndVerdicts() {
        let recorded = onScriptRun()
        let actuals = RunReview.stepActuals(steps: intervalSteps(), recorded: recorded)

        XCTAssertEqual(actuals.count, 5)
        let expectedDurations: [Double] = [60, 100, 30, 100, 60]
        let expectedDistances: [Double] = [193.5, 400, 85.7, 400, 176.5]
        let expectedPaces: [Double] = [310, 250, 350, 250, 340]
        for (index, actual) in actuals.enumerated() {
            XCTAssertEqual(actual.stepIndex, index)
            XCTAssertTrue(actual.completed, "step \(index) completes")
            XCTAssertEqual(actual.durationSeconds, expectedDurations[index], accuracy: 0.01)
            XCTAssertEqual(actual.distanceMeters, expectedDistances[index], accuracy: 0.5)
            XCTAssertEqual(actual.avgPaceSecPerKm ?? -1, expectedPaces[index], accuracy: 0.01)
        }
        let verdicts = zip(intervalSteps(), actuals).map {
            RunReview.verdict(for: $0, actual: $1)
        }
        XCTAssertEqual(verdicts, [.onTarget, .onTarget, .onTarget, .onTarget, .onTarget])
    }

    func testOffPaceStepsVerdictFastAndSlow() {
        // Interval 1 at 225 sec/km (target 240–260): too fast.
        // Recovery at 400 sec/km (target 330–370): too slow.
        // 90 s at 225 sec/km is exactly the 400 m target, so both
        // boundaries land on samples at the scripted paces.
        let recorded = recorded(segments: [(60, 310), (90, 225), (30, 400), (100, 250), (60, 340)])
        let steps = intervalSteps()
        let actuals = RunReview.stepActuals(steps: steps, recorded: recorded)

        XCTAssertEqual(actuals[1].avgPaceSecPerKm ?? -1, 225, accuracy: 0.01)
        XCTAssertEqual(actuals[2].avgPaceSecPerKm ?? -1, 400, accuracy: 0.01)
        XCTAssertEqual(RunReview.verdict(for: steps[1], actual: actuals[1]), .tooFast)
        XCTAssertEqual(RunReview.verdict(for: steps[2], actual: actuals[2]), .tooSlow)
        XCTAssertEqual(RunReview.verdict(for: steps[0], actual: actuals[0]), .onTarget)
    }

    func testStepsWithoutPaceTargetReportNoPaceTarget() {
        let steps = intervalSteps().map { step -> EnduranceStep in
            guard step.type == .recovery || step.type == .cooldown else { return step }
            return EnduranceStep(
                index: step.index, type: step.type, targetType: step.targetType,
                targetValue: step.targetValue)
        }
        let actuals = RunReview.stepActuals(steps: steps, recorded: onScriptRun())
        XCTAssertEqual(RunReview.verdict(for: steps[2], actual: actuals[2]), .noPaceTarget)
        XCTAssertEqual(RunReview.verdict(for: steps[4], actual: actuals[4]), .noPaceTarget)
        XCTAssertNotNil(actuals[2].avgPaceSecPerKm, "pace still measured, just not judged")
    }

    func testRecordingStoppedMidStepMarksIncompleteAndZeroesRest() {
        // On-script until active 200 s: 10 s into the second interval.
        let samples = scriptedSamples(
            segments: [(60, 310), (100, 250), (30, 350), (10, 250)])
        let recorded = RecordedRun(
            samples: samples, startedAt: samples[0].timestamp,
            endedAt: samples[samples.count - 1].timestamp)
        let steps = intervalSteps()
        let actuals = RunReview.stepActuals(steps: steps, recorded: recorded)

        XCTAssertTrue(actuals[2].completed)
        XCTAssertFalse(actuals[3].completed)
        XCTAssertEqual(actuals[3].durationSeconds, 10, accuracy: 0.01)
        XCTAssertEqual(actuals[3].distanceMeters, 40, accuracy: 0.5)
        XCTAssertEqual(RunReview.verdict(for: steps[3], actual: actuals[3]), .incomplete)
        XCTAssertEqual(actuals[4].durationSeconds, 0)
        XCTAssertNil(actuals[4].avgPaceSecPerKm)
        XCTAssertEqual(RunReview.verdict(for: steps[4], actual: actuals[4]), .incomplete)
    }

    func testPauseTimeNeverCountsAsRunning() {
        // Same script, with a 60 s pause spanning the warmup's
        // last leg: wall timestamps jump and each later sample
        // carries the pause offset, with the resume sample (the
        // active-60 s sample) starting a new segment. The skipped
        // leg costs the warmup distance, but the interval still
        // starts at active 60 s and covers its 400 m in 100 s of
        // active time. On wall time it would read 160 s / 400 sec/km.
        let base = scriptedSamples(
            segments: [(60, 310), (100, 250), (30, 350), (100, 250), (60, 340)])
        var samples: [RunSample] = []
        for sample in base {
            let active = sample.timestamp.timeIntervalSince(start)
            let paused = active >= 60
            samples.append(RunSample(
                timestamp: sample.timestamp.addingTimeInterval(paused ? 60 : 0),
                latitude: sample.latitude, longitude: sample.longitude,
                altitudeMeters: sample.altitudeMeters,
                horizontalAccuracyMeters: sample.horizontalAccuracyMeters,
                speedMetersPerSecond: sample.speedMetersPerSecond,
                startsNewSegment: active == 60,
                pauseOffsetSeconds: paused ? 60 : 0))
        }
        let recorded = RecordedRun(
            samples: samples, startedAt: samples[0].timestamp,
            endedAt: samples[samples.count - 1].timestamp)
        let steps = intervalSteps()
        let actuals = RunReview.stepActuals(steps: steps, recorded: recorded)

        XCTAssertEqual(actuals[1].durationSeconds, 100, accuracy: 0.01)
        XCTAssertEqual(actuals[1].avgPaceSecPerKm ?? -1, 250, accuracy: 0.01)
        XCTAssertEqual(RunReview.verdict(for: steps[1], actual: actuals[1]), .onTarget)
        XCTAssertEqual(RunReview.verdict(for: steps[3], actual: actuals[3]), .onTarget)
    }

    /// S1 regression: splits run on the active timeline, so a
    /// pause before the first kilometre neither inflates the
    /// whole-km split nor starves the review's partial kilometre
    /// (which subtracts splits from the active workout duration).
    func testPausedRunSplitsStayOnActiveTimeline() throws {
        // 320 sec/km throughout: a sample every 16 s covering 50 m.
        // A 60 s pause after the 500 m sample (index 10): later
        // wall timestamps jump +60 with the offset stamped, and
        // the resume sample starts a new segment (its leg adds
        // no distance, so the run totals 1350 m in 448 active s).
        let metersPerDegree = RunMetrics.earthRadiusMeters * .pi / 180
        var samples: [RunSample] = []
        for index in 0...28 {
            let paused = index > 10
            samples.append(RunSample(
                timestamp: start.addingTimeInterval(TimeInterval(index * 16 + (paused ? 60 : 0))),
                latitude: Double(index) * 50 / metersPerDegree,
                longitude: 0, horizontalAccuracyMeters: 5,
                startsNewSegment: index == 11,
                pauseOffsetSeconds: paused ? 60 : 0))
        }
        let recorded = RecordedRun(
            samples: samples, startedAt: samples[0].timestamp,
            endedAt: samples[samples.count - 1].timestamp,
            pausedDurationSeconds: 60)

        // Active maths: km 1 ends at active 336 s (the skipped
        // resume leg costs 50 m), not wall-clock 396 s.
        XCTAssertEqual(recorded.splits.count, 1)
        XCTAssertEqual(recorded.splits[0].avgPaceSecKm ?? -1, 336, accuracy: 0.5)
        XCTAssertEqual(recorded.totalDistanceMeters, 1350, accuracy: 0.5)
        XCTAssertEqual(recorded.activeDurationSeconds, 448, accuracy: 0.01)

        let (workout, telemetry) = RunCompletion.make(
            prior: nil, workoutID: UUID(), recorded: recorded,
            rpe: nil, shoeId: nil, telemetryID: UUID(), now: recorded.endedAt)
        XCTAssertEqual(workout.durationSec, 448)

        let splits = RunReview.reviewSplits(
            telemetry: telemetry, durationSeconds: Double(workout.durationSec ?? 0))
        XCTAssertEqual(splits.count, 2)
        XCTAssertEqual(splits[0].durationSeconds, 336, accuracy: 1)
        XCTAssertTrue(splits[1].isPartial)
        XCTAssertEqual(splits[1].distanceMeters, 350, accuracy: 0.5)
        XCTAssertEqual(splits[1].durationSeconds, 112, accuracy: 1)
        XCTAssertEqual(splits[1].avgPaceSecPerKm ?? -1, 320, accuracy: 1)
    }

    // MARK: - Splits table

    func testReviewSplitsAddTrailingPartialKilometre() throws {
        let recorded = onScriptRun()
        let (_, telemetry) = RunCompletion.make(
            prior: plannedWorkout(id: UUID()), workoutID: UUID(),
            recorded: recorded, rpe: 8, shoeId: nil,
            telemetryID: UUID(), now: recorded.endedAt)

        let splits = RunReview.reviewSplits(telemetry: telemetry, durationSeconds: 350)

        XCTAssertEqual(splits.count, 2)
        XCTAssertEqual(splits[0].index, 0)
        XCTAssertFalse(splits[0].isPartial)
        XCTAssertEqual(splits[0].distanceMeters, 1000, accuracy: 0.01)
        // 60 + 100 + 30 s, then 320.5 m of interval 2 at 250/km.
        XCTAssertEqual(splits[0].durationSeconds, 270.1, accuracy: 1.5)
        XCTAssertEqual(splits[0].avgPaceSecPerKm ?? -1, 270.1, accuracy: 1.5)
        XCTAssertTrue(splits[1].isPartial)
        XCTAssertEqual(splits[1].distanceMeters, 255.7, accuracy: 1)
        XCTAssertEqual(splits[1].durationSeconds, 79.9, accuracy: 2)
        // Whole-run totals reconcile with the stored telemetry.
        let totalDistance = splits.reduce(0) { $0 + $1.distanceMeters }
        XCTAssertEqual(totalDistance, telemetry.distanceM ?? -1, accuracy: 0.5)
    }

    func testReviewSplitsForSubKilometreRunIsOnePartialRow() {
        let telemetry = EnduranceTelemetryDTO(
            id: UUID(), workoutId: UUID(), distanceM: 500, avgPaceSecKm: 300,
            elevationGainM: 4, splits: nil, routePolyline: nil,
            createdAt: start, updatedAt: start, clientUpdatedAt: start)
        let splits = RunReview.reviewSplits(telemetry: telemetry, durationSeconds: 150)
        XCTAssertEqual(splits.count, 1)
        XCTAssertTrue(splits[0].isPartial)
        XCTAssertEqual(splits[0].distanceMeters, 500, accuracy: 0.01)
        XCTAssertEqual(splits[0].avgPaceSecPerKm ?? -1, 300, accuracy: 0.01)

        XCTAssertTrue(RunReview.reviewSplits(telemetry: nil, durationSeconds: 150).isEmpty)
    }

    // MARK: - Shoe mileage (offline mirror of the server rule)

    private func shoeWorkout(
        id: UUID, shoeID: UUID?, status: WorkoutStatus, deleted: Bool = false
    ) -> WorkoutDTO {
        WorkoutDTO(
            id: id, discipline: .run, title: "Run", status: status, shoeId: shoeID,
            createdAt: start, updatedAt: start,
            deletedAt: deleted ? start : nil, clientUpdatedAt: start)
    }

    private func telemetry(
        workoutID: UUID, distance: Double?, deleted: Bool = false
    ) -> EnduranceTelemetryDTO {
        EnduranceTelemetryDTO(
            id: UUID(), workoutId: workoutID, distanceM: distance,
            createdAt: start, updatedAt: start,
            deletedAt: deleted ? start : nil, clientUpdatedAt: start)
    }

    func testShoeTotalKmCountsOnlyCompletedRunsWithLiveTelemetry() {
        let shoeID = UUID()
        let shoe = ShoeDTO(
            id: shoeID, name: "Daily", startKm: 100, totalKm: 0,
            createdAt: start, updatedAt: start, clientUpdatedAt: start)
        let counted1 = shoeWorkout(id: UUID(), shoeID: shoeID, status: .completed)
        let counted2 = shoeWorkout(id: UUID(), shoeID: shoeID, status: .completed)
        let planned = shoeWorkout(id: UUID(), shoeID: shoeID, status: .planned)
        let deletedRun = shoeWorkout(id: UUID(), shoeID: shoeID, status: .completed, deleted: true)
        let deletedTelemetryRun = shoeWorkout(id: UUID(), shoeID: shoeID, status: .completed)
        let noTelemetryRun = shoeWorkout(id: UUID(), shoeID: shoeID, status: .completed)
        let otherShoeRun = shoeWorkout(id: UUID(), shoeID: UUID(), status: .completed)

        var byWorkout: [UUID: EnduranceTelemetryDTO] = [:]
        for (workout, distance, deleted) in [
            (counted1, 10_042.0, false), (counted2, 5_000.0, false),
            (planned, 3_000.0, false), (deletedRun, 9_000.0, false),
            (deletedTelemetryRun, 7_000.0, true), (otherShoeRun, 7_000.0, false),
        ] {
            byWorkout[workout.id] = telemetry(
                workoutID: workout.id, distance: distance, deleted: deleted)
        }
        let workouts = [counted1, counted2, planned, deletedRun,
                        deletedTelemetryRun, noTelemetryRun, otherShoeRun]

        let total = RunReview.shoeTotalKm(
            shoe: shoe, workouts: workouts, telemetryByWorkoutID: byWorkout)
        XCTAssertEqual(total, 115.042, accuracy: 1e-9)
    }

    // MARK: - Whole review model from local DTOs

    func testReviewModelAssemblesFromLocalRowsOnly() throws {
        let recorded = onScriptRun()
        let workoutID = UUID()
        let shoeID = UUID()
        var planned = plannedWorkout(id: workoutID)
        planned.shoeId = shoeID
        let (workout, telemetry) = RunCompletion.make(
            prior: planned, workoutID: workoutID, recorded: recorded,
            rpe: 8, shoeId: shoeID, telemetryID: UUID(), now: recorded.endedAt)
        let actuals = RunReview.stepActuals(steps: intervalSteps(), recorded: recorded)
        let shoe = ShoeDTO(
            id: shoeID, name: "Daily", startKm: 100, totalKm: 0,
            createdAt: start, updatedAt: start, clientUpdatedAt: start)

        let model = RunReview.make(
            workout: workout, telemetry: telemetry, stepActuals: actuals, shoe: shoe,
            shoeWorkouts: [workout],
            telemetryByWorkoutID: [workout.id: telemetry])

        XCTAssertEqual(model.title, "Intervals")
        XCTAssertEqual(model.startedAt, recorded.startedAt)
        XCTAssertEqual(model.distanceMeters ?? -1, recorded.totalDistanceMeters, accuracy: 0.5)
        XCTAssertEqual(model.durationSeconds ?? -1, 350, accuracy: 0.01)
        XCTAssertEqual(model.elevationGainMeters ?? -1, 0, accuracy: 0.001)
        XCTAssertEqual(model.rpe ?? -1, 8)
        XCTAssertEqual(model.route.count, recorded.samples.count)
        XCTAssertEqual(model.route.first?.latitude ?? -1, 0, accuracy: 1e-4)
        XCTAssertEqual(model.splits.count, 2)
        XCTAssertEqual(model.stepRows.count, 5)
        XCTAssertTrue(model.hasStepActuals)
        XCTAssertEqual(model.stepRows.map(\.verdict),
                       [.onTarget, .onTarget, .onTarget, .onTarget, .onTarget])
        XCTAssertEqual(model.stepRows[1].actual?.avgPaceSecPerKm ?? -1, 250, accuracy: 0.01)
        XCTAssertEqual(model.shoeName, "Daily")
        XCTAssertEqual(model.shoeDistanceMeters ?? -1, recorded.totalDistanceMeters, accuracy: 0.5)
        XCTAssertEqual(model.shoeTotalKm ?? -1, 100 + recorded.totalDistanceMeters / 1000, accuracy: 0.001)
    }

    func testReviewModelWithoutStoredActualsShowsTargetsOnly() throws {
        let recorded = onScriptRun()
        let workoutID = UUID()
        let (workout, telemetry) = RunCompletion.make(
            prior: plannedWorkout(id: workoutID), workoutID: workoutID,
            recorded: recorded, rpe: nil, shoeId: nil,
            telemetryID: UUID(), now: recorded.endedAt)

        let model = RunReview.make(
            workout: workout, telemetry: telemetry, stepActuals: nil, shoe: nil)

        XCTAssertFalse(model.hasStepActuals)
        XCTAssertEqual(model.stepRows.count, 5)
        XCTAssertTrue(model.stepRows.allSatisfy { $0.actual == nil })
        XCTAssertTrue(model.stepRows.allSatisfy { $0.verdict == .notMeasurable })
        XCTAssertFalse(model.route.isEmpty, "route still renders for older runs")
        XCTAssertNil(model.shoeName)
        XCTAssertNil(model.shoeTotalKm)
    }

    func testFreeRunReviewHasNoStepRows() throws {
        let recorded = onScriptRun()
        let (workout, telemetry) = RunCompletion.make(
            prior: nil, workoutID: UUID(), recorded: recorded,
            rpe: 6, shoeId: nil, telemetryID: UUID(), now: recorded.endedAt)
        let model = RunReview.make(
            workout: workout, telemetry: telemetry, stepActuals: [], shoe: nil)
        XCTAssertTrue(model.stepRows.isEmpty)
        XCTAssertEqual(model.splits.count, 2)
    }

    // MARK: - Polyline decode

    func testDecodePublishedGoogleExample() {
        let coordinates = EncodedPolyline.decode("_p~iF~ps|U_ulLnnqC_mqNnzl^")
        XCTAssertEqual(coordinates.count, 3)
        XCTAssertEqual(coordinates[0].latitude, 38.5, accuracy: 1e-5)
        XCTAssertEqual(coordinates[0].longitude, -120.2, accuracy: 1e-5)
        XCTAssertEqual(coordinates[2].latitude, 43.252, accuracy: 1e-5)
        XCTAssertEqual(coordinates[2].longitude, -126.1, accuracy: 1e-5)
    }

    func testDecodeRoundTripsRecordedRoute() {
        let samples = scriptedSamples(
            segments: [(60, 310), (100, 250), (30, 350), (100, 250), (60, 340)])
        let decoded = EncodedPolyline.decode(EncodedPolyline.encode(samples: samples))
        XCTAssertEqual(decoded.count, samples.count)
        for (coordinate, sample) in zip(decoded, samples) {
            XCTAssertEqual(coordinate.latitude, sample.latitude, accuracy: 1e-4)
            XCTAssertEqual(coordinate.longitude, sample.longitude, accuracy: 1e-4)
        }
    }

    func testDecodeDropsIncompleteTailAndHandlesEmpty() {
        XCTAssertEqual(EncodedPolyline.decode(""), [])
        // First pair complete, second latitude has no longitude.
        let partial = EncodedPolyline.decode("_p~iF~ps|U_ulL")
        XCTAssertEqual(partial.count, 1)
        XCTAssertEqual(partial[0].latitude, 38.5, accuracy: 1e-5)
    }

    // MARK: - Local-only storage

    func testStepActualsPersistLocallyAndSurviveDTOApply() throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let telemetryDTO = EnduranceTelemetryDTO(
            id: UUID(), workoutId: UUID(), distanceM: 1255,
            createdAt: start, updatedAt: start, clientUpdatedAt: start)
        let stored = EnduranceTelemetry(dto: telemetryDTO)
        context.insert(stored)
        let actuals = [
            StepActual(stepIndex: 0, durationSeconds: 60, distanceMeters: 193.5,
                       avgPaceSecPerKm: 310, completed: true),
            StepActual(stepIndex: 1, durationSeconds: 100, distanceMeters: 400,
                       avgPaceSecPerKm: 250, completed: true),
        ]
        stored.stepActuals = actuals
        try context.save()

        var replacement = telemetryDTO
        replacement.distanceM = 2000
        stored.apply(dto: replacement)
        try context.save()

        let fetched = try XCTUnwrap(
            try context.fetch(FetchDescriptor<EnduranceTelemetry>()).first)
        XCTAssertEqual(fetched.distanceM, 2000)
        XCTAssertEqual(fetched.stepActuals, actuals, "sync apply must not erase local actuals")
    }
}
