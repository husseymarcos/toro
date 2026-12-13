import Foundation

// Pure logging rules for the active workout logger (#33): previous
// performance lookup, active-workout detection, start/finish
// transitions, and the display strings the set table renders. These
// functions operate on DTO values so they are unit-tested without a
// SwiftData store; `WorkoutLogger` applies the same rules to models.

/// One set from the last completed session of an exercise: the
/// "previous" column of the set table.
public struct PreviousSet: Equatable, Sendable {
    public var setIndex: Int
    public var setType: SetType
    public var weightKg: Double?
    public var reps: Int?
    public var rir: Double?

    public init(
        setIndex: Int, setType: SetType, weightKg: Double? = nil,
        reps: Int? = nil, rir: Double? = nil
    ) {
        self.setIndex = setIndex
        self.setType = setType
        self.weightKg = weightKg
        self.reps = reps
        self.rir = rir
    }
}

public extension SetType {
    /// Full picker label.
    var label: String {
        switch self {
        case .warmup: "Warm-up"
        case .working: "Working"
        case .drop: "Drop"
        case .partial: "Partial"
        }
    }

    /// Compact label for the per-set type menu button.
    var shortLabel: String {
        switch self {
        case .warmup: "Warm-up"
        case .working: "Work"
        case .drop: "Drop"
        case .partial: "Partial"
        }
    }
}

/// Namespace for the logger's pure rules (issue #33).
public enum WorkoutLogging {
    // MARK: - Previous performance

    /// The completed sets of the most recent completed lift workout
    /// containing `exerciseId`, oldest set first. The latest such
    /// workout defines the column: sets that session left incomplete
    /// (no `completedAt`) or soft-deleted are omitted, never backfilled
    /// from earlier sessions. `excludingWorkoutId` keeps the workout
    /// being logged from becoming its own history.
    public static func previousSets(
        exerciseId: UUID, excludingWorkoutId: UUID? = nil,
        workouts: [WorkoutDTO]
    ) -> [PreviousSet] {
        let sessions: [(workout: WorkoutDTO, exercise: WorkoutExerciseDTO)] =
            workouts.compactMap { workout in
                guard workout.discipline == .lift,
                      workout.status == .completed,
                      workout.deletedAt == nil,
                      workout.id != excludingWorkoutId,
                      let exercise = workout.workoutExercises.first(where: {
                          $0.exerciseId == exerciseId && $0.deletedAt == nil
                      })
                else { return nil }
                return (workout, exercise)
            }
        guard let latest = sessions.max(by: { lhs, rhs in
            (recency(of: lhs.workout), lhs.workout.createdAt)
                < (recency(of: rhs.workout), rhs.workout.createdAt)
        }) else { return [] }
        return latest.exercise.workoutSets
            .filter { $0.deletedAt == nil && $0.completedAt != nil }
            .sorted { $0.setIndex < $1.setIndex }
            .map {
                PreviousSet(
                    setIndex: $0.setIndex, setType: $0.setType,
                    weightKg: $0.weightKg, reps: $0.reps, rir: $0.rir
                )
            }
    }

    private static func recency(of workout: WorkoutDTO) -> Date {
        workout.endedAt ?? workout.startedAt
            ?? workout.scheduledDate?.date ?? workout.createdAt
    }

    // MARK: - Active workout

    /// A lift workout that has been started but not finished. The
    /// contract has no in-progress status, so "active" is a planned
    /// lift with `startedAt` set and no `endedAt`; finishing moves it
    /// to `completed`. This shape is what makes kill-and-resume work:
    /// reopening the app finds this row and shows the same workout.
    public static func isActive(_ workout: WorkoutDTO) -> Bool {
        workout.discipline == .lift
            && workout.status == .planned
            && workout.deletedAt == nil
            && workout.startedAt != nil
            && workout.endedAt == nil
    }

    /// The most recently started active workout, if any.
    public static func activeWorkout(in workouts: [WorkoutDTO]) -> WorkoutDTO? {
        workouts.filter(isActive).max {
            ($0.startedAt ?? .distantPast) < ($1.startedAt ?? .distantPast)
        }
    }

    // MARK: - Start / finish transitions

    /// Marks a workout started at `date` (idempotent: an already
    /// started workout keeps its original `startedAt`).
    public static func startedWorkout(_ workout: WorkoutDTO, at date: Date) -> WorkoutDTO {
        var copy = workout
        if copy.startedAt == nil {
            copy.startedAt = date
        }
        copy.clientUpdatedAt = date
        return copy
    }

    /// Marks a workout completed at `date`, deriving `durationSec`
    /// from `startedAt` when both are known.
    public static func finishedWorkout(_ workout: WorkoutDTO, at date: Date) -> WorkoutDTO {
        var copy = workout
        copy.status = .completed
        copy.endedAt = date
        if let startedAt = copy.startedAt {
            copy.durationSec = max(
                0, Int(date.timeIntervalSince(startedAt).rounded(.down)))
        }
        copy.clientUpdatedAt = date
        return copy
    }

    // MARK: - Display formatting

    /// `60` for whole kilograms, `62.5` otherwise (never `62.50`).
    public static func formatWeightKg(_ weight: Double) -> String {
        formatNumber(weight)
    }

    /// `2` for whole RIR values, `1.5` otherwise.
    public static func formatRIR(_ rir: Double) -> String {
        formatNumber(rir)
    }

    private static func formatNumber(_ value: Double) -> String {
        var text = String(format: "%.2f", value)
        while text.hasSuffix("0") { text.removeLast() }
        if text.hasSuffix(".") { text.removeLast() }
        return text
    }

    /// Previous column cell: `60 × 8` when both are known, a single
    /// `60 kg` / `8 reps` when only one is, and — when neither is.
    public static func previousSummary(weightKg: Double?, reps: Int?) -> String {
        switch (weightKg, reps) {
        case let (.some(weight), .some(reps)):
            "\(formatWeightKg(weight)) × \(reps)"
        case let (.some(weight), nil):
            "\(formatWeightKg(weight)) kg"
        case let (nil, .some(reps)):
            "\(reps) reps"
        case (nil, nil):
            "—"
        }
    }

    /// Target column cell for one exercise. The schema has no target
    /// weight field, so the suggested load is the previous weight at
    /// the same position; the planned reps range and RIR come from
    /// the exercise's targets.
    public static func targetSummary(
        exercise: WorkoutExerciseDTO, previousWeightKg: Double?
    ) -> String {
        var parts: [String] = []
        if let previousWeightKg {
            parts.append("\(formatWeightKg(previousWeightKg)) kg")
        }
        switch (exercise.targetRepMin, exercise.targetRepMax) {
        case let (.some(min), .some(max)):
            parts.append(min == max ? "\(min) reps" : "\(min)–\(max) reps")
        case let (.some(min), nil):
            parts.append("\(min)+ reps")
        case let (nil, .some(max)):
            parts.append("≤\(max) reps")
        case (nil, nil):
            break
        }
        if let targetRir = exercise.targetRir {
            parts.append("RIR \(formatRIR(targetRir))")
        }
        return parts.isEmpty ? "—" : parts.joined(separator: " · ")
    }
}
