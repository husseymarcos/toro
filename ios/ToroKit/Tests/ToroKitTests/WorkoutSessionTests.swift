import Foundation
import SwiftData
import XCTest
@testable import ToroKit

/// Records rest-timer Live Activity calls instead of touching
/// ActivityKit (the app-target controller tests cover the real
/// adapter; this stub proves the session drives the adapter —
/// start/adjust/finish — correctly).
@MainActor
final class StubRestController: WorkoutRestTimerControlling {
    struct Start: Equatable {
        var timer: RestTimer
        var workoutID: UUID
        var exerciseName: String
        var nextSetLabel: String
    }

    private(set) var starts: [Start] = []
    private(set) var finishes = 0
    private(set) var currentTimer: RestTimer?

    func startImmediately(
        timer: RestTimer, workoutID: UUID, exerciseName: String,
        nextSetLabel: String
    ) {
        starts.append(Start(
            timer: timer, workoutID: workoutID,
            exerciseName: exerciseName, nextSetLabel: nextSetLabel))
        currentTimer = timer
    }

    @discardableResult
    func adjustImmediately(
        by delta: TimeInterval, at now: Date
    ) -> RestTimer? {
        guard let currentTimer else { return nil }
        let adjusted = currentTimer.adjusted(by: delta, at: now)
        self.currentTimer = adjusted
        return adjusted
    }

    func finishImmediately(dismissImmediately: Bool) {
        finishes += 1
        currentTimer = nil
    }
}

/// Records haptic alerts fired by the session's rest evaluation.
final class StubRestHaptics: RestAlertFiring, @unchecked Sendable {
    private let lock = NSLock()
    private var firedAlerts: [[RestTimerAlerts.Alert]] = []

    var batches: [[RestTimerAlerts.Alert]] {
        lock.lock()
        defer { lock.unlock() }
        return firedAlerts
    }

    var allAlerts: [RestTimerAlerts.Alert] { batches.flatMap { $0 } }

    func fire(_ alerts: [RestTimerAlerts.Alert]) {
        lock.withLock { firedAlerts.append(alerts) }
    }
}

