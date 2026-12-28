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
        guard let latest = latestSession(
            exerciseId: exerciseId, excludingWorkoutId: excludingWorkoutId,
            workouts: workouts)
        else { return [] }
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

    /// The most recent completed lift session containing
    /// `exerciseId` (same selection as `previousSets`): the
    /// workout and its first live slot for the exercise.
    private static func latestSession(
        exerciseId: UUID, excludingWorkoutId: UUID?,
        workouts: [WorkoutDTO]
    ) -> (workout: WorkoutDTO, exercise: WorkoutExerciseDTO)? {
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
        return sessions.max(by: { lhs, rhs in
            (recency(of: lhs.workout), lhs.workout.createdAt)
                < (recency(of: rhs.workout), rhs.workout.createdAt)
        })
    }

    // MARK: - Progression targets (offline)

    /// Next-session targets for the logger, computed purely from
    /// cached DTOs — no network (#37). Session selection mirrors
    /// the backend store: the newest session (any status) with
    /// at least one usable working set, combining every slot for
    /// the exercise in that session; its slots also supply the
    /// prescription (first logged value per target, in slot
    /// order). With no performed session, the slot being logged
    /// supplies the prescription. The library `equipment`
    /// selects the load increment.
    public static func progressionSuggestion(
        exerciseId: UUID, excludingWorkoutId: UUID? = nil,
        currentExercise: WorkoutExerciseDTO, equipment: String?,
        workouts: [WorkoutDTO]
    ) -> Progression.Suggestion {
        let sessions = progressionSessions(
            exerciseId: exerciseId, excludingWorkoutId: excludingWorkoutId,
            workouts: workouts)
        let performed = sessions.first { session in
            // Backend eligibility: a working set with logged reps
            // counts, whether or not `completedAt` was stamped.
            session.slots.flatMap(\.workoutSets).contains {
                $0.setType == .working && $0.reps != nil
                    && $0.deletedAt == nil
            }
        }
        let prescription: Progression.Prescription
        let history: [Progression.HistorySet]
        if let performed {
            prescription = groupPrescription(
                slots: performed.slots, equipment: equipment ?? "")
            history = performed.slots.flatMap { slot in
                slot.workoutSets
                    .filter { $0.deletedAt == nil }
                    .sorted { $0.setIndex < $1.setIndex }
                    .map {
                        Progression.HistorySet(
                            setType: $0.setType.rawValue, weightKg: $0.weightKg,
                            reps: $0.reps, rir: $0.rir)
                    }
            }
        } else {
            prescription = Progression.Prescription(
                repMin: currentExercise.targetRepMin ?? 0,
                repMax: currentExercise.targetRepMax ?? 0,
                targetRIR: currentExercise.targetRir,
                equipment: equipment ?? "")
            history = []
        }
        return Progression.suggest(history: history, prescription: prescription)
    }

    /// Lift sessions (any status, like the backend store)
    /// containing `exerciseId`, newest first in the backend's
    /// session order, each with every live slot for the
    /// exercise in slot order (order index, then slot id).
    /// The workout being logged is excluded by the caller.
    private static func progressionSessions(
        exerciseId: UUID, excludingWorkoutId: UUID?,
        workouts: [WorkoutDTO]
    ) -> [(workout: WorkoutDTO, slots: [WorkoutExerciseDTO])] {
        workouts.compactMap { workout in
            guard workout.discipline == .lift,
                  workout.deletedAt == nil,
                  workout.id != excludingWorkoutId
            else { return nil }
            let slots = workout.workoutExercises
                .filter { $0.exerciseId == exerciseId && $0.deletedAt == nil }
                .sorted {
                    ($0.orderIndex, $0.id.uuidString)
                        < ($1.orderIndex, $1.id.uuidString)
                }
            guard !slots.isEmpty else { return nil }
            return (workout, slots)
        }
        .sorted { newestSessionFirst($0.workout, $1.workout) }
    }

    /// Backend session order, newest first: actual performance
    /// time (`startedAt`, else `endedAt`), then scheduled date,
    /// then server update time, then id — a missing time sorts
    /// after any present one at the same level.
    private static func newestSessionFirst(
        _ lhs: WorkoutDTO, _ rhs: WorkoutDTO
    ) -> Bool {
        if let order = compareTimesDesc(
            lhs.startedAt ?? lhs.endedAt, rhs.startedAt ?? rhs.endedAt),
            order != 0 {
            return order < 0
        }
        if let order = compareTimesDesc(
            lhs.scheduledDate?.date, rhs.scheduledDate?.date), order != 0 {
            return order < 0
        }
        if lhs.updatedAt != rhs.updatedAt {
            return lhs.updatedAt > rhs.updatedAt
        }
        return lhs.id.uuidString < rhs.id.uuidString
    }

    /// −1 when `lhs` ranks first (newer), +1 when `rhs` does,
    /// nil for a tie at this level.
    private static func compareTimesDesc(_ lhs: Date?, _ rhs: Date?) -> Int? {
        switch (lhs, rhs) {
        case (.none, .none):
            return nil
        case (.none, .some):
            return 1
        case (.some, .none):
            return -1
        case let (.some(a), .some(b)):
            return a == b ? nil : (a > b ? -1 : 1)
        }
    }

    /// First logged value per target across the session's slots,
    /// in slot order (mirrors the backend group prescription).
    private static func groupPrescription(
        slots: [WorkoutExerciseDTO], equipment: String
    ) -> Progression.Prescription {
        var repMin = 0
        var repMax = 0
        var targetRIR: Double?
        for slot in slots {
            if repMin == 0, let value = slot.targetRepMin { repMin = value }
            if repMax == 0, let value = slot.targetRepMax { repMax = value }
            if targetRIR == nil, let value = slot.targetRir { targetRIR = value }
        }
        return Progression.Prescription(
            repMin: repMin, repMax: repMax, targetRIR: targetRIR,
            equipment: equipment)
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

    // MARK: - Form input

    /// A typed weight or RIR; accepts a decimal comma. Nil when the
    /// text is not a number.
    public static func parseDecimal(_ text: String) -> Double? {
        Double(text.trimmingCharacters(in: .whitespaces)
            .replacingOccurrences(of: ",", with: "."))
    }

    /// The custom-exercise form's values, trimmed, with a default
    /// muscle. Nil while the name is blank.
    public static func customExerciseFields(
        name: String, muscle: String
    ) -> (name: String, primaryMuscle: String)? {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        let muscle = muscle.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty else { return nil }
        return (name, muscle.isEmpty ? "General" : muscle)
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

    /// Target column cell from a progression suggestion:
    /// suggested load (when any), the suggested rep aim (a single
    /// number, or the full range with no history), and target RIR.
    public static func targetSummary(suggestion: Progression.Suggestion) -> String {
        var parts: [String] = []
        if let weightKg = suggestion.weightKg {
            parts.append("\(formatWeightKg(weightKg)) kg")
        }
        parts.append(
            suggestion.repMin == suggestion.repMax
                ? "\(suggestion.repMin) reps"
                : "\(suggestion.repMin)–\(suggestion.repMax) reps")
        parts.append("RIR \(formatRIR(suggestion.targetRIR))")
        return parts.joined(separator: " · ")
    }

    // MARK: - Exercise swap by gym profile (#34)

    /// Normalized equipment token for comparison: trimmed and
    /// lowercased, mirroring the backend filter's case-insensitive
    /// match (`services/exercises.equipmentAvailable`).
    private static func equipmentToken(_ equipment: String) -> String {
        equipment.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    }

    /// Whether an exercise can be performed with `profile`'s
    /// equipment. Nil or bodyweight equipment needs nothing and is
    /// available in every profile; any other equipment must be
    /// listed in the profile. A nil profile imposes no filter.
    public static func equipmentAvailable(
        _ equipment: String?, in profile: GymProfileDTO?
    ) -> Bool {
        guard let profile else { return true }
        guard let equipment else { return true }
        let token = equipmentToken(equipment)
        if token.isEmpty || token == "bodyweight" { return true }
        return (profile.equipment ?? []).contains {
            equipmentToken($0) == token
        }
    }

    /// Swap suggestions for `target`: live library exercises other
    /// than the target itself that target the same primary muscle
    /// (case-insensitive) and whose equipment the active profile
    /// has, ranked exercises sharing the target's equipment first,
    /// then name order.
    public static func swapCandidates(
        for target: ExerciseDTO, in library: [ExerciseDTO],
        activeProfile: GymProfileDTO?
    ) -> [ExerciseDTO] {
        func sameEquipmentRank(of candidate: ExerciseDTO) -> Int {
            let targetToken = target.equipment.map(equipmentToken)
            let candidateToken = candidate.equipment.map(equipmentToken)
            return targetToken == candidateToken ? 0 : 1
        }
        let muscle = target.primaryMuscle.lowercased()
        return library
            .filter {
                $0.id != target.id && $0.deletedAt == nil
                    && $0.primaryMuscle.lowercased() == muscle
                    && equipmentAvailable($0.equipment, in: activeProfile)
            }
            .sorted {
                (sameEquipmentRank(of: $0), $0.name.lowercased(),
                 $0.id.uuidString)
                    < (sameEquipmentRank(of: $1), $1.name.lowercased(),
                       $1.id.uuidString)
            }
    }

    // MARK: - Supersets (#34)

    /// The first unused superset label (`A`, `B`, …, `Z`, `AA`, …)
    /// among `exercises`, so a new group never collides with one a
    /// synced workout already carries.
    public static func nextSupersetGroupLabel(
        in exercises: [WorkoutExerciseDTO]
    ) -> String {
        let used = Set(exercises.compactMap(\.supersetGroup))
        var index = 0
        while true {
            let label = supersetLabel(at: index)
            if !used.contains(label) { return label }
            index += 1
        }
    }

    private static func supersetLabel(at index: Int) -> String {
        let alphabet = Array("ABCDEFGHIJKLMNOPQRSTUVWXYZ")
        var remaining = index
        var letters: [Character] = []
        repeat {
            letters.append(alphabet[remaining % 26])
            remaining = remaining / 26 - 1
        } while remaining >= 0
        return String(letters.reversed())
    }

    /// The live members of superset `group`, in workout order.
    public static func supersetMembers(
        of group: String, in exercises: [WorkoutExerciseDTO]
    ) -> [WorkoutExerciseDTO] {
        exercises
            .filter { $0.supersetGroup == group && $0.deletedAt == nil }
            .sorted { $0.orderIndex < $1.orderIndex }
    }

    // MARK: - Next-set label (rest timer)

    /// What comes after completing the set `setID` (#36): the next
    /// incomplete set of the same exercise past the completed one
    /// (`Set 2`), else the first incomplete set of a later exercise
    /// (`Bench Press · Set 1`), else — completing sets out of order
    /// can leave earlier sets pending — the first incomplete set
    /// anywhere, wrapping back to earlier exercises. `Finish
    /// workout` when nothing is incomplete. A set absent from the
    /// workout (or a workout with no such exercise) reads `Next
    /// set`, matching the logger view's former fallback. Exercise
    /// names come from `exerciseNamesByID`; a missing candidate
    /// name reads `Next exercise`.
    public static func nextSetLabel(
        afterSetID setID: UUID, in workout: WorkoutDTO,
        exerciseNamesByID: [UUID: String]
    ) -> String {
        func incompleteSets(
            of exercise: WorkoutExerciseDTO
        ) -> [WorkoutSetDTO] {
            exercise.workoutSets
                .filter { $0.deletedAt == nil && $0.completedAt == nil }
                .sorted {
                    ($0.setIndex, $0.id.uuidString)
                        < ($1.setIndex, $1.id.uuidString)
                }
        }
        let ordered = workout.workoutExercises
            .filter { $0.deletedAt == nil }
            .sorted { $0.orderIndex < $1.orderIndex }
        guard let owner = ordered.first(where: { exercise in
                  exercise.workoutSets.contains { $0.id == setID }
              }),
              let completed = owner.workoutSets.first(where: { $0.id == setID })
        else { return "Next set" }
        if let next = incompleteSets(of: owner)
            .first(where: { $0.setIndex > completed.setIndex }) {
            return "Set \(next.setIndex + 1)"
        }
        for candidate in ordered
        where candidate.orderIndex > owner.orderIndex {
            if let first = incompleteSets(of: candidate).first {
                let name = exerciseNamesByID[candidate.exerciseId]
                    ?? "Next exercise"
                return "\(name) · Set \(first.setIndex + 1)"
            }
        }
        // Wrap-around: completing out of order may leave earlier
        // sets (or earlier sets of this exercise) still pending.
        for candidate in ordered {
            if let first = incompleteSets(of: candidate).first {
                if candidate.id == owner.id {
                    return "Set \(first.setIndex + 1)"
                }
                let name = exerciseNamesByID[candidate.exerciseId]
                    ?? "Next exercise"
                return "\(name) · Set \(first.setIndex + 1)"
            }
        }
        return "Finish workout"
    }

    /// Set order for display (#34) within one superset group: its
    /// members, in workout order, alternate set by set (first set
    /// of each member, then second, …). Each entry identifies one
    /// set by its workout exercise and set id: synced data may
    /// repeat a `setIndex` within a slot, so the index alone
    /// cannot resolve a row.
    public static func alternatingOrder(
        forGroup group: String, in workout: WorkoutDTO
    ) -> [(workoutExerciseId: UUID, setId: UUID, setIndex: Int)] {
        let members = supersetMembers(of: group, in: workout.workoutExercises)
        func liveSets(of exercise: WorkoutExerciseDTO) -> [WorkoutSetDTO] {
            exercise.workoutSets
                .filter { $0.deletedAt == nil }
                .sorted {
                    ($0.setIndex, $0.id.uuidString)
                        < ($1.setIndex, $1.id.uuidString)
                }
        }
        let setsByMember = members.map(liveSets(of:))
        let rounds = setsByMember.map(\.count).max() ?? 0
        var order: [(workoutExerciseId: UUID, setId: UUID, setIndex: Int)] = []
        for round in 0..<rounds {
            for (memberIndex, member) in members.enumerated()
            where round < setsByMember[memberIndex].count {
                let set = setsByMember[memberIndex][round]
                order.append((member.id, set.id, set.setIndex))
            }
        }
        return order
    }
}
