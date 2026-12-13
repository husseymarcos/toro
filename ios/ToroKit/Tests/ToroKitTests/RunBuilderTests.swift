import Foundation
import SwiftData
import XCTest
@testable import ToroKit

/// Repeat expansion and workout building for the structured-run
/// builder (#44). The headline case is the brief's example:
/// "6 × 400 m / 90 s" must save as 12 ordered `endurance_steps`.
final class RunBuilderTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)
    private let t1 = Date(timeIntervalSince1970: 1_800_003_600)

    private func draft(
        _ type: StepType, _ targetType: TargetType, _ value: Double,
        paceMin: Int? = nil, paceMax: Int? = nil, hrZone: String? = nil,
        id: UUID = UUID()
    ) -> RunStepDraft {
        RunStepDraft(
            id: id, stepType: type, targetType: targetType,
            targetValue: value, paceMinSecKm: paceMin,
            paceMaxSecKm: paceMax, hrZone: hrZone
        )
    }

    // MARK: - Repeat expansion

    func testRepeatBlockExpandsToInterleavedOrderedSteps() {
        let workID = UUID()
        let recoveryID = UUID()
        var builder = RunBuilder.newRun(scheduledDate: nil)
        builder.addRepeatBlock(
            work: draft(.interval, .distance, 400, paceMin: 270, paceMax: 300, id: workID),
            recovery: draft(.recovery, .time, 90, id: recoveryID),
            count: 6
        )

        let steps = builder.expand()

        XCTAssertEqual(steps.count, 1 + 12) // warmup + 6 × (work + recovery)
        XCTAssertEqual(steps[0].stepType, .warmup)
        let repeats = Array(steps.dropFirst())
        XCTAssertEqual(Set(repeats.map(\.id)).count, 12)
        XCTAssertEqual(repeats[0].id, workID)
        XCTAssertEqual(repeats[1].id, recoveryID)
        for rep in 0..<6 {
            let work = repeats[rep * 2]
            let recovery = repeats[rep * 2 + 1]
            XCTAssertEqual(work.stepType, .interval)
            XCTAssertEqual(work.targetType, .distance)
            XCTAssertEqual(work.targetValue, 400)
            XCTAssertEqual(work.paceMinSecKm, 270)
            XCTAssertEqual(work.paceMaxSecKm, 300)
            XCTAssertEqual(recovery.stepType, .recovery)
            XCTAssertEqual(recovery.targetType, .time)
            XCTAssertEqual(recovery.targetValue, 90)
        }
        XCTAssertEqual(builder.totalDistanceMeters, 2400)
        XCTAssertEqual(builder.totalTimeSeconds, 600 + 6 * 90)
    }

    func testRepeatBlockWithoutRecoveryExpandsToWorkStepsOnly() {
        let block = RunBuilderBlock.repeated(
            work: draft(.interval, .distance, 200), recovery: nil, count: 3
        )
        let builder = RunBuilder(title: "Reps", scheduledDate: nil, blocks: [block])

        let steps = builder.expand()

        XCTAssertEqual(steps.count, 3)
        XCTAssertTrue(steps.allSatisfy { $0.stepType == .interval && $0.targetValue == 200 })
        XCTAssertEqual(Set(steps.map(\.id)).count, 3)
    }

    func testRepeatCountChangeKeepsSurvivingRepetitionIDs() {
        var block = RunBuilderBlock.repeated(
            work: draft(.interval, .distance, 400),
            recovery: draft(.recovery, .time, 90),
            count: 2
        )
        let before = RunBuilder(title: "x", scheduledDate: nil, blocks: [block]).expand()

        block.setRepeatCount(4)
        let grown = RunBuilder(title: "x", scheduledDate: nil, blocks: [block]).expand()
        XCTAssertEqual(grown.count, 8)
        XCTAssertEqual(grown.prefix(4).map(\.id), before.map(\.id))

        block.setRepeatCount(1)
        let shrunk = RunBuilder(title: "x", scheduledDate: nil, blocks: [block]).expand()
        XCTAssertEqual(shrunk.count, 2)
        XCTAssertEqual(shrunk.map(\.id), Array(before.prefix(2).map(\.id)))
    }

    func testRepeatCountClampsToAtLeastOne() {
        var block = RunBuilderBlock.repeated(
            work: draft(.interval, .distance, 400), recovery: nil, count: 0
        )
        let builder = RunBuilder(title: "x", scheduledDate: nil, blocks: [block])
        XCTAssertEqual(builder.expand().count, 1)

        block.setRepeatCount(0)
        XCTAssertEqual(
            RunBuilder(title: "x", scheduledDate: nil, blocks: [block]).expand().count, 1
        )
    }

    // MARK: - Block editing

    func testMoveAndRemoveBlocks() {
        var builder = RunBuilder.newRun(scheduledDate: nil)
        let steady = draft(.steady, .distance, 2000)
        let cooldown = draft(.cooldown, .time, 300)
        builder.addStep(steady)
        builder.addStep(cooldown)
        XCTAssertEqual(builder.expand().map(\.stepType), [.warmup, .steady, .cooldown])

        builder.moveBlocks(fromOffsets: IndexSet(integer: 2), toOffset: 0)
        XCTAssertEqual(builder.expand().map(\.stepType), [.cooldown, .warmup, .steady])

        builder.removeBlocks(at: IndexSet(integer: 1))
        XCTAssertEqual(builder.expand().map(\.stepType), [.cooldown, .steady])
    }

    func testNewRunTemplateIsValid() {
        let builder = RunBuilder.newRun(scheduledDate: nil)
        XCTAssertTrue(builder.isValid)
        XCTAssertEqual(builder.errors, [])
    }

    // MARK: - Validation

    func testValidationFlagsBlankTitleNoStepsAndBadTargets() {
        XCTAssertFalse(RunBuilder(title: "  ", scheduledDate: nil, blocks: []).isValid)

        var zeroTarget = RunBuilder.newRun(scheduledDate: nil)
        zeroTarget.blocks = [.single(draft(.steady, .time, 0))]
        XCTAssertTrue(zeroTarget.errors.contains { $0.contains("above zero") })

        var invertedPace = RunBuilder.newRun(scheduledDate: nil)
        invertedPace.blocks = [
            .single(draft(.interval, .distance, 400, paceMin: 360, paceMax: 300)),
        ]
        XCTAssertTrue(invertedPace.errors.contains { $0.contains("upside down") })
        XCTAssertFalse(invertedPace.isValid)
    }

    // MARK: - Workout DTO building

    private func sampleBuilder() -> RunBuilder {
        var builder = RunBuilder.newRun(
            scheduledDate: CalendarDay(year: 2026, month: 12, day: 20)
        )
        builder.title = "Track night"
        builder.addRepeatBlock(
            work: draft(.interval, .distance, 400, paceMin: 270, paceMax: 300),
            recovery: draft(.recovery, .time, 90),
            count: 6
        )
        builder.addStep(draft(.cooldown, .time, 300))
        return builder
    }

    func testMakeWorkoutForNewRunCarriesExpandedSteps() {
        let builder = sampleBuilder()
        let workoutID = UUID()
        let dto = builder.makeWorkout(id: workoutID, now: t0, prior: nil)

        XCTAssertEqual(dto.discipline, .run)
        XCTAssertEqual(dto.status, .planned)
        XCTAssertEqual(dto.title, "Track night")
        XCTAssertEqual(dto.scheduledDate, CalendarDay(year: 2026, month: 12, day: 20))
        XCTAssertEqual(dto.clientUpdatedAt, t0)
        XCTAssertEqual(dto.enduranceSteps.count, 14)
        XCTAssertEqual(dto.enduranceSteps.map(\.stepIndex), Array(0..<14))
        XCTAssertTrue(dto.enduranceSteps.allSatisfy { $0.workoutId == workoutID })
        XCTAssertTrue(dto.enduranceSteps.allSatisfy { $0.clientUpdatedAt == t0 })
        XCTAssertEqual(dto.enduranceSteps[1].targetValue, 400)
        XCTAssertEqual(dto.enduranceSteps[2].targetValue, 90)
        XCTAssertEqual(dto.enduranceSteps[13].stepType, .cooldown)
    }

    func testUpsertRequestEncodesExpandedSteps() throws {
        let dto = sampleBuilder().makeWorkout(id: UUID(), now: t0, prior: nil)
        let data = try ToroJSONCoding.makeEncoder().encode(dto.asUpsertRequest())
        let json = try XCTUnwrap(String(data: data, encoding: .utf8))

        XCTAssertTrue(json.contains("\"endurance_steps\""))
        XCTAssertTrue(json.contains("\"step_index\":13"))
        XCTAssertTrue(json.contains("\"step_type\":\"interval\""))
        XCTAssertTrue(json.contains("\"pace_min_sec_km\":270"))
    }

    func testLoadingStoredWorkoutAndRebuildingPreservesSteps() {
        let stored = sampleBuilder().makeWorkout(id: UUID(), now: t0, prior: nil)
        let rebuilt = RunBuilder(workout: stored)
            .makeWorkout(id: stored.id, now: t1, prior: stored)

        XCTAssertEqual(rebuilt.enduranceSteps.count, stored.enduranceSteps.count)
        for (new, old) in zip(rebuilt.enduranceSteps, stored.enduranceSteps) {
            XCTAssertEqual(new.id, old.id)
            XCTAssertEqual(new.stepIndex, old.stepIndex)
            XCTAssertEqual(new.stepType, old.stepType)
            XCTAssertEqual(new.targetType, old.targetType)
            XCTAssertEqual(new.targetValue, old.targetValue)
            XCTAssertEqual(new.paceMinSecKm, old.paceMinSecKm)
            XCTAssertEqual(new.paceMaxSecKm, old.paceMaxSecKm)
            // Nothing changed, so no step earns a newer timestamp;
            // only the workout itself advances (for omissions).
            XCTAssertEqual(new.clientUpdatedAt, old.clientUpdatedAt)
            XCTAssertEqual(new.createdAt, old.createdAt)
        }
        XCTAssertEqual(rebuilt.clientUpdatedAt, t1)
    }

    func testEditBumpsOnlyChangedStepsAndDropsRemovedOnes() {
        let stored = sampleBuilder().makeWorkout(id: UUID(), now: t0, prior: nil)
        var builder = RunBuilder(workout: stored)
        // Change the first recovery's target and move the cooldown first.
        builder.blocks[2] = .single(draft(.recovery, .time, 120))
        let cooldown = builder.blocks.remove(at: builder.blocks.count - 1)
        builder.blocks.insert(cooldown, at: 0)

        let edited = builder.makeWorkout(id: stored.id, now: t1, prior: stored)
        let byID = Dictionary(uniqueKeysWithValues: edited.enduranceSteps.map { ($0.id, $0) })

        XCTAssertEqual(edited.enduranceSteps.count, 14) // one recovery replaced in place
        XCTAssertEqual(edited.enduranceSteps[0].stepType, .cooldown)
        XCTAssertEqual(edited.enduranceSteps[0].clientUpdatedAt, t1) // moved: 13 -> 0
        // Old recovery at index 2 is gone from the payload (omitted).
        XCTAssertNil(byID[stored.enduranceSteps[2].id])
        // The new recovery is a fresh row at t1; neighbours keep t0.
        let newRecovery = edited.enduranceSteps.first { $0.targetValue == 120 }
        XCTAssertEqual(newRecovery?.clientUpdatedAt, t1)
        XCTAssertEqual(newRecovery?.stepIndex, 3)
        // Every surviving step shifted position, so each earns t1.
        XCTAssertEqual(edited.enduranceSteps[1].clientUpdatedAt, t1)
        XCTAssertEqual(edited.clientUpdatedAt, t1)
    }

    func testSummaryTotalsOverStoredSteps() {
        let steps = sampleBuilder().makeWorkout(id: UUID(), now: t0, prior: nil).enduranceSteps
        XCTAssertEqual(RunWorkoutSummary.totalDistanceMeters(steps), 2400)
        XCTAssertEqual(RunWorkoutSummary.totalTimeSeconds(steps), 600 + 6 * 90 + 300)
    }
}
