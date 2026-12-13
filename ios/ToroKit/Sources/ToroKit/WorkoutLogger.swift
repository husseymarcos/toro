import Foundation
import Observation
import SwiftData

/// Mutable workout-logging operations for the active workout logger
/// (#33). Every operation mutates the caller's `ModelContext`,
/// saves it, then snapshots the workout DTO into the sync outbox —
/// so a full workout can be logged in airplane mode and syncs later
/// (ADR-0001), and killing the app mid-workout resumes the same
/// on-disk rows. The rules themselves live in `WorkoutLogging`.
///
/// Views pass their own context (the SwiftUI `@Environment` one) so
/// `@Query` results stay the instances being mutated. The sync
/// engine is optional: previews attach none and only save locally.
@MainActor
@Observable
public final class WorkoutLogger {
    public private(set) var syncEngine: SyncEngine?

    private let now: @Sendable () -> Date
    private let makeUUID: @Sendable () -> UUID
    /// Last stamp handed out; guarantees strictly increasing
    /// `clientUpdatedAt` values even within one clock tick, which
    /// the last-write-wins merge requires.
    private var lastStamp: Date = .distantPast

    public init(
        syncEngine: SyncEngine? = nil,
        now: @escaping @Sendable () -> Date = { Date() },
        makeUUID: @escaping @Sendable () -> UUID = { UUID() }
    ) {
        self.syncEngine = syncEngine
        self.now = now
        self.makeUUID = makeUUID
    }

    /// Attaches the sync engine (views do this from the environment
    /// once they appear).
    public func attach(syncEngine: SyncEngine) {
        self.syncEngine = syncEngine
    }

    // MARK: - Queries

    /// The last completed sets for an exercise, for the previous
    /// column. Fetches the local store and applies the pure rule in
    /// `WorkoutLogging` (single-user store, so a full fetch is fine).
    public func previousSets(
        exerciseId: UUID, excludingWorkoutId: UUID? = nil,
        in context: ModelContext
    ) -> [PreviousSet] {
        let workouts = (try? context.fetch(FetchDescriptor<Workout>())) ?? []
        return WorkoutLogging.previousSets(
            exerciseId: exerciseId,
            excludingWorkoutId: excludingWorkoutId,
            workouts: workouts.map { $0.dto }
        )
    }

    /// The resumable active lift workout, if one was started and not
    /// finished (see `WorkoutLogging.isActive`).
    public static func activeLiftWorkout(in context: ModelContext) -> Workout? {
        let workouts = (try? context.fetch(FetchDescriptor<Workout>())) ?? []
        guard let active = WorkoutLogging.activeWorkout(
            in: workouts.filter { $0.deletedAt == nil }.map { $0.dto }
        ) else { return nil }
        return workouts.first { $0.id == active.id }
    }

    /// Model twin of `WorkoutLogging.isActive`.
    public static func isActive(_ workout: Workout) -> Bool {
        WorkoutLogging.isActive(workout.dto)
    }

    // MARK: - Start

    /// Starts a planned workout (sets `startedAt` once), saves, and
    /// queues the workout for sync.
    public func startPlannedWorkout(
        _ workout: Workout, in context: ModelContext
    ) throws -> Workout {
        let stamp = nextStamp()
        workout.apply(dto: WorkoutLogging.startedWorkout(workout.dto, at: stamp))
        try saveAndEnqueue(workout, in: context)
        return workout
    }

    /// Creates and starts an empty lift workout (`startedAt` = now,
    /// no exercises yet) for logging from scratch.
    public func startEmptyWorkout(
        title: String = "New Workout", in context: ModelContext
    ) throws -> Workout {
        let stamp = nextStamp()
        let workout = Workout(
            id: makeUUID(), discipline: .lift, title: title,
            scheduledDate: CalendarDay(date: stamp).date,
            status: .planned, startedAt: stamp,
            clientUpdatedAt: stamp
        )
        context.insert(workout)
        try saveAndEnqueue(workout, in: context)
        return workout
    }

    // MARK: - Exercises

