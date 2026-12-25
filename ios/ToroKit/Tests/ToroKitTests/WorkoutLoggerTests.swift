import Foundation
import SwiftData
import XCTest
import ToroKit

/// `#33` active workout logger: pure previous-performance and
/// transition rules in `WorkoutLogging`, plus the `WorkoutLogger`
/// mutation flow (offline queueing, kill-and-resume, reindexing)
/// against a fake sync engine.
@MainActor
final class WorkoutLoggerTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    // MARK: - Builders

    private func uuid(_ n: Int) -> UUID {
        UUID(uuidString: String(format: "00000000-0000-0000-0000-%012d", n))!
    }

    private func setDTO(
        _ n: Int, workoutExerciseId: UUID, index: Int,
        type: SetType = .working, weight: Double? = nil, reps: Int? = nil,
        rir: Double? = nil, completed: Bool = true, deleted: Bool = false,
        at time: Date
    ) -> WorkoutSetDTO {
        WorkoutSetDTO(
            id: uuid(n), workoutExerciseId: workoutExerciseId, setIndex: index,
            setType: type, weightKg: weight, reps: reps, rir: rir,
            completedAt: completed ? time : nil,
            createdAt: time, updatedAt: time,
            deletedAt: deleted ? time : nil, clientUpdatedAt: time
        )
    }

    private func exerciseDTO(
        _ n: Int, workoutId: UUID, exerciseId: UUID, order: Int = 0,
        sets: [WorkoutSetDTO], repMin: Int? = nil, repMax: Int? = nil,
        rir: Double? = nil, at time: Date
    ) -> WorkoutExerciseDTO {
        WorkoutExerciseDTO(
            id: uuid(n), workoutId: workoutId, exerciseId: exerciseId,
            orderIndex: order, targetRepMin: repMin, targetRepMax: repMax,
            targetRir: rir, workoutSets: sets,
            createdAt: time, updatedAt: time, clientUpdatedAt: time
        )
    }

    private func workoutDTO(
        _ n: Int, title: String = "Lift", discipline: Discipline = .lift,
        status: WorkoutStatus = .completed, started: Date? = nil,
        ended: Date? = nil, deleted: Bool = false,
        exercises: [WorkoutExerciseDTO] = [], at time: Date
    ) -> WorkoutDTO {
        WorkoutDTO(
            id: uuid(n), discipline: discipline, title: title, status: status,
            startedAt: started, endedAt: ended, workoutExercises: exercises,
            createdAt: time, updatedAt: time,
            deletedAt: deleted ? time : nil, clientUpdatedAt: time
        )
    }

    private func insertGraph(_ workout: Workout, into context: ModelContext) {
        context.insert(workout)
        for exercise in workout.workoutExercises ?? [] {
            context.insert(exercise)
            for set in exercise.workoutSets ?? [] {
                context.insert(set)
            }
        }
    }

    // MARK: - Previous performance (pure)

    func testPreviousSetsUsesLatestCompletedSessionOnly() {
        let exerciseId = uuid(900)
        let t1 = t0.addingTimeInterval(100)
        let t2 = t0.addingTimeInterval(200)

        let olderExercise = exerciseDTO(
            101, workoutId: uuid(1), exerciseId: exerciseId, sets: [
                setDTO(1001, workoutExerciseId: uuid(101), index: 0,
                       weight: 60, reps: 8, at: t1),
            ], at: t1)
        let older = workoutDTO(
            1, ended: t1,
            exercises: [olderExercise], at: t1)

        let newerExercise = exerciseDTO(
            102, workoutId: uuid(2), exerciseId: exerciseId, sets: [
                setDTO(1002, workoutExerciseId: uuid(102), index: 0,
                       weight: 62.5, reps: 6, at: t2),
                // Incomplete set: omitted, not backfilled from `older`.
                setDTO(1003, workoutExerciseId: uuid(102), index: 1,
                       weight: 62.5, reps: 6, completed: false, at: t2),
                // Soft-deleted set: omitted.
                setDTO(1004, workoutExerciseId: uuid(102), index: 2,
                       weight: 62.5, reps: 5, deleted: true, at: t2),
            ], at: t2)
        let newer = workoutDTO(
            2, ended: t2,
            exercises: [newerExercise], at: t2)

        // A planned workout with "done" sets and a completed run must
        // never become previous performance for a lift exercise.
        let plannedExercise = exerciseDTO(
            103, workoutId: uuid(3), exerciseId: exerciseId, sets: [
                setDTO(1005, workoutExerciseId: uuid(103), index: 0,
                       weight: 100, reps: 1, at: t2),
            ], at: t2)
        let planned = workoutDTO(
            3, status: .planned, started: t2,
            exercises: [plannedExercise], at: t2)
        let runExercise = exerciseDTO(
            104, workoutId: uuid(4), exerciseId: exerciseId, sets: [
                setDTO(1006, workoutExerciseId: uuid(104), index: 0,
                       weight: 999, reps: 99, at: t2),
            ], at: t2)
        let run = workoutDTO(
            4, discipline: .run, ended: t2,
            exercises: [runExercise], at: t2)

        let previous = WorkoutLogging.previousSets(
            exerciseId: exerciseId, workouts: [older, newer, planned, run])
        XCTAssertEqual(previous, [
            PreviousSet(setIndex: 0, setType: .working, weightKg: 62.5, reps: 6),
        ])
    }

    func testPreviousSetsExcludingWorkoutFallsBackToEarlierSession() {
        let exerciseId = uuid(900)
        let t1 = t0.addingTimeInterval(100)
        let t2 = t0.addingTimeInterval(200)
        let older = workoutDTO(
            1, ended: t1, exercises: [exerciseDTO(
                101, workoutId: uuid(1), exerciseId: exerciseId, sets: [
                    setDTO(1001, workoutExerciseId: uuid(101), index: 0,
                           weight: 60, reps: 8, at: t1),
                ], at: t1)], at: t1)
        let newer = workoutDTO(
            2, ended: t2, exercises: [exerciseDTO(
                102, workoutId: uuid(2), exerciseId: exerciseId, sets: [
                    setDTO(1002, workoutExerciseId: uuid(102), index: 0,
                           weight: 62.5, reps: 6, at: t2),
                ], at: t2)], at: t2)

        let previous = WorkoutLogging.previousSets(
            exerciseId: exerciseId, excludingWorkoutId: uuid(2),
            workouts: [older, newer])
        XCTAssertEqual(previous.map(\.weightKg), [60])
    }

    func testPreviousSetsEmptyWithoutCompletedHistory() {
        let planned = workoutDTO(
            1, status: .planned, started: t0,
            exercises: [exerciseDTO(
                101, workoutId: uuid(1), exerciseId: uuid(900), sets: [
                    setDTO(1001, workoutExerciseId: uuid(101), index: 0,
                           weight: 60, reps: 8, at: t0),
                ], at: t0)], at: t0)
        XCTAssertTrue(WorkoutLogging.previousSets(
            exerciseId: uuid(900), workouts: [planned]).isEmpty)
        XCTAssertTrue(WorkoutLogging.previousSets(
            exerciseId: uuid(901), workouts: [planned]).isEmpty)
    }

    // MARK: - Active detection and transitions (pure)

    func testActiveWorkoutPicksLatestStartedPlannedLift() {
        let notStarted = workoutDTO(1, status: .planned, at: t0)
        let startedAndEnded = workoutDTO(
            2, status: .planned, started: t0, ended: t0, at: t0)
        let completed = workoutDTO(
            3, status: .completed, started: t0, ended: t0, at: t0)
        let run = workoutDTO(
            4, discipline: .run, status: .planned, started: t0, at: t0)
        let deleted = workoutDTO(
            5, status: .planned, started: t0, deleted: true, at: t0)
        let older = workoutDTO(
            6, status: .planned, started: t0.addingTimeInterval(10), at: t0)
        let newer = workoutDTO(
            7, status: .planned, started: t0.addingTimeInterval(20), at: t0)

        let active = WorkoutLogging.activeWorkout(
            in: [notStarted, startedAndEnded, completed, run, deleted, older, newer])
        XCTAssertEqual(active?.id, uuid(7))
        XCTAssertNil(WorkoutLogging.activeWorkout(in: [notStarted, completed]))
    }

    func testStartAndFinishTransitions() {
        let planned = workoutDTO(1, status: .planned, at: t0)
        let started = WorkoutLogging.startedWorkout(planned, at: t0)
        XCTAssertEqual(started.startedAt, t0)
        XCTAssertEqual(started.status, .planned)

        // Starting again keeps the original start instant.
        let restarted = WorkoutLogging.startedWorkout(
            started, at: t0.addingTimeInterval(600))
        XCTAssertEqual(restarted.startedAt, t0)

        let finished = WorkoutLogging.finishedWorkout(
            started, at: t0.addingTimeInterval(2700))
        XCTAssertEqual(finished.status, .completed)
        XCTAssertEqual(finished.endedAt, t0.addingTimeInterval(2700))
        XCTAssertEqual(finished.durationSec, 2700)
    }

    // MARK: - Formatting (pure)

    func testDisplayFormatting() {
        XCTAssertEqual(WorkoutLogging.formatWeightKg(60), "60")
        XCTAssertEqual(WorkoutLogging.formatWeightKg(62.5), "62.5")
        XCTAssertEqual(WorkoutLogging.formatWeightKg(62.25), "62.25")
        XCTAssertEqual(WorkoutLogging.formatWeightKg(0.5), "0.5")
        XCTAssertEqual(WorkoutLogging.formatRIR(2), "2")
        XCTAssertEqual(WorkoutLogging.formatRIR(1.5), "1.5")

        XCTAssertEqual(
            WorkoutLogging.previousSummary(weightKg: 60, reps: 8), "60 × 8")
        XCTAssertEqual(
            WorkoutLogging.previousSummary(weightKg: 60, reps: nil), "60 kg")
        XCTAssertEqual(
            WorkoutLogging.previousSummary(weightKg: nil, reps: 8), "8 reps")
        XCTAssertEqual(
            WorkoutLogging.previousSummary(weightKg: nil, reps: nil), "—")
    }

    func testTargetSummary() {
        let ranged = exerciseDTO(
            101, workoutId: uuid(1), exerciseId: uuid(900), sets: [],
            repMin: 6, repMax: 8, rir: 2, at: t0)
        XCTAssertEqual(
            WorkoutLogging.targetSummary(exercise: ranged, previousWeightKg: 60),
            "60 kg · 6–8 reps · RIR 2")
        XCTAssertEqual(
            WorkoutLogging.targetSummary(exercise: ranged, previousWeightKg: nil),
            "6–8 reps · RIR 2")

        let openEnded = exerciseDTO(
            102, workoutId: uuid(1), exerciseId: uuid(900), sets: [],
            repMin: 8, at: t0)
        XCTAssertEqual(
            WorkoutLogging.targetSummary(exercise: openEnded, previousWeightKg: nil),
            "8+ reps")

        let untargeted = exerciseDTO(
            103, workoutId: uuid(1), exerciseId: uuid(900), sets: [], at: t0)
        XCTAssertEqual(
            WorkoutLogging.targetSummary(exercise: untargeted, previousWeightKg: nil),
            "—")
    }

    // MARK: - Logger flow: airplane mode, then sync

    func testFullWorkoutOfflineThenSyncs() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: false)
        let clock = FakeClock(t0)
        let engine = SyncEngine(
            container: container, api: api, connectivity: connectivity,
            now: { clock.now }, backoffBase: 1, backoffMax: 60,
            sleeper: { _ in })
        engine.start()
        defer { engine.stop() }
        let logger = WorkoutLogger(syncEngine: engine, now: { clock.now })

        // Library exercise + last completed session (2 sets).
        let exerciseId = uuid(900)
        let exercise = Exercise(
            id: exerciseId, name: "Bench Press", primaryMuscle: "Chest",
            isCustom: false, clientUpdatedAt: t0)
        context.insert(exercise)
        let previous = Workout(dto: workoutDTO(
            1, ended: t0.addingTimeInterval(-86_400), exercises: [exerciseDTO(
                101, workoutId: uuid(1), exerciseId: exerciseId, sets: [
                    setDTO(1001, workoutExerciseId: uuid(101), index: 0,
                           weight: 60, reps: 8, rir: 2, at: t0),
                    setDTO(1002, workoutExerciseId: uuid(101), index: 1,
                           weight: 60, reps: 7, at: t0),
                ], at: t0)], at: t0))
        insertGraph(previous, into: context)
        try context.save()

        // Log a whole workout with no signal.
        let workout = try logger.startEmptyWorkout(in: context)
        let workoutExercise = try logger.addExercise(
            exercise, to: workout, in: context)
        let seeded = (workoutExercise.workoutSets ?? [])
            .sorted { $0.setIndex < $1.setIndex }
        XCTAssertEqual(seeded.count, 2, "Sets seed from the last session")
        XCTAssertEqual(seeded.first?.weightKg, 60)
        XCTAssertEqual(seeded.first?.reps, 8)
        XCTAssertNil(seeded.first?.completedAt)

        let firstSet = try XCTUnwrap(seeded.first)
        try logger.setWeight(62.5, on: firstSet, in: context)
        try logger.setReps(6, on: firstSet, in: context)
        try logger.setRIR(1.5, on: firstSet, in: context)
        try logger.toggleDone(firstSet, in: context)
        XCTAssertNotNil(firstSet.completedAt)

        let secondSet = try XCTUnwrap(seeded.last)
        try logger.setType(.drop, on: secondSet, in: context)
        let added = try logger.addSet(to: workoutExercise, in: context)
        XCTAssertEqual(added.setIndex, 2)
        XCTAssertEqual(added.setType, .drop, "Add-set repeats the last type")

        await engine.syncNow()
        XCTAssertTrue(api.upserts.isEmpty, "Nothing may push in airplane mode")
        XCTAssertEqual(engine.pendingCount, 1, "One coalesced workout upsert waits")

        connectivity.setOnline(true)
        await engine.syncNow()
        XCTAssertEqual(api.upserts.map(\.path), ["workouts"])
        XCTAssertEqual(api.upserts.first?.id, workout.id)
        XCTAssertEqual(engine.pendingCount, 0)
        let synced = try XCTUnwrap(api.serverRow(WorkoutDTO.self, id: workout.id))
        XCTAssertEqual(synced.status, .planned)
        XCTAssertEqual(synced.workoutExercises.first?.workoutSets.count, 3)
        XCTAssertEqual(
            synced.workoutExercises.first?.workoutSets.first?.weightKg, 62.5)
        XCTAssertNotNil(synced.workoutExercises.first?.workoutSets.first?.completedAt)

        let finished = try logger.finishWorkout(workout, in: context)
        XCTAssertEqual(finished.status, .completed)
        XCTAssertNotNil(finished.endedAt)
        XCTAssertEqual(finished.durationSec, 0, "Fake clock never advances")

        await engine.syncNow()
        let completed = try XCTUnwrap(api.serverRow(WorkoutDTO.self, id: workout.id))
        XCTAssertEqual(completed.status, .completed)
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testStartPlannedWorkoutStampsStartedAtOnce() throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let clock = FakeClock(t0)
        let logger = WorkoutLogger(now: { clock.now })
        let planned = Workout(
            id: uuid(1), discipline: .lift, title: "Upper",
            status: .planned, clientUpdatedAt: t0)
        context.insert(planned)
        try context.save()

        _ = try logger.startPlannedWorkout(planned, in: context)
        XCTAssertEqual(planned.startedAt, t0)
        clock.advance(600)
        _ = try logger.startPlannedWorkout(planned, in: context)
        XCTAssertEqual(planned.startedAt, t0, "Resume must not restart the clock")
        XCTAssertTrue(WorkoutLogger.isActive(planned))
    }

    // MARK: - Kill mid-workout, resume after relaunch

    func testKillMidWorkoutResumesSameWorkout() throws {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("ToroLoggerTests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(
            at: directory, withIntermediateDirectories: true)
        defer {
            try? FileManager.default.removeItem(at: directory) // swiftlint:disable:this questionable_filemanager_api
        }
        let storeURL = directory.appendingPathComponent("store.sqlite")

        func fileContainer() throws -> ModelContainer {
            let configuration = ModelConfiguration(
                "Toro", schema: ToroSchema.schema, url: storeURL)
            return try ModelContainer(
                for: ToroSchema.schema, configurations: [configuration])
        }

        var workoutId = UUID()
        var setId = UUID()
        do {
            let containerA = try fileContainer()
            let contextA = ModelContext(containerA)
            let loggerA = WorkoutLogger()
            let workout = try loggerA.startEmptyWorkout(in: contextA)
            let workoutExercise = try loggerA.createCustomExercise(
                name: "Squat", primaryMuscle: "Legs",
                to: workout, in: contextA)
            let firstSet = try XCTUnwrap(
                (workoutExercise.workoutSets ?? []).min { $0.setIndex < $1.setIndex })
            try loggerA.setWeight(100, on: firstSet, in: contextA)
            try loggerA.setReps(5, on: firstSet, in: contextA)
            try loggerA.toggleDone(firstSet, in: contextA)
            workoutId = workout.id
            setId = firstSet.id
            // Context and container die here, as on app termination.
        }

        let containerB = try fileContainer()
        let contextB = ModelContext(containerB)
        let resumed = try XCTUnwrap(
            WorkoutLogger.activeLiftWorkout(in: contextB),
            "Relaunch must find the unfinished workout")
        XCTAssertEqual(resumed.id, workoutId)
        let resumedSet = try XCTUnwrap(
            resumed.workoutExercises?.first?.workoutSets?.first { $0.id == setId })
        XCTAssertEqual(resumedSet.weightKg, 100)
        XCTAssertEqual(resumedSet.reps, 5)
        XCTAssertNotNil(resumedSet.completedAt)
    }

    // MARK: - Form input

    func testTypedSetValuesCommitClearAndIgnoreInvalidText() throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let logger = WorkoutLogger()
        let workout = try logger.startEmptyWorkout(in: context)
        let exercise = try logger.createCustomExercise(
            name: "Row", primaryMuscle: "Back", to: workout, in: context)
        let set = try XCTUnwrap(exercise.workoutSets?.first)

        try logger.commitWeight(" 62,5 ", on: set, in: context)
        try logger.commitReps("8 ", on: set, in: context)
        try logger.commitRIR("1.5", on: set, in: context)
        XCTAssertEqual(set.weightKg, 62.5)
        XCTAssertEqual(set.reps, 8)
        XCTAssertEqual(set.rir, 1.5)

        let saved = set.clientUpdatedAt
        try logger.commitWeight("62.", on: set, in: context)
        XCTAssertEqual(set.weightKg, 62, "A trailing separator still parses")
        try logger.commitWeight("62.5", on: set, in: context)
        let stamp = set.clientUpdatedAt
        XCTAssertGreaterThan(stamp, saved)

        try logger.commitWeight("62,50", on: set, in: context)
        try logger.commitWeight("6x", on: set, in: context)
        try logger.commitReps("8.5", on: set, in: context)
        try logger.commitRIR("-", on: set, in: context)
        XCTAssertEqual(set.weightKg, 62.5)
        XCTAssertEqual(set.reps, 8)
        XCTAssertEqual(set.rir, 1.5)
        XCTAssertEqual(
            set.clientUpdatedAt, stamp, "Unchanged or invalid text writes nothing")

        try logger.commitWeight(" ", on: set, in: context)
        try logger.commitReps("", on: set, in: context)
        try logger.commitRIR("", on: set, in: context)
        XCTAssertNil(set.weightKg)
        XCTAssertNil(set.reps)
        XCTAssertNil(set.rir)
    }

    func testCustomExerciseFieldsTrimAndDefaultTheMuscle() throws {
        let typed = try XCTUnwrap(WorkoutLogging.customExerciseFields(
            name: " Bench Press\n", muscle: " Chest "))
        XCTAssertEqual(typed.name, "Bench Press")
        XCTAssertEqual(typed.primaryMuscle, "Chest")
        XCTAssertEqual(
            WorkoutLogging.customExerciseFields(name: "Row", muscle: " ")?.primaryMuscle,
            "General")
        XCTAssertNil(WorkoutLogging.customExerciseFields(name: " \n", muscle: "Back"))
    }

    // MARK: - Toggles, reindexing, discard

    func testToggleDoneTwiceAndRemoveSetReindexes() throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let logger = WorkoutLogger()
        let workout = try logger.startEmptyWorkout(in: context)
        let workoutExercise = try logger.createCustomExercise(
            name: "Row", primaryMuscle: "Back", to: workout, in: context)
        let sets = (workoutExercise.workoutSets ?? [])
            .sorted { $0.setIndex < $1.setIndex }
        XCTAssertEqual(sets.count, 3)

        try logger.toggleDone(sets[0], in: context)
        XCTAssertNotNil(sets[0].completedAt)
        try logger.toggleDone(sets[0], in: context)
        XCTAssertNil(sets[0].completedAt, "Second tap unmarks the set")

        try logger.removeSet(sets[1], in: context)
        let remaining = (workoutExercise.workoutSets ?? [])
            .sorted { $0.setIndex < $1.setIndex }
        XCTAssertEqual(remaining.map(\.id), [sets[0].id, sets[2].id])
        XCTAssertEqual(remaining.map(\.setIndex), [0, 1])
    }

    func testRemoveExerciseReindexesRemaining() throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let logger = WorkoutLogger()
        let workout = try logger.startEmptyWorkout(in: context)
        let first = try logger.createCustomExercise(
            name: "Bench Press", primaryMuscle: "Chest",
            to: workout, in: context)
        let second = try logger.createCustomExercise(
            name: "Row", primaryMuscle: "Back", to: workout, in: context)
        XCTAssertEqual([first.orderIndex, second.orderIndex], [0, 1])

        try logger.removeExercise(first, in: context)
        let remaining = workout.workoutExercises ?? []
        XCTAssertEqual(remaining.map(\.id), [second.id])
        XCTAssertEqual(remaining.first?.orderIndex, 0)
    }

    func testDiscardSoftDeletesLocallyAndQueuesDelete() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let api = FakeToroAPI()
        let clock = FakeClock(t0)
        let engine = SyncEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            now: { clock.now }, backoffBase: 1, backoffMax: 60,
            sleeper: { _ in })
        engine.start()
        defer { engine.stop() }
        let logger = WorkoutLogger(syncEngine: engine, now: { clock.now })

        let workout = try logger.startEmptyWorkout(in: context)
        await engine.syncNow()
        XCTAssertEqual(engine.pendingCount, 0)

        try logger.discardWorkout(workout, in: context)
        XCTAssertNotNil(workout.deletedAt)
        XCTAssertNil(WorkoutLogger.activeLiftWorkout(in: context))
        XCTAssertEqual(engine.pendingCount, 1)

        await engine.syncNow()
        XCTAssertEqual(api.deletes.map(\.id), [workout.id])
        XCTAssertEqual(engine.pendingCount, 0)
    }
}
