import Foundation

// Local post-workout summary (#38): the offline mirror of the
// backend summary service (`backend/services/workouts/summary.go`,
// #32). The rules are identical so a workout finished in airplane
// mode renders the same numbers the server computes once the rows
// sync: countable sets are performed (completed, not warm-up, not
// deleted), volume is weight × reps, estimates use Epley's
// formula, muscle sets weight secondaries at 0.5, records compare
// against strictly earlier live history, and week sets sum the
// workout's ISO week. `WorkoutSummaryView` shows this immediately
// and swaps in the endpoint response when the server answers.

/// Personal-record metric names, matching the backend constants.
public enum SummaryPRMetric {
    public static let maxWeightKg = "max_weight_kg"
    public static let estimatedOneRMKg = "estimated_one_rm_kg"
    public static let totalVolumeKg = "total_volume_kg"
    public static let maxRepsAtWeight = "max_reps_at_weight"
}

/// Namespace for the local summary computation (issue #38).
public enum WorkoutSummaryCalculator {
    /// Accumulates one exercise's countable work, mirroring the
    /// backend `exerciseStats`: volume, best weight, best Epley
    /// estimate, most reps at each weight, and (for prior history)
    /// the best single-workout volume.
    private struct ExerciseStats {
        var countableSets = 0
        var volumeKg = 0.0
        var bestWeight: Double?
        var bestE1RM: Double?
        var repsAtWeight: [Double: Int] = [:]
        var bestSingleWorkoutVolume: Double?

        mutating func add(_ set: WorkoutSetDTO) {
            countableSets += 1
            volumeKg += setVolumeKg(set)
            guard let weight = set.weightKg else { return }
            if bestWeight == nil || weight > bestWeight! {
                bestWeight = weight
            }
            if let reps = set.reps {
                repsAtWeight[weight] = max(repsAtWeight[weight] ?? 0, reps)
                if weight > 0, reps > 0 {
                    let estimate = weight * (1 + Double(reps) / 30)
                    if bestE1RM == nil || estimate > bestE1RM! {
                        bestE1RM = estimate
                    }
                }
            }
        }
    }

    /// Computes the summary for `workoutId` from local rows. Nil
    /// when the workout is not in the store or is not a lift (the
    /// screen is lift-only; the server's endurance pass-through
    /// has no local counterpart). Only the fields the screen
    /// renders are populated; the endpoint DTO carries more.
    public static func localSummary(
        workoutId: UUID, workouts: [WorkoutDTO], exercises: [ExerciseDTO]
    ) -> WorkoutSummaryDTO? {
        guard let selfWorkout = workouts.first(where: { $0.id == workoutId }) else {
            return nil
        }
        let exercisesById = liveExercisesById(exercises)

        guard selfWorkout.discipline == .lift else { return nil }

        var statsByExercise: [UUID: ExerciseStats] = [:]
        var muscleSets: [String: Double] = [:]
        var totalVolume = 0.0

        for slot in selfWorkout.workoutExercises where slot.deletedAt == nil {
            guard let exercise = exercisesById[slot.exerciseId] else { continue }
            var stats = statsByExercise[slot.exerciseId] ?? ExerciseStats()
            let beforeCountable = stats.countableSets
            for set in slot.workoutSets where isCountable(set) {
                stats.add(set)
                totalVolume += setVolumeKg(set)
            }
            statsByExercise[slot.exerciseId] = stats
            let counted = stats.countableSets - beforeCountable
            guard counted > 0 else { continue }
            addWeightedSets(
                &muscleSets, primary: exercise.primaryMuscle,
                secondaries: secondaryMuscles(of: exercise), countableSets: counted)
        }

        var estimatedOneRm: [EstimatedOneRMDTO] = []
        for (exerciseId, stats) in statsByExercise {
            guard let best = stats.bestE1RM else { continue }
            estimatedOneRm.append(EstimatedOneRMDTO(
                exerciseId: exerciseId,
                exerciseName: exercisesById[exerciseId]?.name ?? "",
                estimated1rmKg: best))
        }
        estimatedOneRm.sort {
            ($0.exerciseName, $0.exerciseId.uuidString)
                < ($1.exerciseName, $1.exerciseId.uuidString)
        }

        let prior = priorStats(
            for: selfWorkout, exerciseIds: Set(statsByExercise.keys),
            workouts: workouts)
        let records = recordsBeaten(
            current: statsByExercise, exercisesById: exercisesById, prior: prior)

        let weekSets = weekMuscleSets(
            for: selfWorkout, workouts: workouts, exercisesById: exercisesById)

        return WorkoutSummaryDTO(
            workoutId: selfWorkout.id, discipline: selfWorkout.discipline,
            title: selfWorkout.title, startedAt: selfWorkout.startedAt,
            endedAt: selfWorkout.endedAt, durationSec: selfWorkout.durationSec,
            totalVolumeKg: totalVolume, muscleSets: muscleSets,
            personalRecords: records, estimatedOneRm: estimatedOneRm,
            weekMuscleSets: weekSets)
    }