    /// Adds an exercise to a workout, seeding its sets from the last
    /// completed session (same count, type, weight, and reps per
    /// position; RIR and completion start empty). Without history it
    /// starts with three working sets.
    public func addExercise(
        _ exercise: Exercise, to workout: Workout, in context: ModelContext
    ) throws -> WorkoutExercise {
        let stamp = nextStamp()
        let orderIndex = (workout.workoutExercises ?? [])
            .map(\.orderIndex).max().map { $0 + 1 } ?? 0
        let workoutExercise = WorkoutExercise(
            id: makeUUID(), workoutId: workout.id, exerciseId: exercise.id,
            orderIndex: orderIndex, clientUpdatedAt: stamp
        )
        let previous = previousSets(
            exerciseId: exercise.id, excludingWorkoutId: workout.id, in: context)
        let seeds: [(type: SetType, weightKg: Double?, reps: Int?)] =
            previous.isEmpty
                ? Array(
                    repeating: (type: SetType.working, weightKg: nil, reps: nil),
                    count: 3)
                : previous.map {
                    (type: $0.setType, weightKg: $0.weightKg, reps: $0.reps)
                }
        var sets: [WorkoutSet] = []
        for (index, seed) in seeds.enumerated() {
            let set = WorkoutSet(
                id: makeUUID(), workoutExerciseId: workoutExercise.id,
                setIndex: index, setType: seed.type,
                weightKg: seed.weightKg, reps: seed.reps,
                clientUpdatedAt: stamp
            )
            set.workoutExercise = workoutExercise
            context.insert(set)
            sets.append(set)
        }
        workoutExercise.workoutSets = sets
        workoutExercise.workout = workout
        context.insert(workoutExercise)
        workout.workoutExercises = (workout.workoutExercises ?? []) + [workoutExercise]
        workout.clientUpdatedAt = stamp
        try saveAndEnqueue(workout, in: context)
        return workoutExercise
    }

    /// Creates a custom exercise locally (for workouts logged before
    /// the library has synced), queues it, and adds it to the workout.
    public func createCustomExercise(
        name: String, primaryMuscle: String, to workout: Workout,
        in context: ModelContext
    ) throws -> WorkoutExercise {
        let stamp = nextStamp()
        let exercise = Exercise(
            id: makeUUID(), name: name, primaryMuscle: primaryMuscle,
            isCustom: true, clientUpdatedAt: stamp
        )
        context.insert(exercise)
        try context.save()
        try syncEngine?.enqueue(exercise.dto)
        return try addExercise(exercise, to: workout, in: context)
    }

    /// Removes an exercise (and its sets) from the workout and
    /// reindexes the remaining exercises.
    public func removeExercise(
        _ workoutExercise: WorkoutExercise, in context: ModelContext
    ) throws {
        guard let workout = workoutExercise.workout else {
            context.delete(workoutExercise)
            try context.save()
            return
        }
        let stamp = nextStamp()
        workout.workoutExercises =
            (workout.workoutExercises ?? []).filter { $0 !== workoutExercise }
        for (index, exercise) in orderedExercises(of: workout).enumerated() {
            exercise.orderIndex = index
            exercise.clientUpdatedAt = stamp
        }
        context.delete(workoutExercise)
        workout.clientUpdatedAt = stamp
        try saveAndEnqueue(workout, in: context)
    }

    // MARK: - Sets

    /// Appends a set (repeating the last set's type, seeded with the
    /// previous weight/reps at that position when known).
    public func addSet(
        to workoutExercise: WorkoutExercise, in context: ModelContext
    ) throws -> WorkoutSet {
        let stamp = nextStamp()
        let existing = orderedSets(of: workoutExercise)
        let setIndex = (existing.map(\.setIndex).max() ?? -1) + 1
        let previous = previousSets(
            exerciseId: workoutExercise.exerciseId,
            excludingWorkoutId: workoutExercise.workoutId, in: context
        ).first { $0.setIndex == setIndex }
        let set = WorkoutSet(
            id: makeUUID(), workoutExerciseId: workoutExercise.id,
            setIndex: setIndex,
            setType: existing.last?.setType ?? .working,
            weightKg: previous?.weightKg, reps: previous?.reps,
            clientUpdatedAt: stamp
        )
        set.workoutExercise = workoutExercise
        context.insert(set)
        workoutExercise.workoutSets = (workoutExercise.workoutSets ?? []) + [set]
        touch(workoutExercise, at: stamp)
        try context.save()
        if let workout = workoutExercise.workout {
            try saveAndEnqueue(workout, in: context)
        }
        return set
    }

