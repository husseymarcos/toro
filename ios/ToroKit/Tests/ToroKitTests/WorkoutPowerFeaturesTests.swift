import Foundation
import SwiftData
import XCTest
import ToroKit

/// `#34` logger power features: exercise swap filtered by the
/// active gym profile's equipment, superset grouping, per-session
/// notes, and gym-profile CRUD — pure rules plus the
/// `WorkoutLogger`/`GymProfileStore` flows against a fake sync
/// engine (offline queueing included).
@MainActor
final class WorkoutPowerFeaturesTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    // MARK: - Builders

    private func uuid(_ n: Int) -> UUID {
        UUID(uuidString: String(format: "00000000-0000-0000-0000-%012d", n))!
    }

    private func libraryExercise(
        _ n: Int, name: String, muscle: String,
        secondary: [String]? = nil, equipment: String? = nil,
        deleted: Bool = false, at time: Date
    ) -> ExerciseDTO {
        ExerciseDTO(
            id: uuid(n), name: name, primaryMuscle: muscle,
            secondaryMuscles: secondary, equipment: equipment,
            isCustom: false, createdAt: time, updatedAt: time,
            deletedAt: deleted ? time : nil, clientUpdatedAt: time)
    }

    private func profile(
        _ n: Int, equipment: [String], at time: Date
    ) -> GymProfileDTO {
        GymProfileDTO(
            id: uuid(n), name: "Profile \(n)", equipment: equipment,
            createdAt: time, updatedAt: time, clientUpdatedAt: time)
    }

    private func workoutExerciseDTO(
        _ n: Int, workoutId: UUID, order: Int, group: String? = nil,
        sets: Int = 0, at time: Date
    ) -> WorkoutExerciseDTO {
        WorkoutExerciseDTO(
            id: uuid(n), workoutId: workoutId, exerciseId: uuid(900 + n),
            orderIndex: order, supersetGroup: group,
            workoutSets: (0..<sets).map { index in
                WorkoutSetDTO(
                    id: uuid(1000 + n * 10 + index),
                    workoutExerciseId: uuid(n), setIndex: index,
                    setType: .working, createdAt: time, updatedAt: time,
                    clientUpdatedAt: time)
            },
            createdAt: time, updatedAt: time, clientUpdatedAt: time)
    }

    private func makeEngine(
        online: Bool
    ) throws -> (container: ModelContainer, api: FakeToroAPI,
                 connectivity: FakeConnectivity, clock: FakeClock,
                 engine: SyncEngine) {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: online)
        let clock = FakeClock(t0)
        let engine = SyncEngine(
            container: container, api: api, connectivity: connectivity,
            now: { clock.now }, backoffBase: 1, backoffMax: 60,
            sleeper: { _ in })
        engine.start()
        return (container, api, connectivity, clock, engine)
    }

    // MARK: - Swap candidates (pure)

    func testSwapCandidatesExcludeEquipmentNotInActiveProfile() {
        let target = libraryExercise(
            1, name: "Bench Press", muscle: "Chest",
            equipment: "barbell", at: t0)
        let library = [
            target,
            libraryExercise(
                2, name: "Incline Dumbbell Press", muscle: "Chest",
                equipment: "dumbbell", at: t0),
            libraryExercise(
                3, name: "Push-Up", muscle: "Chest",
                equipment: "bodyweight", at: t0),
            libraryExercise(
                4, name: "Archer Push-Up", muscle: "Chest", at: t0),
            libraryExercise(
                5, name: "Barbell Row", muscle: "Back",
                equipment: "barbell", at: t0),
            libraryExercise(
                6, name: "Kettlebell Press", muscle: "Shoulders",
                equipment: "kettlebell", at: t0),
            libraryExercise(
                7, name: "Close-Grip Bench", muscle: "Chest",
                equipment: "barbell", at: t0),
        ]
        // Profile spelling differs in case on purpose: matching is
        // case-insensitive, like the backend filter.
        let dumbbellOnly = profile(50, equipment: ["Dumbbell"], at: t0)
        let candidates = WorkoutLogging.swapCandidates(
            for: target, in: library, activeProfile: dumbbellOnly)
        XCTAssertEqual(
            candidates.map(\.name).sorted(),
            ["Archer Push-Up", "Incline Dumbbell Press", "Push-Up"],
            "Barbell and kettlebell work needs equipment the profile lacks")

        // Without an active profile nothing is filtered by
        // equipment (same-primary candidates all appear).
        let unfiltered = WorkoutLogging.swapCandidates(
            for: target, in: library, activeProfile: nil)
        XCTAssertEqual(
            unfiltered.map(\.name).sorted(),
            ["Archer Push-Up", "Close-Grip Bench",
             "Incline Dumbbell Press", "Push-Up"])
        XCTAssertTrue(WorkoutLogging.equipmentAvailable("barbell", in: nil))
        XCTAssertFalse(WorkoutLogging.equipmentAvailable(
            "barbell", in: profile(50, equipment: [], at: t0)))
        XCTAssertTrue(WorkoutLogging.equipmentAvailable(
            "BODYWEIGHT", in: profile(50, equipment: [], at: t0)))
    }

    func testSwapCandidatesOnlySamePrimaryMuscleRankedByEquipment() {
        let target = libraryExercise(
            1, name: "Bench Press", muscle: "Chest",
            equipment: "barbell", at: t0)
        let library = [
            target,
            libraryExercise(
                2, name: "Squat", muscle: "Legs", equipment: "barbell",
                at: t0),
            libraryExercise(
                3, name: "Triceps Pushdown", muscle: "Arms",
                secondary: ["Chest"], equipment: "cable", at: t0),
            libraryExercise(
                4, name: "Incline Press", muscle: "chest",
                equipment: "dumbbell", at: t0),
            libraryExercise(
                5, name: "Machine Fly", muscle: "Chest",
                equipment: "barbell", at: t0),
            libraryExercise(
                6, name: "Deadlift", muscle: "Back",
                equipment: "barbell", deleted: true, at: t0),
        ]
        let candidates = WorkoutLogging.swapCandidates(
            for: target, in: library, activeProfile: nil)
        // Only same-primary replacements are offered (secondary-
        // muscle and unrelated exercises are out, as are self and
        // tombstones); sharing the target's barbell ranks first.
        XCTAssertEqual(
            candidates.map(\.name), ["Machine Fly", "Incline Press"])
    }

    // MARK: - Superset rules (pure)

    func testNextSupersetGroupLabelSkipsUsedLabels() {
        let workoutId = uuid(1)
        XCTAssertEqual(
            WorkoutLogging.nextSupersetGroupLabel(in: []), "A")
        let exercises = [
            workoutExerciseDTO(1, workoutId: workoutId, order: 0,
                               group: "A", at: t0),
            workoutExerciseDTO(2, workoutId: workoutId, order: 1,
                               group: "C", at: t0),
            workoutExerciseDTO(3, workoutId: workoutId, order: 2, at: t0),
        ]
        XCTAssertEqual(
            WorkoutLogging.nextSupersetGroupLabel(in: exercises), "B")
        XCTAssertEqual(
            WorkoutLogging.supersetMembers(of: "A", in: exercises).map(\.id),
            [uuid(1)])
    }

    func testAlternatingOrderInterleavesSupersetSets() {
        let workoutId = uuid(1)
        let workout = WorkoutDTO(
            id: workoutId, discipline: .lift, title: "Lift",
            status: .planned, workoutExercises: [
                workoutExerciseDTO(1, workoutId: workoutId, order: 0,
                                   group: "A", sets: 2, at: t0),
                workoutExerciseDTO(2, workoutId: workoutId, order: 1,
                                   group: "A", sets: 3, at: t0),
                workoutExerciseDTO(3, workoutId: workoutId, order: 2,
                                   sets: 1, at: t0),
            ],
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
        XCTAssertEqual(
            WorkoutLogging.alternatingOrder(forGroup: "A", in: workout).map {
                $0.setId
            },
            [uuid(1010), uuid(1020), uuid(1011), uuid(1021), uuid(1022)])
    }

    func testAlternatingOrderKeepsDuplicateSetIndexSetsDistinct() {
        // Synced data may repeat a setIndex within one slot; each
        // set still interleaves under its own id (#34 follow-up).
        let workoutId = uuid(1)
        func set(_ n: Int, exercise slot: Int, index: Int) -> WorkoutSetDTO {
            WorkoutSetDTO(
                id: uuid(n), workoutExerciseId: uuid(slot),
                setIndex: index, setType: .working,
                createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
        }
        let first = WorkoutExerciseDTO(
            id: uuid(1), workoutId: workoutId, exerciseId: uuid(901),
            orderIndex: 0, supersetGroup: "A",
            workoutSets: [set(2001, exercise: 1, index: 0),
                          set(2002, exercise: 1, index: 0)],
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
        let second = WorkoutExerciseDTO(
            id: uuid(2), workoutId: workoutId, exerciseId: uuid(902),
            orderIndex: 1, supersetGroup: "A",
            workoutSets: [set(2003, exercise: 2, index: 0)],
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
        let workout = WorkoutDTO(
            id: workoutId, discipline: .lift, title: "Lift",
            status: .planned, workoutExercises: [first, second],
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
        XCTAssertEqual(
            WorkoutLogging.alternatingOrder(forGroup: "A", in: workout).map {
                $0.setId
            },
            [uuid(2001), uuid(2003), uuid(2002)])
    }

    // MARK: - Logger flow: supersets and notes sync

    func testSupersetGroupingPersistsAndSyncs() async throws {
        let (container, api, connectivity, clock, engine) =
            try makeEngine(online: false)
        defer { engine.stop() }
        let context = ModelContext(container)
        let logger = WorkoutLogger(
            syncEngine: engine, now: { clock.now })

        func libraryModel(_ n: Int, _ name: String) -> Exercise {
            let exercise = Exercise(
                id: uuid(n), name: name, primaryMuscle: "Chest",
                equipment: "dumbbell", isCustom: false,
                clientUpdatedAt: t0)
            context.insert(exercise)
            return exercise
        }
        let bench = libraryModel(900, "Bench Press")
        let fly = libraryModel(901, "Fly")
        let row = libraryModel(902, "Row")
        try context.save()

        let workout = try logger.startEmptyWorkout(in: context)
        let first = try logger.addExercise(bench, to: workout, in: context)
        let second = try logger.addExercise(fly, to: workout, in: context)
        let third = try logger.addExercise(row, to: workout, in: context)

        // Non-adjacent exercises cannot be grouped.
        try logger.groupIntoSuperset(first, with: third, in: context)
        XCTAssertNil(first.supersetGroup)
        XCTAssertNil(third.supersetGroup)

        try logger.groupIntoSuperset(first, with: second, in: context)
        XCTAssertNotNil(first.supersetGroup)
        XCTAssertEqual(first.supersetGroup, second.supersetGroup)
        XCTAssertNil(third.supersetGroup)

        connectivity.setOnline(true)
        await engine.syncNow()
        let synced = try XCTUnwrap(
            api.serverRow(WorkoutDTO.self, id: workout.id))
        let groups = synced.workoutExercises
            .sorted { $0.orderIndex < $1.orderIndex }
            .map(\.supersetGroup)
        XCTAssertEqual(groups.first, groups[1])
        XCTAssertNotNil(groups.first)
        XCTAssertNil(groups[2])

        // Regrouping the second exercise with the third leaves
        // the first alone in its old group, so the label clears
        // instead of syncing a superset of one.
        try logger.groupIntoSuperset(second, with: third, in: context)
        XCTAssertNil(first.supersetGroup)
        XCTAssertEqual(second.supersetGroup, third.supersetGroup)

        // Deleting a superset partner clears the survivor's label.
        try logger.removeExercise(third, in: context)
        XCTAssertNil(second.supersetGroup)

        try logger.ungroupSuperset(first, in: context)
        XCTAssertNil(first.supersetGroup)
        XCTAssertNil(second.supersetGroup)
        await engine.syncNow()
        let ungrouped = try XCTUnwrap(
            api.serverRow(WorkoutDTO.self, id: workout.id))
        XCTAssertTrue(ungrouped.workoutExercises
            .allSatisfy { $0.supersetGroup == nil })
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testNotesSyncToWorkoutNotes() async throws {
        let (container, api, _, clock, engine) = try makeEngine(online: true)
        defer { engine.stop() }
        let context = ModelContext(container)
        let logger = WorkoutLogger(
            syncEngine: engine, now: { clock.now })

        let workout = try logger.startEmptyWorkout(in: context)
        await engine.syncNow()

        try logger.setNotes("  felt strong, left shoulder tight  ",
                            on: workout, in: context)
        XCTAssertEqual(workout.notes, "felt strong, left shoulder tight")
        await engine.syncNow()
        XCTAssertEqual(
            api.serverRow(WorkoutDTO.self, id: workout.id)?.notes,
            "felt strong, left shoulder tight")

        // Re-setting the same notes is a no-op: no new stamp, so
        // a retry after a failed save cannot be swallowed by the
        // equality guard once the rollback restored the value.
        let stampAfterSave = workout.clientUpdatedAt
        try logger.setNotes("felt strong, left shoulder tight",
                            on: workout, in: context)
        XCTAssertEqual(workout.clientUpdatedAt, stampAfterSave)

        // Whitespace-only notes clear the field, and the clear
        // syncs (full-replace upserts send nil for omitted notes).
        try logger.setNotes("   ", on: workout, in: context)
        XCTAssertNil(workout.notes)
        await engine.syncNow()
        XCTAssertNil(api.serverRow(WorkoutDTO.self, id: workout.id)?.notes)
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testSwapExerciseChangesExerciseAndSyncs() async throws {
        let (container, api, _, clock, engine) = try makeEngine(online: true)
        defer { engine.stop() }
        let context = ModelContext(container)
        let logger = WorkoutLogger(
            syncEngine: engine, now: { clock.now })

        let bench = Exercise(
            id: uuid(900), name: "Bench Press", primaryMuscle: "Chest",
            equipment: "barbell", isCustom: false, clientUpdatedAt: t0)
        let incline = Exercise(
            id: uuid(901), name: "Incline Press", primaryMuscle: "Chest",
            equipment: "dumbbell", isCustom: false, clientUpdatedAt: t0)
        context.insert(bench)
        context.insert(incline)
        try context.save()

        let workout = try logger.startEmptyWorkout(in: context)
        let slot = try logger.addExercise(bench, to: workout, in: context)
        try logger.swapExercise(slot, to: incline, in: context)
        XCTAssertEqual(slot.exerciseId, incline.id)

        await engine.syncNow()
        let synced = try XCTUnwrap(
            api.serverRow(WorkoutDTO.self, id: workout.id))
        XCTAssertEqual(synced.workoutExercises.first?.exerciseId, incline.id)
        XCTAssertEqual(
            synced.workoutExercises.first?.workoutSets.count, 3,
            "Swap keeps the seeded sets; only the exercise changes")

        // Actuals entered for the old exercise clear on swap, so
        // they never pose as the replacement's numbers.
        let firstSet = try XCTUnwrap(
            (slot.workoutSets ?? []).min { $0.setIndex < $1.setIndex })
        try logger.setWeight(60, on: firstSet, in: context)
        try logger.setReps(8, on: firstSet, in: context)
        try logger.swapExercise(slot, to: bench, in: context)
        XCTAssertEqual(slot.exerciseId, bench.id)
        XCTAssertNil(firstSet.weightKg)
        XCTAssertNil(firstSet.reps)
        XCTAssertEqual(slot.workoutSets?.count, 3, "Set structure kept")

        // Once a set is completed the slot refuses to swap: the
        // logged sets must not become the replacement's history.
        try logger.toggleDone(firstSet, in: context)
        try logger.swapExercise(slot, to: incline, in: context)
        XCTAssertEqual(slot.exerciseId, bench.id)
    }

    // MARK: - Gym profile store

    func testGymProfileStoreNormalizeAndActiveResolution() throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let homeID = uuid(50)
        let home = try GymProfileStore.create(
            name: "  Home  ", equipment: [" Dumbbell ", "dumbbell", ""],
            in: context, now: t0, makeUUID: { homeID })
        XCTAssertEqual(home.name, "Home")
        XCTAssertEqual(home.equipment, ["dumbbell"])

        let goneID = uuid(51)
        let gone = try GymProfileStore.create(
            name: "Gone", equipment: [], in: context, now: t0,
            makeUUID: { goneID })
        try GymProfileStore.delete(gone, in: context, now: t0)
        let all = try context.fetch(FetchDescriptor<GymProfile>())
        XCTAssertEqual(
            GymProfileStore.liveProfiles(in: all).map(\.id), [uuid(50)])
        XCTAssertEqual(
            GymProfileStore.activeProfile(in: all, activeID: uuid(50))?.id,
            uuid(50))
        XCTAssertNil(
            GymProfileStore.activeProfile(in: all, activeID: uuid(51)))
        XCTAssertNil(
            GymProfileStore.activeProfile(in: all, activeID: nil))
        XCTAssertThrowsError(try GymProfileStore.create(
            name: "  ", equipment: [], in: context, now: t0)) { error in
            XCTAssertEqual(
                error as? GymProfileStoreError, .emptyName)
        }
    }

    func testGymProfileStoreCRUDSyncs() async throws {
        let (container, api, _, clock, engine) = try makeEngine(online: true)
        defer { engine.stop() }
        let context = ModelContext(container)

        let profileID = uuid(50)
        let created = try GymProfileStore.create(
            name: "Commercial", equipment: ["Barbell", "Cable"],
            in: context, now: clock.now, makeUUID: { profileID })
        try engine.enqueue(created.dto)
        await engine.syncNow()
        XCTAssertEqual(
            api.serverRow(GymProfileDTO.self, id: created.id)?.equipment,
            ["barbell", "cable"])

        clock.advance(60)
        try GymProfileStore.update(
            created, name: "Commercial Gym",
            equipment: ["barbell", "dumbbell"],
            in: context, now: clock.now)
        try engine.enqueue(created.dto)
        await engine.syncNow()
        let updated = try XCTUnwrap(
            api.serverRow(GymProfileDTO.self, id: created.id))
        XCTAssertEqual(updated.name, "Commercial Gym")
        XCTAssertEqual(updated.equipment, ["barbell", "dumbbell"])

        clock.advance(60)
        try GymProfileStore.delete(created, in: context, now: clock.now)
        try engine.enqueueDelete(
            GymProfileDTO.self, id: created.id,
            clientUpdatedAt: clock.now)
        await engine.syncNow()
        XCTAssertTrue(api.deletes.contains {
            $0.path == "gym-profiles" && $0.id == created.id
        })
        XCTAssertEqual(engine.pendingCount, 0)
    }
}