    // MARK: - Set rules (backend countableSet / setVolumeKg)

    private static func isCountable(_ set: WorkoutSetDTO) -> Bool {
        set.deletedAt == nil && set.completedAt != nil && set.setType != .warmup
    }

    private static func setVolumeKg(_ set: WorkoutSetDTO) -> Double {
        guard let weight = set.weightKg, let reps = set.reps else { return 0 }
        return weight * Double(reps)
    }

    private static func secondaryMuscles(of exercise: ExerciseDTO) -> [String] {
        var seen = Set<String>()
        var out: [String] = []
        for raw in exercise.secondaryMuscles ?? [] {
            let muscle = raw.trimmingCharacters(in: .whitespaces)
            guard !muscle.isEmpty, muscle != exercise.primaryMuscle,
                  !seen.contains(muscle) else { continue }
            seen.insert(muscle)
            out.append(muscle)
        }
        return out
    }

    private static func addWeightedSets(
        _ acc: inout [String: Double], primary: String, secondaries: [String],
        countableSets: Int
    ) {
        guard countableSets > 0, !primary.isEmpty else { return }
        acc[primary, default: 0] += Double(countableSets)
        for muscle in secondaries {
            acc[muscle, default: 0] += 0.5 * Double(countableSets)
        }
    }

    private static func liveExercisesById(_ exercises: [ExerciseDTO]) -> [UUID: ExerciseDTO] {
        var out: [UUID: ExerciseDTO] = [:]
        for exercise in exercises where exercise.deletedAt == nil && out[exercise.id] == nil {
            out[exercise.id] = exercise
        }
        return out
    }

    // MARK: - Prior history and records

    /// When a workout was performed, for ordering history: start,
    /// then end, then scheduled day (midnight UTC), then creation.
    private static func workoutInstant(_ workout: WorkoutDTO) -> Date {
        workout.startedAt ?? workout.endedAt ?? workout.scheduledDate?.date
            ?? workout.createdAt
    }

    private static func priorStats(
        for selfWorkout: WorkoutDTO, exerciseIds: Set<UUID>, workouts: [WorkoutDTO]
    ) -> [UUID: ExerciseStats] {
        var out: [UUID: ExerciseStats] = [:]
        guard !exerciseIds.isEmpty else { return out }
        let selfInstant = workoutInstant(selfWorkout)
        var volumeByWorkoutExercise: [String: Double] = [:]

        for workout in workouts
        where workout.id != selfWorkout.id && workout.deletedAt == nil
            && workoutInstant(workout) < selfInstant {
            for slot in workout.workoutExercises
            where slot.deletedAt == nil && exerciseIds.contains(slot.exerciseId) {
                var stats = out[slot.exerciseId] ?? ExerciseStats()
                for set in slot.workoutSets where isCountable(set) {
                    stats.add(set)
                    let key = "\(workout.id.uuidString)|\(slot.exerciseId.uuidString)"
                    volumeByWorkoutExercise[key, default: 0] += setVolumeKg(set)
                }
                out[slot.exerciseId] = stats
            }
        }
        for (key, volume) in volumeByWorkoutExercise {
            guard let exercisePart = key.split(separator: "|").last,
                  let exerciseId = UUID(uuidString: String(exercisePart)),
                  var stats = out[exerciseId] else { continue }
            stats.bestSingleWorkoutVolume = max(
                stats.bestSingleWorkoutVolume ?? volume, volume)
            out[exerciseId] = stats
        }
        return out
    }