/// `WorkoutSession` (#33/#36 deepening): set completion → rest
/// start/undo (trigger rule included), next-set label wrap-around,
/// superset rendering, notes flushing, single-flight finish, and
/// best-effort Health export — over in-memory SwiftData with stub
/// ActivityKit/haptics/Health adapters.
@MainActor
final class WorkoutSessionTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    // MARK: - Builders

    private func uuid(_ n: Int) -> UUID {
        UUID(uuidString: String(format: "00000000-0000-0000-0000-%012d", n))!
    }

    private struct Fixture {
        var container: ModelContainer
        var context: ModelContext
        var clock: FakeClock
        var logger: WorkoutLogger
        var controller: StubRestController
        var haptics: StubRestHaptics
        var healthStore: StubHealthKitSyncStore
    }

    private func makeFixture(
        healthEnabled: Bool = true
    ) throws -> Fixture {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let clock = FakeClock(t0)
        let logger = WorkoutLogger(now: { clock.now })
        return Fixture(
            container: container,
            context: ModelContext(container),
            clock: clock,
            logger: logger,
            controller: StubRestController(),
            haptics: StubRestHaptics(),
            healthStore: StubHealthKitSyncStore())
    }

    private func makeSession(
        _ fixture: Fixture, workoutId: UUID,
        healthEnabled: Bool = true, configure: Bool = true
    ) -> WorkoutSession {
        let clock = fixture.clock
        let session = WorkoutSession(
            workoutId: workoutId,
            logger: fixture.logger,
            restController: fixture.controller,
            haptics: fixture.haptics,
            healthStore: fixture.healthStore,
            healthExportEnabled: healthEnabled,
            now: { clock.now })
        if configure {
            session.configure(modelContext: fixture.context)
        }
        return session
    }

    private func libraryExercise(
        _ fixture: Fixture, _ n: Int, _ name: String,
        equipment: String? = "barbell"
    ) -> Exercise {
        let exercise = Exercise(
            id: uuid(n), name: name, primaryMuscle: "Chest",
            equipment: equipment, isCustom: false, clientUpdatedAt: t0)
        fixture.context.insert(exercise)
        return exercise
    }

    /// A started empty workout with one Bench Press slot (3 seeded
    /// working sets, no history) whose rest is `restSec`.
    private func benchWorkout(
        _ fixture: Fixture, restSec: Int? = 120
    ) throws -> (workout: Workout, slot: WorkoutExercise, sets: [WorkoutSet]) {
        let session = makeSession(fixture, workoutId: uuid(1))
        let workout = try fixture.logger.startEmptyWorkout(in: fixture.context)
        let bench = libraryExercise(fixture, 900, "Bench Press")
        try fixture.context.save()
        let slot = try session.addExercise(bench, to: workout)
        slot.restSec = restSec
        let sets = (slot.workoutSets ?? [])
            .sorted { $0.setIndex < $1.setIndex }
        return (workout, slot, sets)
    }

    // MARK: - Next-set label (pure rules)

    private func labelDTO(
        _ n: Int, slot: Int, index: Int, completed: Bool = false
    ) -> WorkoutSetDTO {
        WorkoutSetDTO(
            id: uuid(n), workoutExerciseId: uuid(slot), setIndex: index,
            setType: .working,
            completedAt: completed ? t0 : nil,
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
    }

    private func labelSlot(
        _ n: Int, workoutId: UUID, exerciseId: UUID, order: Int,
        sets: [WorkoutSetDTO]
    ) -> WorkoutExerciseDTO {
        WorkoutExerciseDTO(
            id: uuid(n), workoutId: workoutId, exerciseId: exerciseId,
            orderIndex: order, workoutSets: sets,
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
    }

    private func labelWorkout(_ slots: [WorkoutExerciseDTO]) -> WorkoutDTO {
        WorkoutDTO(
            id: uuid(9000), discipline: .lift, title: "Lift",
            status: .planned, workoutExercises: slots,
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
    }

    func testNextSetLabelPrefersNextSetOfSameExercise() {
        let workout = labelWorkout([
            labelSlot(1, workoutId: uuid(9000), exerciseId: uuid(901),
                      order: 0, sets: [
                          labelDTO(101, slot: 1, index: 0, completed: true),
                          labelDTO(102, slot: 1, index: 1),
                          labelDTO(103, slot: 1, index: 2),
                      ]),
            labelSlot(2, workoutId: uuid(9000), exerciseId: uuid(902),
                      order: 1, sets: [
                          labelDTO(201, slot: 2, index: 0),
                      ]),
        ])
        let names = [uuid(901): "Bench Press", uuid(902): "Row"]
        // After set 1: set 2 of the same exercise wins over Row.
        XCTAssertEqual(
            WorkoutLogging.nextSetLabel(
                afterSetID: uuid(101), in: workout,
                exerciseNamesByID: names),
            "Set 2")
    }

    func testNextSetLabelFallsToNextExerciseThenWrapsAround() {
        let names = [uuid(901): "Bench Press", uuid(902): "Row"]
        // Bench done; Row's first set is next (named).
        var workout = labelWorkout([
            labelSlot(1, workoutId: uuid(9000), exerciseId: uuid(901),
                      order: 0, sets: [
                          labelDTO(101, slot: 1, index: 0, completed: true),
                      ]),
            labelSlot(2, workoutId: uuid(9000), exerciseId: uuid(902),
                      order: 1, sets: [
                          labelDTO(201, slot: 2, index: 0),
                      ]),
        ])
        XCTAssertEqual(
            WorkoutLogging.nextSetLabel(
                afterSetID: uuid(101), in: workout,
                exerciseNamesByID: names),
            "Row · Set 1")

        // Out-of-order completion: Bench set 2 done while set 1 is
        // still pending and Row is fully done — wrap back to the
        // same exercise's earlier set.
        workout = labelWorkout([
            labelSlot(1, workoutId: uuid(9000), exerciseId: uuid(901),
                      order: 0, sets: [
                          labelDTO(101, slot: 1, index: 0),
                          labelDTO(102, slot: 1, index: 1, completed: true),
                      ]),
            labelSlot(2, workoutId: uuid(9000), exerciseId: uuid(902),
                      order: 1, sets: [
                          labelDTO(201, slot: 2, index: 0, completed: true),
                      ]),
        ])
        XCTAssertEqual(
            WorkoutLogging.nextSetLabel(
                afterSetID: uuid(102), in: workout,
                exerciseNamesByID: names),
            "Set 1")

        // Last set of the last exercise done with an earlier
        // exercise still pending: wrap names that exercise.
        workout = labelWorkout([
            labelSlot(1, workoutId: uuid(9000), exerciseId: uuid(901),
                      order: 0, sets: [
                          labelDTO(101, slot: 1, index: 0),
                      ]),
            labelSlot(2, workoutId: uuid(9000), exerciseId: uuid(902),
                      order: 1, sets: [
                          labelDTO(201, slot: 2, index: 0, completed: true),
                      ]),
        ])
        XCTAssertEqual(
            WorkoutLogging.nextSetLabel(
                afterSetID: uuid(201), in: workout,
                exerciseNamesByID: names),
            "Bench Press · Set 1")
    }

    func testNextSetLabelFinishMissingSetAndMissingName() {
        let done = labelWorkout([
            labelSlot(1, workoutId: uuid(9000), exerciseId: uuid(901),
                      order: 0, sets: [
                          labelDTO(101, slot: 1, index: 0, completed: true),
                      ]),
        ])
        XCTAssertEqual(
            WorkoutLogging.nextSetLabel(
                afterSetID: uuid(101), in: done, exerciseNamesByID: [:]),
            "Finish workout")
        XCTAssertEqual(
            WorkoutLogging.nextSetLabel(
                afterSetID: uuid(999), in: done, exerciseNamesByID: [:]),
            "Next set", "A set absent from the workout keeps the fallback")

        // Unknown candidate exercise name falls back generically.
        let named = labelWorkout([
            labelSlot(1, workoutId: uuid(9000), exerciseId: uuid(901),
                      order: 0, sets: [
                          labelDTO(101, slot: 1, index: 0, completed: true),
                      ]),
            labelSlot(2, workoutId: uuid(9000), exerciseId: uuid(902),
                      order: 1, sets: [
                          labelDTO(201, slot: 2, index: 0),
                      ]),
        ])
        XCTAssertEqual(
            WorkoutLogging.nextSetLabel(
                afterSetID: uuid(101), in: named, exerciseNamesByID: [:]),
            "Next exercise · Set 1")
    }

    // MARK: - Set completion and rest lifecycle

    func testWorkingCompletionStartsRestOnlyTriggerUndoEndsIt() throws {
        let fixture = try makeFixture()
        let (workout, _, sets) = try benchWorkout(fixture)
        let session = makeSession(fixture, workoutId: workout.id)

        // Completing a working set starts the rest via the adapter.
        try session.toggleDone(sets[0])
        XCTAssertEqual(session.restTimer?.endsAt, t0.addingTimeInterval(120))
        XCTAssertEqual(session.restNextLabel, "Set 2")
        XCTAssertEqual(fixture.controller.starts.count, 1)
        XCTAssertEqual(
            fixture.controller.starts.first?.exerciseName, "Bench Press")
        XCTAssertEqual(fixture.controller.starts.first?.nextSetLabel, "Set 2")
        XCTAssertEqual(fixture.controller.starts.first?.workoutID, workout.id)

        // Completing the next set replaces the rest (new trigger).
        try session.toggleDone(sets[1])
        XCTAssertEqual(fixture.controller.starts.count, 2)
        XCTAssertEqual(session.restNextLabel, "Set 3")

        // Undoing a NON-trigger set leaves the rest running.
        try session.toggleDone(sets[0])
        XCTAssertNotNil(session.restTimer)
        XCTAssertEqual(fixture.controller.finishes, 0)

        // Undoing the trigger set ends it.
        try session.toggleDone(sets[1])
        XCTAssertNil(session.restTimer)
        XCTAssertEqual(session.restNextLabel, "")
        XCTAssertEqual(fixture.controller.finishes, 1)
        XCTAssertNil(fixture.controller.currentTimer)
    }

    func testNonWorkingCompletionStartsNoRest() throws {
        let fixture = try makeFixture()
        let (workout, _, sets) = try benchWorkout(fixture)
        let session = makeSession(fixture, workoutId: workout.id)

        try session.setType(.warmup, on: sets[0])
        try session.toggleDone(sets[0])
        XCTAssertNil(session.restTimer, "Warm-ups never start a rest")
        XCTAssertTrue(fixture.controller.starts.isEmpty)

        // A working set starts a rest; changing its type afterwards
        // does not protect it: undoing it still ends the rest.
        try session.toggleDone(sets[1])
        XCTAssertNotNil(session.restTimer)
        try session.setType(.drop, on: sets[1])
        try session.toggleDone(sets[1])
        XCTAssertNil(session.restTimer)
    }

    func testZeroRestExerciseStartsNoRest() throws {
        let fixture = try makeFixture()
        let (workout, _, sets) = try benchWorkout(fixture, restSec: 0)
        let session = makeSession(fixture, workoutId: workout.id)

        try session.toggleDone(sets[0])
        XCTAssertNil(session.restTimer, "rest_sec 0 means no timer")
        XCTAssertTrue(fixture.controller.starts.isEmpty)
    }

    func testRestAdjustAndAlertHapticsFireOncePerCrossing() throws {
        let fixture = try makeFixture()
        let (workout, _, sets) = try benchWorkout(fixture, restSec: 90)
        let session = makeSession(fixture, workoutId: workout.id)
        try session.toggleDone(sets[0])

        // +15 s through the session reaches the adapter's timer.
        session.adjustRest(by: RestTimer.adjustStep)
        XCTAssertEqual(session.restTimer?.endsAt, t0.addingTimeInterval(105))
        XCTAssertEqual(
            fixture.controller.currentTimer?.endsAt,
            t0.addingTimeInterval(105))

        // 10 s warning fires once; repeats on later ticks do not.
        session.evaluateRestAlerts(at: t0.addingTimeInterval(95))
        session.evaluateRestAlerts(at: t0.addingTimeInterval(96))
        XCTAssertEqual(fixture.haptics.allAlerts, [.tenSecondsRemaining])

        // Completion fires once at zero.
        session.evaluateRestAlerts(at: t0.addingTimeInterval(105))
        session.evaluateRestAlerts(at: t0.addingTimeInterval(200))
        XCTAssertEqual(
            fixture.haptics.allAlerts, [.tenSecondsRemaining, .finished])

        // After Skip, adjusts and ticks are inert.
        session.endRest()
        session.adjustRest(by: RestTimer.adjustStep)
        session.evaluateRestAlerts(at: t0.addingTimeInterval(300))
        XCTAssertNil(session.restTimer)
        XCTAssertEqual(fixture.haptics.allAlerts.count, 2)
    }

    func testSessionNextSetLabelWrapsAround() throws {
        let fixture = try makeFixture()
        let (workout, slot, sets) = try benchWorkout(fixture)
        let session = makeSession(fixture, workoutId: workout.id)
        _ = slot

        // Complete sets 2 and 3 out of order (set 1 still pending,
        // nothing later incomplete): the wrap-around scan points
        // back at set 1.
        try fixture.logger.toggleDone(sets[1], in: fixture.context)
        try fixture.logger.toggleDone(sets[2], in: fixture.context)
        XCTAssertEqual(session.nextSetLabel(after: sets[2]), "Set 1")

        // Complete everything: finish.
        try fixture.logger.toggleDone(sets[0], in: fixture.context)
        XCTAssertEqual(session.nextSetLabel(after: sets[0]), "Finish workout")
        _ = workout
    }

    func testMutationsThrowBeforeConfigure() throws {
        let fixture = try makeFixture()
        let (workout, _, sets) = try benchWorkout(fixture)
        let session = makeSession(
            fixture, workoutId: workout.id, configure: false)
        XCTAssertThrowsError(try session.toggleDone(sets[0])) { error in
            XCTAssertEqual(
                error as? WorkoutSessionError, .notConfigured)
        }
        XCTAssertNil(session.restTimer)
    }

    // MARK: - Superset rendering and grouping

    func testRenderingUnitsAndRowsAndUngroup() throws {
        let fixture = try makeFixture()
        let workout = try fixture.logger.startEmptyWorkout(in: fixture.context)
        let bench = libraryExercise(fixture, 900, "Bench Press")
        let fly = libraryExercise(fixture, 901, "Fly")
        let row = libraryExercise(fixture, 902, "Row")
        try fixture.context.save()
        let session = makeSession(fixture, workoutId: workout.id)
        let first = try session.addExercise(bench, to: workout)
        let second = try session.addExercise(fly, to: workout)
        let third = try session.addExercise(row, to: workout)

        // Ungrouped: three single cards in order.
        var units = session.renderingUnits(in: workout)
        XCTAssertEqual(units.count, 3)

        try session.groupIntoSuperset(first, with: second)
        XCTAssertEqual(first.supersetGroup, second.supersetGroup)
        XCTAssertNil(third.supersetGroup)

        units = session.renderingUnits(in: workout)
        XCTAssertEqual(units.count, 2)
        guard case .superset(let members) = units[0] else {
            return XCTFail("First unit should be the superset")
        }
        XCTAssertEqual(members.map(\.id), [first.id, second.id])
        guard case .single(let lone) = units[1] else {
            return XCTFail("Second unit should be the lone exercise")
        }
        XCTAssertEqual(lone.id, third.id)

        // Interleaved rows: A1, B1, A2, B2, A3, B3 (3 seeded sets each).
        let rows = session.supersetRows(members: members, in: workout)
        let firstSets = (first.workoutSets ?? [])
            .sorted { $0.setIndex < $1.setIndex }.map(\.id)
        let secondSets = (second.workoutSets ?? [])
            .sorted { $0.setIndex < $1.setIndex }.map(\.id)
        XCTAssertEqual(
            rows.map { $0.set.id },
            [firstSets[0], secondSets[0], firstSets[1],
             secondSets[1], firstSets[2], secondSets[2]])

        // Ungrouping restores single cards.
        try session.ungroupSuperset(first)
        XCTAssertNil(first.supersetGroup)
        XCTAssertNil(second.supersetGroup)
        XCTAssertEqual(session.renderingUnits(in: workout).count, 3)
    }

    func testRenderingUnitsMergeInterleavedSyncedGroup() throws {
        // A synced workout may interleave another exercise between
        // superset members; the merged card still renders once, at
        // its first member (former logger-view rule).
        let fixture = try makeFixture()
        let workout = Workout(
            id: uuid(500), discipline: .lift, title: "Synced",
            status: .planned, startedAt: t0, clientUpdatedAt: t0)
        fixture.context.insert(workout)
        func slot(_ n: Int, _ exerciseId: UUID, _ order: Int,
                  _ group: String?) -> WorkoutExercise {
            let exercise = WorkoutExercise(
                id: uuid(n), workoutId: workout.id, exerciseId: exerciseId,
                orderIndex: order, supersetGroup: group,
                clientUpdatedAt: t0)
            exercise.workout = workout
            fixture.context.insert(exercise)
            return exercise
        }
        let first = slot(501, uuid(901), 0, "A")
        let middle = slot(502, uuid(902), 1, nil)
        let last = slot(503, uuid(903), 2, "A")
        workout.workoutExercises = [first, middle, last]
        try fixture.context.save()

        let session = makeSession(fixture, workoutId: workout.id)
        let units = session.renderingUnits(in: workout)
        XCTAssertEqual(units.count, 2)
        guard case .superset(let members) = units[0] else {
            return XCTFail("Interleaved group should merge at first member")
        }
        XCTAssertEqual(members.map(\.id), [first.id, last.id])
        guard case .single(let lone) = units[1] else {
            return XCTFail("Middle exercise should stay a single card")
        }
        XCTAssertEqual(lone.id, middle.id)
    }

    // MARK: - Notes draft flushing

    func testNotesDraftFlushesAndCloseFlushes() throws {
        let fixture = try makeFixture()
        let (workout, _, _) = try benchWorkout(fixture)
        let session = makeSession(fixture, workoutId: workout.id)

        // Untouched field: no draft, flush is a no-op.
        XCTAssertNil(session.notesDraft)
        XCTAssertEqual(session.notesDisplayText(for: workout), "")
        try session.flushNotes(on: workout)
        XCTAssertNil(workout.notes)

        // Typing records a draft; focus-loss flush trims + saves.
        session.updateNotesDraft("  felt strong, shoulder tight  ")
        XCTAssertEqual(
            session.notesDisplayText(for: workout),
            "  felt strong, shoulder tight  ")
        try session.flushNotes(on: workout)
        XCTAssertEqual(workout.notes, "felt strong, shoulder tight")
        XCTAssertNil(session.notesDraft)

        // Close flushes a pending draft and reports dismissable.
        session.updateNotesDraft("second note")
        XCTAssertTrue(session.close(workout))
        XCTAssertEqual(workout.notes, "second note")
        XCTAssertNil(session.notesDraft)

        // Close with no draft also dismisses.
        XCTAssertTrue(session.close(workout))
    }

    func testCloseWithoutContextKeepsDraftAndStays() throws {
        let fixture = try makeFixture()
        let (workout, _, _) = try benchWorkout(fixture)
        let session = makeSession(
            fixture, workoutId: workout.id, configure: false)
        session.updateNotesDraft("unsaved")

        XCTAssertFalse(session.close(workout))
        XCTAssertNotNil(session.errorMessage)
        XCTAssertEqual(session.notesDraft, "unsaved", "Draft survives failure")
        XCTAssertNil(workout.notes)
    }

    // MARK: - Finish (single-flight) and Health export

    func testFinishFlushesNotesExportsOnceAndIsSingleFlight() async throws {
        let fixture = try makeFixture()
        let (workout, _, sets) = try benchWorkout(fixture)
        let session = makeSession(fixture, workoutId: workout.id)
        fixture.clock.advance(1800)

        try session.toggleDone(sets[0])
        XCTAssertNotNil(session.restTimer)
        session.updateNotesDraft("  great session  ")

        let finished = try XCTUnwrap(session.finish(workout))
        XCTAssertEqual(finished.id, workout.id)
        XCTAssertEqual(session.finishedWorkoutId, workout.id)
        XCTAssertEqual(workout.status, .completed)
        XCTAssertEqual(workout.notes, "great session", "Finish flushes notes")
        XCTAssertNil(session.notesDraft)
        XCTAssertNil(session.restTimer, "Finish ends the rest")

        // Best-effort Health export landed exactly once.
        await session.healthExportTask?.value
        XCTAssertEqual(fixture.healthStore.savedWorkouts.count, 1)
        XCTAssertEqual(
            fixture.healthStore.savedWorkouts.first?.kind, .lift)
        XCTAssertEqual(
            fixture.healthStore.savedWorkouts.first?.toroWorkoutID,
            workout.id)

        // Second Finish: no-op — same endedAt, no second export.
        let endedAt = workout.endedAt
        XCTAssertNil(session.finish(workout))
        await session.healthExportTask?.value
        XCTAssertEqual(workout.endedAt, endedAt)
        XCTAssertEqual(fixture.healthStore.savedWorkouts.count, 1)
    }

    func testFinishWithoutHealthStoreOrWhenDisabledStillSucceeds() async throws {
        // Disabled toggle: export short-circuits before the store.
        let disabled = try makeFixture()
        let (workoutA, _, _) = try benchWorkout(disabled)
        let sessionA = makeSession(
            disabled, workoutId: workoutA.id, healthEnabled: false)
        disabled.clock.advance(3600)
        XCTAssertNotNil(sessionA.finish(workoutA))
        await sessionA.healthExportTask?.value
        XCTAssertTrue(disabled.healthStore.savedWorkouts.isEmpty)
        XCTAssertEqual(disabled.healthStore.recordedExistsChecks, 0)

        // No store at all (previews): finish still succeeds.
        let bare = try makeFixture()
        let (workoutB, _, _) = try benchWorkout(bare)
        let bareClock = bare.clock
        let sessionB = WorkoutSession(
            workoutId: workoutB.id, logger: bare.logger,
            now: { bareClock.now })
        sessionB.configure(modelContext: bare.context)
        bare.clock.advance(3600)
        XCTAssertNotNil(sessionB.finish(workoutB))
        XCTAssertNil(sessionB.healthExportTask)
        XCTAssertEqual(workoutB.status, .completed)
    }

    func testDiscardEndsRestAndSoftDeletes() throws {
        let fixture = try makeFixture()
        let (workout, _, sets) = try benchWorkout(fixture)
        let session = makeSession(fixture, workoutId: workout.id)
        try session.toggleDone(sets[0])
        XCTAssertNotNil(session.restTimer)

        XCTAssertTrue(session.discard(workout))
        XCTAssertNil(session.restTimer)
        XCTAssertEqual(fixture.controller.finishes, 1)
        XCTAssertNotNil(workout.deletedAt)
    }

    // MARK: - Derived data (previous / progression caching)

    private func insertCompletedHistory(
        _ fixture: Fixture, workoutN: Int, slotN: Int, setN: Int,
        weight: Double, reps: Int, ended: Date
    ) throws {
        let benchId = uuid(900)
        let workout = Workout(dto: WorkoutDTO(
            id: uuid(workoutN), discipline: .lift, title: "History",
            status: .completed, startedAt: ended.addingTimeInterval(-3600),
            endedAt: ended,
            workoutExercises: [WorkoutExerciseDTO(
                id: uuid(slotN), workoutId: uuid(workoutN),
                exerciseId: benchId, orderIndex: 0,
                targetRepMin: 6, targetRepMax: 8, targetRir: 2,
                workoutSets: [WorkoutSetDTO(
                    id: uuid(setN), workoutExerciseId: uuid(slotN),
                    setIndex: 0, setType: .working,
                    weightKg: weight, reps: reps, rir: 2,
                    completedAt: ended,
                    createdAt: ended, updatedAt: ended,
                    clientUpdatedAt: ended)],
                createdAt: ended, updatedAt: ended,
                clientUpdatedAt: ended)],
            createdAt: ended, updatedAt: ended, clientUpdatedAt: ended))
        fixture.context.insert(workout)
        for exercise in workout.workoutExercises ?? [] {
            fixture.context.insert(exercise)
            for set in exercise.workoutSets ?? [] {
                fixture.context.insert(set)
            }
        }
        try fixture.context.save()
    }

    private func allWorkouts(_ fixture: Fixture) -> [Workout] {
        (try? fixture.context.fetch(FetchDescriptor<Workout>())) ?? []
    }

    private func exercisesByID(_ fixture: Fixture) -> [UUID: Exercise] {
        let exercises = (try? fixture.context.fetch(
            FetchDescriptor<Exercise>())) ?? []
        return Dictionary(
            exercises.map { ($0.id, $0) },
            uniquingKeysWith: { first, _ in first })
    }

    func testPreviousAndSuggestionUseHistoryAndInvalidateOnChange() throws {
        let fixture = try makeFixture()
        try insertCompletedHistory(
            fixture, workoutN: 8000, slotN: 8001, setN: 8101,
            weight: 60, reps: 8, ended: t0.addingTimeInterval(-86_400))
        let (workout, slot, _) = try benchWorkout(fixture)
        let session = makeSession(fixture, workoutId: workout.id)

        let previous = session.previousSets(
            for: slot, allWorkouts: allWorkouts(fixture))
        XCTAssertEqual(previous, [
            PreviousSet(setIndex: 0, setType: .working, weightKg: 60, reps: 8, rir: 2),
        ])

        // 8 reps at the top of the 6–8 range progresses the load.
        let suggestion = session.progressionSuggestion(
            for: slot, allWorkouts: allWorkouts(fixture),
            exercisesByID: exercisesByID(fixture))
        XCTAssertTrue(suggestion.hasHistory)
        XCTAssertEqual(suggestion.weightKg, 62.5)
        XCTAssertEqual(
            session.targetSummary(
                for: slot, allWorkouts: allWorkouts(fixture),
                exercisesByID: exercisesByID(fixture)),
            WorkoutLogging.targetSummary(suggestion: suggestion))

        // A newer completed session invalidates the cached snapshot:
        // the same exercise now reads the latest history.
        try insertCompletedHistory(
            fixture, workoutN: 8002, slotN: 8003, setN: 8103,
            weight: 65, reps: 6, ended: t0.addingTimeInterval(-3_600))
        let refreshed = session.previousSets(
            for: slot, allWorkouts: allWorkouts(fixture))
        XCTAssertEqual(refreshed.first?.weightKg, 65)
        XCTAssertEqual(refreshed.first?.reps, 6)
    }
}
