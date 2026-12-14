import Foundation
import SwiftData
import XCTest
@testable import ToroKit

/// Completion mapping and the GPX end-to-end proof for #45: a full
/// simulated interval run parsed from GPX drives the engine to
/// `.finished`, becomes a completed workout with telemetry, waits
/// in the outbox while offline, and syncs unchanged once online.
@MainActor
final class RunCompletionTests: XCTestCase {
    private let gpxStart = Date(timeIntervalSince1970: 1_767_254_400)

    // MARK: - Helpers

    private func speed(forPaceSecPerKm pace: Double) -> Double { 1000 / pace }

    /// One planned interval workout: warmup, two 400 m intervals with
    /// recoveries, cooldown — 350 s at the scripted paces.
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

    private func plannedWorkout(id: UUID) -> WorkoutDTO {
        let drafts: [(StepType, TargetType, Double, Int?, Int?)] = [
            (.warmup, .time, 60, 290, 330),
            (.interval, .distance, 400, 240, 260),
            (.recovery, .time, 30, 330, 370),
            (.interval, .distance, 400, 240, 260),
            (.cooldown, .time, 60, 320, 360),
        ]
        let steps = drafts.enumerated().map { index, draft in
            EnduranceStepDTO(
                id: UUID(), workoutId: id, stepIndex: index, stepType: draft.0,
                targetType: draft.1, targetValue: draft.2,
                paceMinSecKm: draft.3, paceMaxSecKm: draft.4,
                createdAt: gpxStart, updatedAt: gpxStart, clientUpdatedAt: gpxStart
            )
        }
        return WorkoutDTO(
            id: id, discipline: .run, title: "Intervals", status: .planned,
            enduranceSteps: steps,
            createdAt: gpxStart, updatedAt: gpxStart, clientUpdatedAt: gpxStart
        )
    }