    /// Removes a set and reindexes the remaining sets contiguously.
    public func removeSet(_ set: WorkoutSet, in context: ModelContext) throws {
        guard let workoutExercise = set.workoutExercise else {
            context.delete(set)
            try context.save()
            return
        }
        let stamp = nextStamp()
        workoutExercise.workoutSets =
            (workoutExercise.workoutSets ?? []).filter { $0 !== set }
        context.delete(set)
        for (index, remaining) in orderedSets(of: workoutExercise).enumerated() {
            remaining.setIndex = index
            remaining.clientUpdatedAt = stamp
        }
        touch(workoutExercise, at: stamp)
        try context.save()
        if let workout = workoutExercise.workout {
            try saveAndEnqueue(workout, in: context)
        }
    }

    public func setWeight(
        _ weightKg: Double?, on set: WorkoutSet, in context: ModelContext
    ) throws {
        set.weightKg = weightKg
        try persist(set, in: context)
    }

    public func setReps(
        _ reps: Int?, on set: WorkoutSet, in context: ModelContext
    ) throws {
        set.reps = reps
        try persist(set, in: context)
    }

    public func setRIR(
        _ rir: Double?, on set: WorkoutSet, in context: ModelContext
    ) throws {
        set.rir = rir
        try persist(set, in: context)
    }

    public func setType(
        _ type: SetType, on set: WorkoutSet, in context: ModelContext
    ) throws {
        set.setType = type
        try persist(set, in: context)
    }

    /// One-tap done toggle: stamps `completedAt` when marking done,
    /// clears it when unmarking.
    public func toggleDone(_ set: WorkoutSet, in context: ModelContext) throws {
        if set.completedAt == nil {
            // Completion time and freshness stamp are the same instant.
            let stamp = nextStamp()
            set.completedAt = stamp
            try persist(set, in: context, stamp: stamp)
        } else {
            set.completedAt = nil
            try persist(set, in: context)
        }
    }

    // MARK: - Finish / discard

    /// Finishes the workout: status `completed`, `endedAt` set, and
    /// `durationSec` derived from `startedAt`.
    public func finishWorkout(
        _ workout: Workout, in context: ModelContext
    ) throws -> Workout {
        let stamp = nextStamp()
        workout.apply(dto: WorkoutLogging.finishedWorkout(workout.dto, at: stamp))
        try saveAndEnqueue(workout, in: context)
        return workout
    }

    /// Discards an active workout: soft-deletes the local row (the
    /// sync model keeps tombstones; hard deletes never cross the API)
    /// and queues the delete so the server row, if it ever synced,
    /// is removed too.
    public func discardWorkout(
        _ workout: Workout, in context: ModelContext
    ) throws {
        let stamp = nextStamp()
        workout.deletedAt = stamp
        workout.clientUpdatedAt = stamp
        try context.save()
        try syncEngine?.enqueueDelete(
            WorkoutDTO.self, id: workout.id, clientUpdatedAt: stamp)
    }

    // MARK: - Internals

    private func nextStamp() -> Date {
        let stamp = max(now(), lastStamp.addingTimeInterval(0.001))
        lastStamp = stamp
        return stamp
    }

    private func orderedExercises(of workout: Workout) -> [WorkoutExercise] {
        (workout.workoutExercises ?? []).sorted { $0.orderIndex < $1.orderIndex }
    }

    private func orderedSets(of workoutExercise: WorkoutExercise) -> [WorkoutSet] {
        (workoutExercise.workoutSets ?? []).sorted { $0.setIndex < $1.setIndex }
    }

    /// Bumps `clientUpdatedAt` on the set's exercise and workout.
    private func touch(_ workoutExercise: WorkoutExercise, at stamp: Date) {
        workoutExercise.clientUpdatedAt = stamp
        workoutExercise.workout?.clientUpdatedAt = stamp
    }

    private func persist(
        _ set: WorkoutSet, in context: ModelContext, stamp: Date? = nil
    ) throws {
        let stamp = stamp ?? nextStamp()
        set.clientUpdatedAt = stamp
        if let workoutExercise = set.workoutExercise {
            touch(workoutExercise, at: stamp)
        }
        try context.save()
        if let workoutExercise = set.workoutExercise,
           let workout = workoutExercise.workout {
            try syncEngine?.enqueue(workout.dto)
        }
    }

    private func saveAndEnqueue(_ workout: Workout, in context: ModelContext) throws {
        try context.save()
        try syncEngine?.enqueue(workout.dto)
    }
}