    private static func recordsBeaten(
        current: [UUID: ExerciseStats], exercisesById: [UUID: ExerciseDTO],
        prior: [UUID: ExerciseStats]
    ) -> [PersonalRecordDTO] {
        var records: [PersonalRecordDTO] = []
        for (exerciseId, stats) in current {
            let name = exercisesById[exerciseId]?.name ?? ""
            let history = prior[exerciseId]
            if let best = stats.bestWeight,
               history?.bestWeight.map({ best > $0 }) ?? true {
                records.append(PersonalRecordDTO(
                    exerciseId: exerciseId, exerciseName: name,
                    metric: SummaryPRMetric.maxWeightKg, value: best))
            }
            if let best = stats.bestE1RM,
               history?.bestE1RM.map({ best > $0 }) ?? true {
                records.append(PersonalRecordDTO(
                    exerciseId: exerciseId, exerciseName: name,
                    metric: SummaryPRMetric.estimatedOneRMKg, value: best))
            }
            if stats.volumeKg > 0,
               history?.bestSingleWorkoutVolume.map({ stats.volumeKg > $0 }) ?? true {
                records.append(PersonalRecordDTO(
                    exerciseId: exerciseId, exerciseName: name,
                    metric: SummaryPRMetric.totalVolumeKg, value: stats.volumeKg))
            }
            for weight in stats.repsAtWeight.keys.sorted() {
                let reps = stats.repsAtWeight[weight] ?? 0
                if reps > (history?.repsAtWeight[weight] ?? 0) {
                    records.append(PersonalRecordDTO(
                        exerciseId: exerciseId, exerciseName: name,
                        metric: SummaryPRMetric.maxRepsAtWeight,
                        value: Double(reps), weightKg: weight))
                }
            }
        }
        records.sort {
            ($0.exerciseName, $0.metric, $0.weightKg ?? 0, $0.exerciseId.uuidString)
                < ($1.exerciseName, $1.metric, $1.weightKg ?? 0, $1.exerciseId.uuidString)
        }
        return records
    }

    // MARK: - ISO-week muscle sets

    /// The calendar day placing a workout in its ISO week:
    /// scheduled day when planned, otherwise the day it started,
    /// ended, or was created, in that order (UTC days).
    private static func anchorDay(of workout: WorkoutDTO) -> CalendarDay {
        if let scheduled = workout.scheduledDate { return scheduled }
        if let startedAt = workout.startedAt { return CalendarDay(date: startedAt) }
        if let endedAt = workout.endedAt { return CalendarDay(date: endedAt) }
        return CalendarDay(date: workout.createdAt)
    }

    private static func isoWeekKey(of day: CalendarDay) -> (year: Int, week: Int) {
        var calendar = Calendar(identifier: .iso8601)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        let parts = calendar.dateComponents([.yearForWeekOfYear, .weekOfYear], from: day.date)
        return (parts.yearForWeekOfYear ?? day.year, parts.weekOfYear ?? 0)
    }

    private static func weekMuscleSets(
        for selfWorkout: WorkoutDTO, workouts: [WorkoutDTO],
        exercisesById: [UUID: ExerciseDTO]
    ) -> [String: Double] {
        var acc: [String: Double] = [:]
        let anchor = isoWeekKey(of: anchorDay(of: selfWorkout))
        var creditedSelf = false

        for workout in workouts
        where workout.discipline == .lift && workout.deletedAt == nil
            && isoWeekKey(of: anchorDay(of: workout)) == anchor {
            if workout.id == selfWorkout.id { creditedSelf = true }
            creditWorkout(workout, exercisesById: exercisesById, into: &acc)
        }
        if !creditedSelf {
            // A soft-deleted summarized workout is absent from the
            // live pass; its own slots still count (backend rule).
            creditWorkout(selfWorkout, exercisesById: exercisesById, into: &acc)
        }
        return acc
    }

    private static func creditWorkout(
        _ workout: WorkoutDTO, exercisesById: [UUID: ExerciseDTO],
        into acc: inout [String: Double]
    ) {
        for slot in workout.workoutExercises where slot.deletedAt == nil {
            guard let exercise = exercisesById[slot.exerciseId] else { continue }
            let counted = slot.workoutSets.filter(isCountable).count
            addWeightedSets(
                &acc, primary: exercise.primaryMuscle,
                secondaries: secondaryMuscles(of: exercise), countableSets: counted)
        }
    }
}
