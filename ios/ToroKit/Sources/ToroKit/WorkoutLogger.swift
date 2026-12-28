import Foundation
import Observation
import SwiftData

/// Mutable workout-logging operations for the active workout logger
/// (#33). Every operation commits through the atomic seam
/// (`AtomicCommit`): the mutation and its outbox snapshot land in
/// ONE save on the caller's `ModelContext`, rolled back together
/// on failure — so a full workout can be logged in airplane mode
/// and syncs later (ADR-0001), and killing the app mid-workout
/// resumes the same on-disk rows. The rules themselves live in
/// `WorkoutLogging`.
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

    /// Starts a planned workout (sets `startedAt` once) and
    /// commits it with its sync upsert in one save.
    public func startPlannedWorkout(
        _ workout: Workout, in context: ModelContext
    ) throws -> Workout {
        try commit(in: context) { _, stager in
            let stamp = nextStamp()
            workout.apply(dto: WorkoutLogging.startedWorkout(workout.dto, at: stamp))
            try stager.upsert(workout.dto)
            return workout
        }
    }

    /// Creates and starts an empty lift workout (`startedAt` = now,
    /// no exercises yet) for logging from scratch.
    public func startEmptyWorkout(
        title: String = "New Workout", in context: ModelContext
    ) throws -> Workout {
        try commit(in: context) { context, stager in
            let stamp = nextStamp()
            let workout = Workout(
                id: makeUUID(), discipline: .lift, title: title,
                scheduledDate: CalendarDay(date: stamp).date,
                status: .planned, startedAt: stamp,
                clientUpdatedAt: stamp
            )
            context.insert(workout)
            try stager.upsert(workout.dto)
            return workout
        }
    }

    // MARK: - Exercises

    /// Adds an exercise to a workout, seeding its sets from the last
    /// completed session (same count, type, weight, and reps per
    /// position; RIR and completion start empty). Without history it
    /// starts with three working sets.
    public func addExercise(
        _ exercise: Exercise, to workout: Workout, in context: ModelContext
    ) throws -> WorkoutExercise {
        try commit(in: context) { context, stager in
            let stamp = nextStamp()
            let workoutExercise = insertExerciseGraph(
                exercise, to: workout, in: context, stamp: stamp)
            try stager.upsert(workout.dto)
            return workoutExercise
        }
    }

    /// Creates a custom exercise locally (for workouts logged before
    /// the library has synced) and adds it to the workout. The
    /// exercise row, the workout graph, and both sync upserts
    /// commit in ONE save, so a failure leaves no orphan exercise
    /// queued without its workout (or vice versa).
    public func createCustomExercise(
        name: String, primaryMuscle: String, to workout: Workout,
        in context: ModelContext
    ) throws -> WorkoutExercise {
        try commit(in: context) { context, stager in
            let stamp = nextStamp()
            let exercise = Exercise(
                id: makeUUID(), name: name, primaryMuscle: primaryMuscle,
                isCustom: true, clientUpdatedAt: stamp
            )
            context.insert(exercise)
            let workoutExercise = insertExerciseGraph(
                exercise, to: workout, in: context, stamp: stamp)
            try stager.upsert(exercise.dto)
            try stager.upsert(workout.dto)
            return workoutExercise
        }
    }

    /// Inserts the workout-exercise row and its seeded sets and
    /// links them into `workout`, without saving. The caller
    /// stages the sync writes and commits one save.
    private func insertExerciseGraph(
        _ exercise: Exercise, to workout: Workout,
        in context: ModelContext, stamp: Date
    ) -> WorkoutExercise {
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
        return workoutExercise
    }

    /// Removes an exercise (and its sets) from the workout and
    /// reindexes the remaining exercises.
    public func removeExercise(
        _ workoutExercise: WorkoutExercise, in context: ModelContext
    ) throws {
        guard let workout = workoutExercise.workout else {
            try commit(in: context) { context, _ in
                context.delete(workoutExercise)
            }
            return
        }
        try commit(in: context) { context, stager in
            let stamp = nextStamp()
            let group = workoutExercise.supersetGroup
            workout.workoutExercises =
                (workout.workoutExercises ?? []).filter { $0 !== workoutExercise }
            // A superset of one is no superset: clear the label when
            // removing this exercise leaves a single live member (#34).
            if let group {
                let remaining = (workout.workoutExercises ?? [])
                    .filter { $0.supersetGroup == group && $0.deletedAt == nil }
                if remaining.count == 1 {
                    remaining.first?.supersetGroup = nil
                    remaining.first?.clientUpdatedAt = stamp
                }
            }
            for (index, exercise) in orderedExercises(of: workout).enumerated() {
                exercise.orderIndex = index
                exercise.clientUpdatedAt = stamp
            }
            context.delete(workoutExercise)
            workout.clientUpdatedAt = stamp
            try stager.upsert(workout.dto)
        }
    }

    // MARK: - Sets

    /// Appends a set (repeating the last set's type, seeded with the
    /// previous weight/reps at that position when known).
    public func addSet(
        to workoutExercise: WorkoutExercise, in context: ModelContext
    ) throws -> WorkoutSet {
        try commit(in: context) { context, stager in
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
            if let workout = workoutExercise.workout {
                try stager.upsert(workout.dto)
            }
            return set
        }
    }

    /// Removes a set and reindexes the remaining sets contiguously.
    public func removeSet(_ set: WorkoutSet, in context: ModelContext) throws {
        guard let workoutExercise = set.workoutExercise else {
            try commit(in: context) { context, _ in
                context.delete(set)
            }
            return
        }
        try commit(in: context) { context, stager in
            let stamp = nextStamp()
            workoutExercise.workoutSets =
                (workoutExercise.workoutSets ?? []).filter { $0 !== set }
            context.delete(set)
            for (index, remaining) in orderedSets(of: workoutExercise).enumerated() {
                remaining.setIndex = index
                remaining.clientUpdatedAt = stamp
            }
            touch(workoutExercise, at: stamp)
            if let workout = workoutExercise.workout {
                try stager.upsert(workout.dto)
            }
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

    // MARK: Typed set values. Blank clears the value; text that is not
    // a number, or equals the saved value, writes nothing.

    public func commitWeight(
        _ text: String, on set: WorkoutSet, in context: ModelContext
    ) throws {
        try commit(text, parse: WorkoutLogging.parseDecimal, current: set.weightKg) {
            try setWeight($0, on: set, in: context)
        }
    }

    public func commitReps(
        _ text: String, on set: WorkoutSet, in context: ModelContext
    ) throws {
        try commit(text, parse: { Int($0) }, current: set.reps) {
            try setReps($0, on: set, in: context)
        }
    }

    public func commitRIR(
        _ text: String, on set: WorkoutSet, in context: ModelContext
    ) throws {
        try commit(text, parse: WorkoutLogging.parseDecimal, current: set.rir) {
            try setRIR($0, on: set, in: context)
        }
    }

    private func commit<Value: Equatable>(
        _ text: String, parse: (String) -> Value?, current: Value?,
        write: (Value?) throws -> Void
    ) throws {
        let text = text.trimmingCharacters(in: .whitespaces)
        let value = parse(text)
        guard text.isEmpty || value != nil, value != current else { return }
        try write(value)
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

    // MARK: - Session notes (#34)

    /// Sets the per-session notes (`workouts.notes`): trimmed,
    /// empty becomes nil, then saves and queues the workout. A
    /// value equal to the current notes is a no-op. The note and
    /// its outbox entry commit in one save; on failure the
    /// context rolls back both, so no staged upsert survives to
    /// queue the rejected note later and retrying the same draft
    /// cannot hit the equality guard.
    public func setNotes(
        _ notes: String?, on workout: Workout, in context: ModelContext
    ) throws {
        let trimmed = notes?.trimmingCharacters(in: .whitespacesAndNewlines)
        let normalized = (trimmed?.isEmpty == true) ? nil : trimmed
        guard normalized != workout.notes else { return }
        try commit(in: context) { _, stager in
            workout.notes = normalized
            workout.clientUpdatedAt = nextStamp()
            try stager.upsert(workout.dto)
        }
    }

    // MARK: - Exercise swap, supersets (#34)

    /// Swaps a workout exercise for another library exercise,
    /// keeping its sets, order, and types: only the exercise
    /// changes. Weight/reps/RIR actuals clear, so values seeded
    /// or entered for the old exercise never pose as the
    /// replacement's. The caller filters/ranks candidates with
    /// `WorkoutLogging.swapCandidates`. Slots with a completed
    /// set refuse the swap: the completed sets would otherwise
    /// become history for the wrong exercise.
    public func swapExercise(
        _ workoutExercise: WorkoutExercise, to replacement: Exercise,
        in context: ModelContext
    ) throws {
        let hasCompletedSet = (workoutExercise.workoutSets ?? [])
            .contains { $0.deletedAt == nil && $0.completedAt != nil }
        guard replacement.deletedAt == nil, !hasCompletedSet,
              replacement.id != workoutExercise.exerciseId else { return }
        try commit(in: context) { _, stager in
            let stamp = nextStamp()
            workoutExercise.exerciseId = replacement.id
            for set in (workoutExercise.workoutSets ?? [])
                .filter({ $0.deletedAt == nil }) {
                set.weightKg = nil
                set.reps = nil
                set.rir = nil
                set.clientUpdatedAt = stamp
            }
            touch(workoutExercise, at: stamp)
            if let workout = workoutExercise.workout {
                try stager.upsert(workout.dto)
            }
        }
    }

    /// Groups two adjacent exercises into a new superset: both
    /// receive the same fresh `superset_group` label; either
    /// exercise's previous group keeps the label on its remaining
    /// members. Already sharing a group is a no-op.
    public func groupIntoSuperset(
        _ first: WorkoutExercise, with second: WorkoutExercise,
        in context: ModelContext
    ) throws {
        guard first.id != second.id, first.workoutId == second.workoutId,
              let workout = first.workout else { return }
        if let group = first.supersetGroup, group == second.supersetGroup {
            return
        }
        let ordered = orderedExercises(of: workout)
        guard let firstIndex = ordered.firstIndex(where: { $0 === first }),
              let secondIndex = ordered.firstIndex(where: { $0 === second }),
              abs(firstIndex - secondIndex) == 1 else { return }
        let previousGroups = Set(
            [first.supersetGroup, second.supersetGroup].compactMap { $0 })
        let label = WorkoutLogging.nextSupersetGroupLabel(
            in: ordered.map { $0.dto })
        try commit(in: context) { _, stager in
            let stamp = nextStamp()
            first.supersetGroup = label
            second.supersetGroup = label
            // Moving an exercise out of its old group can leave that
            // group with one member; clear the label instead of
            // syncing a superset of one (#34).
            for previousGroup in previousGroups where previousGroup != label {
                let remaining = ordered.filter {
                    $0.supersetGroup == previousGroup && $0.deletedAt == nil
                }
                if remaining.count < 2 {
                    for member in remaining {
                        member.supersetGroup = nil
                        member.clientUpdatedAt = stamp
                    }
                }
            }
            touch(first, at: stamp)
            touch(second, at: stamp)
            try stager.upsert(workout.dto)
        }
    }

    /// Removes every member of an exercise's superset group from
    /// the group (`superset_group` nil for all of them).
    public func ungroupSuperset(
        _ workoutExercise: WorkoutExercise, in context: ModelContext
    ) throws {
        guard let group = workoutExercise.supersetGroup,
              let workout = workoutExercise.workout else { return }
        try commit(in: context) { _, stager in
            let stamp = nextStamp()
            for member in (workout.workoutExercises ?? [])
                .filter({ $0.supersetGroup == group }) {
                member.supersetGroup = nil
                member.clientUpdatedAt = stamp
            }
            workout.clientUpdatedAt = stamp
            try stager.upsert(workout.dto)
        }
    }

    // MARK: - Finish / discard

    /// Finishes the workout: status `completed`, `endedAt` set, and
    /// `durationSec` derived from `startedAt`.
    public func finishWorkout(
        _ workout: Workout, in context: ModelContext
    ) throws -> Workout {
        try commit(in: context) { _, stager in
            let stamp = nextStamp()
            workout.apply(dto: WorkoutLogging.finishedWorkout(workout.dto, at: stamp))
            try stager.upsert(workout.dto)
            return workout
        }
    }

    /// Discards an active workout: soft-deletes the local row (the
    /// sync model keeps tombstones; hard deletes never cross the API)
    /// and queues the delete so the server row, if it ever synced,
    /// is removed too — row and queued delete commit together.
    public func discardWorkout(
        _ workout: Workout, in context: ModelContext
    ) throws {
        try commit(in: context) { _, stager in
            let stamp = nextStamp()
            workout.deletedAt = stamp
            workout.clientUpdatedAt = stamp
            stager.delete(
                WorkoutDTO.self, id: workout.id, clientUpdatedAt: stamp)
        }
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

    /// Commits one logger mutation and its staged writes in a
    /// single save on `context` (local-only when no engine is
    /// attached). Never triggers an immediate sync: loggers sync
    /// on foreground/connectivity like before.
    private func commit<Value>(
        in context: ModelContext,
        _ work: (ModelContext, inout OutboxStager) throws -> Value
    ) throws -> Value {
        try AtomicCommit.run(syncEngine: syncEngine, in: context, work)
    }

    private func persist(
        _ set: WorkoutSet, in context: ModelContext, stamp: Date? = nil
    ) throws {
        try commit(in: context) { _, stager in
            let stamp = stamp ?? nextStamp()
            set.clientUpdatedAt = stamp
            if let workoutExercise = set.workoutExercise {
                touch(workoutExercise, at: stamp)
            }
            if let workoutExercise = set.workoutExercise,
               let workout = workoutExercise.workout {
                try stager.upsert(workout.dto)
            }
        }
    }
}