    /// GPX track points every 5 s along the equator, following the
    /// interval script above (310 / 250 / 350 / 250 / 340 sec/km).
    private func intervalGPX() -> Data {
        let segments: [(seconds: TimeInterval, pace: Double)] = [
            (60, 310), (100, 250), (30, 350), (100, 250), (60, 340),
        ]
        let metersPerDegree = RunMetrics.earthRadiusMeters * .pi / 180
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime]
        var points = ""
        var latitude = 0.0
        var elapsed: TimeInterval = 0
        func appendPoint() {
            let time = formatter.string(from: gpxStart.addingTimeInterval(elapsed))
            points += "<trkpt lat=\"\(String(format: "%.7f", latitude))\" lon=\"0.0000000\">"
                + "<time>\(time)</time></trkpt>\n"
        }
        appendPoint()
        for segment in segments {
            var done: TimeInterval = 0
            while done < segment.seconds {
                latitude += speed(forPaceSecPerKm: segment.pace) * 5 / metersPerDegree
                elapsed += 5
                done += 5
                appendPoint()
            }
        }
        let gpx = """
        <?xml version="1.0" encoding="UTF-8"?>
        <gpx version="1.1" creator="ToroKit tests" xmlns="http://www.topografix.com/GPX/1/1">
        <trk><name>Simulated intervals</name><trkseg>
        \(points)</trkseg></trk>
        </gpx>
        """
        return Data(gpx.utf8)
    }

    private func recordedFromGPX() throws -> RecordedRun {
        let parsed = try GPXParser.parse(data: intervalGPX())
        let accepted = LocationFixFilter.filter(parsed)
        XCTAssertEqual(accepted.count, parsed.count, "scripted route has no glitches")
        return RecordedRun(
            samples: accepted,
            startedAt: accepted[0].timestamp,
            endedAt: accepted[accepted.count - 1].timestamp
        )
    }

    // MARK: - DTO mapping

    func testEnduranceStepMapsFromDTO() {
        let dto = EnduranceStepDTO(
            id: UUID(), workoutId: UUID(), stepIndex: 3, stepType: .interval,
            targetType: .distance, targetValue: 400,
            paceMinSecKm: 240, paceMaxSecKm: 260, hrZone: "Zone 4",
            createdAt: gpxStart, updatedAt: gpxStart, clientUpdatedAt: gpxStart
        )
        let step = EnduranceStep(dto: dto)
        XCTAssertEqual(step.index, 3)
        XCTAssertEqual(step.type, .interval)
        XCTAssertEqual(step.targetType, .distance)
        XCTAssertEqual(step.targetValue, 400)
        XCTAssertEqual(step.paceMinSecPerKm, 240)
        XCTAssertEqual(step.paceMaxSecPerKm, 260)
        XCTAssertEqual(step.hrZone, "Zone 4")
    }

    // MARK: - Completion mapping

    func testPlannedRunCompletesWithTelemetry() throws {
        let recorded = try recordedFromGPX()
        let workoutID = UUID()
        let shoeID = UUID()
        let (workout, telemetry) = RunCompletion.make(
            prior: plannedWorkout(id: workoutID), workoutID: workoutID,
            recorded: recorded, rpe: 7.5, shoeId: shoeID,
            telemetryID: UUID(), now: recorded.endedAt
        )

        XCTAssertEqual(workout.id, workoutID)
        XCTAssertEqual(workout.status, .completed)
        XCTAssertEqual(workout.title, "Intervals")
        XCTAssertEqual(workout.enduranceSteps.count, 5, "planned steps carry over")
        XCTAssertEqual(workout.startedAt, recorded.startedAt)
        XCTAssertEqual(workout.endedAt, recorded.endedAt)
        XCTAssertEqual(workout.durationSec, 350)
        XCTAssertEqual(workout.rpe, 7.5)
        XCTAssertEqual(workout.shoeId, shoeID)
        XCTAssertEqual(workout.clientUpdatedAt, recorded.endedAt)

        XCTAssertEqual(telemetry.workoutId, workoutID)
        XCTAssertEqual(telemetry.distanceM ?? 0, recorded.totalDistanceMeters, accuracy: 0.5)
        XCTAssertEqual(telemetry.avgPaceSecKm ?? 0, recorded.avgPaceSecPerKm ?? -1, accuracy: 0.001)
        XCTAssertEqual(telemetry.elevationGainM ?? 0, 0, accuracy: 0.001)
        XCTAssertEqual(telemetry.splits?.count, 1, "1255 m crosses one kilometre")
        XCTAssertEqual(telemetry.splits?.first?.index, 0)
        XCTAssertEqual(telemetry.splits?.first?.distanceM, 1000)
        XCTAssertFalse(telemetry.routePolyline?.isEmpty ?? true)
    }

    func testFreeRunCompletesAsNewWorkout() throws {
        let recorded = try recordedFromGPX()
        let (workout, telemetry) = RunCompletion.make(
            prior: nil, workoutID: UUID(), recorded: recorded,
            rpe: nil, shoeId: nil, telemetryID: UUID(), now: recorded.endedAt
        )
        XCTAssertEqual(workout.discipline, .run)
        XCTAssertEqual(workout.title, "Free run")
        XCTAssertEqual(workout.status, .completed)
        XCTAssertTrue(workout.enduranceSteps.isEmpty)
        XCTAssertEqual(telemetry.workoutId, workout.id)
    }

    func testSplitsInterpolateAndAvgPaceNeedsDistance() {
        // 3.125 m/s for 650 s: 50 m per 16 s sample, 1 km every 320 s.
        let start = Date(timeIntervalSince1970: 0)
        let samples = (0...41).map { index in
            RunSample(
                timestamp: start.addingTimeInterval(TimeInterval(index * 16)),
                latitude: Double(index) * 50 / (RunMetrics.earthRadiusMeters * .pi / 180),
                longitude: 0, horizontalAccuracyMeters: 5
            )
        }
        let recorded = RecordedRun(
            samples: samples, startedAt: samples[0].timestamp,
            endedAt: samples[samples.count - 1].timestamp
        )
        XCTAssertEqual(recorded.splits.map(\.durationSec), [320, 320])
        for split in recorded.splits {
            XCTAssertEqual(split.avgPaceSecKm ?? -1, 320, accuracy: 0.001)
        }
        XCTAssertEqual(recorded.avgPaceSecPerKm ?? -1, 320, accuracy: 0.001)

        let still = RecordedRun(
            samples: [samples[0]], startedAt: start, endedAt: start)
        XCTAssertNil(still.avgPaceSecPerKm)
        XCTAssertTrue(still.splits.isEmpty)
    }

    // MARK: - GPX end to end + offline sync

    func testGPXIntervalRunCompletesAndSyncsFromOutbox() async throws {
        let recorded = try recordedFromGPX()
        let steps = intervalSteps()
        let engine = RunEngine(steps: steps)
        var events: [RunEvent] = []
        for index in recorded.samples.indices {
            events += engine.ingest(RunEngineSample(
                timestamp: recorded.samples[index].timestamp,
                distanceMeters: RunMetrics.totalDistanceMeters(
                    samples: Array(recorded.samples[0...index]))))
        }
        let startedIndices = events.compactMap { event -> Int? in
            if case .stepStarted(let step) = event { return step.index }
            return nil
        }
        XCTAssertEqual(startedIndices, [0, 1, 2, 3, 4])
        XCTAssertTrue(events.contains(.finished), "GPX run finishes every step")
        XCTAssertTrue(engine.isFinished)

        let workoutID = UUID()
        let (workoutDTO, telemetryDTO) = RunCompletion.make(
            prior: plannedWorkout(id: workoutID), workoutID: workoutID,
            recorded: recorded, rpe: 8, shoeId: nil,
            telemetryID: UUID(), now: recorded.endedAt
        )

        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let workout = Workout(dto: workoutDTO)
        context.insert(workout)
        for step in workout.enduranceSteps ?? [] { context.insert(step) }
        let telemetry = EnduranceTelemetry(dto: telemetryDTO)
        telemetry.workout = workout
        workout.telemetry = telemetry
        context.insert(telemetry)
        try context.save()

        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: false)
        let clock = FakeClock(recorded.endedAt)
        let sync = SyncEngine(
            container: container, api: api, connectivity: connectivity,
            now: { clock.now }, sleeper: { _ in }
        )
        try sync.enqueueAll([
            try OutboxWrite.upsert(workoutDTO),
            try OutboxWrite.upsert(telemetryDTO),
        ])

        // Offline: nothing reaches the server; both rows wait locally.
        await sync.syncNow()
        XCTAssertEqual(sync.pendingCount, 2)
        XCTAssertNil(api.serverRow(WorkoutDTO.self, id: workoutID))
        XCTAssertNil(api.serverRow(EnduranceTelemetryDTO.self, id: telemetryDTO.id))

        // Back online: the completed workout and its telemetry land.
        connectivity.setOnline(true)
        await sync.syncNow()
        XCTAssertEqual(sync.pendingCount, 0)
        let serverWorkout = try XCTUnwrap(api.serverRow(WorkoutDTO.self, id: workoutID))
        XCTAssertEqual(serverWorkout.status, .completed)
        XCTAssertEqual(serverWorkout.durationSec, 350)
        XCTAssertEqual(serverWorkout.rpe, 8)
        let serverTelemetry = try XCTUnwrap(
            api.serverRow(EnduranceTelemetryDTO.self, id: telemetryDTO.id))
        XCTAssertEqual(serverTelemetry.distanceM ?? 0, recorded.totalDistanceMeters, accuracy: 0.5)
        XCTAssertEqual(serverTelemetry.splits?.count, 1)
        XCTAssertFalse(serverTelemetry.routePolyline?.isEmpty ?? true)
    }
}
