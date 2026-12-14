import Foundation
import SwiftData
import XCTest
@testable import ToroKit

/// End-to-end outbox proof for #44: a run built with `RunBuilder`
/// persists locally, enqueues as one workout upsert whose nested
/// `endurance_steps` are the expanded repeat block, and the server
/// row (as echoed by the fake API) carries the same steps back.
@MainActor
final class RunBuilderSyncTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    func testBuiltRunSyncsAndRoundTripsUnchanged() async throws {
        var builder = RunBuilder.newRun(
            scheduledDate: CalendarDay(year: 2026, month: 12, day: 20)
        )
        builder.title = "Track night"
        builder.addRepeatBlock(
            work: RunStepDraft(
                stepType: .interval, targetType: .distance, targetValue: 400,
                paceMinSecKm: 270, paceMaxSecKm: 300
            ),
            recovery: RunStepDraft(
                stepType: .recovery, targetType: .time, targetValue: 90
            ),
            count: 6
        )
        builder.addStep(RunStepDraft(
            stepType: .cooldown, targetType: .time, targetValue: 300
        ))
        let workoutID = UUID()
        let dto = builder.makeWorkout(id: workoutID, now: t0, prior: nil)
        XCTAssertEqual(dto.enduranceSteps.count, 14)

        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let workout = Workout(dto: dto)
        context.insert(workout)
        for step in workout.enduranceSteps ?? [] {
            context.insert(step)
        }
        try context.save()

        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: true)
        let clock = FakeClock(t0)
        let engine = SyncEngine(
            container: container, api: api, connectivity: connectivity,
            now: { clock.now }, sleeper: { _ in }
        )
        try engine.enqueue(dto)
        await engine.syncNow()

        XCTAssertEqual(engine.pendingCount, 0)
        XCTAssertTrue(api.upserts.contains {
            $0.path == "workouts" && $0.id == workoutID
        })

        // Server side: the stored row carries the expanded steps.
        let serverRow = try XCTUnwrap(api.serverRow(WorkoutDTO.self, id: workoutID))
        XCTAssertEqual(serverRow.enduranceSteps.count, 14)
        XCTAssertEqual(serverRow.enduranceSteps.map(\.stepIndex), Array(0..<14))
        XCTAssertEqual(
            serverRow.enduranceSteps.map(\.id), dto.enduranceSteps.map(\.id)
        )
        XCTAssertEqual(
            serverRow.enduranceSteps.map(\.targetValue),
            dto.enduranceSteps.map(\.targetValue)
        )
        XCTAssertEqual(serverRow.enduranceSteps[1].paceMinSecKm, 270)
        XCTAssertEqual(serverRow.enduranceSteps[2].targetValue, 90)

        // Local side: the merged echo still reads back as the same run.
        let fetched = try XCTUnwrap(try context.fetch(
            FetchDescriptor<Workout>(predicate: #Predicate { $0.id == workoutID })
        ).first)
        let local = fetched.dto
        XCTAssertEqual(local.enduranceSteps.count, 14)
        XCTAssertEqual(local.enduranceSteps.map(\.id), dto.enduranceSteps.map(\.id))
        XCTAssertEqual(local.enduranceSteps.map(\.stepIndex), Array(0..<14))
    }
}
