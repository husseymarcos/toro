import Foundation
import Observation
import SwiftData

/// The slice of the rest-timer Live Activity lifecycle the active
/// workout session needs, abstracted so `WorkoutSession` can be
/// tested with a stub instead of a real activity. The app target
/// adapts `RestTimerController` (ActivityKit backend) to this.
@MainActor
public protocol WorkoutRestTimerControlling: AnyObject {
    func startImmediately(
        timer: RestTimer, workoutID: UUID, exerciseName: String,
        nextSetLabel: String)
    @discardableResult
    func adjustImmediately(
        by delta: TimeInterval, at now: Date) -> RestTimer?
    func finishImmediately(dismissImmediately: Bool)
}

public extension WorkoutRestTimerControlling {
    func finishImmediately() {
        finishImmediately(dismissImmediately: true)
    }
}

/// Haptic alerts for rest-timer crossings (10 s / zero). The app
/// target adapts `RestTimerHaptics` to this; tests record calls.
public protocol RestAlertFiring: Sendable {
    func fire(_ alerts: [RestTimerAlerts.Alert])
}

/// Why a session call could not run.
public enum WorkoutSessionError: Error, Equatable {
    /// No model context has been configured yet (the view configures
    /// the session on appear, before any control is reachable).
    case notConfigured
}

extension WorkoutSessionError: LocalizedError {
    public var errorDescription: String? {
        switch self {
        case .notConfigured:
            return "This workout is not ready yet. Please reopen it."
        }
    }
}

/// How one rendered block maps to exercises: a lone exercise keeps
/// its own card; a run sharing a superset group renders as one
/// merged card (#34).
public enum WorkoutRenderingUnit {
    case single(WorkoutExercise)
    case superset([WorkoutExercise])
}

/// The deep active-workout session (#33/#34/#36/#37/#63): one object
/// owns everything a single in-progress lift workout needs —
///
/// - workout/set mutations and persistence, via `WorkoutLogger`
///   against the captured `ModelContext` (callers no longer pass a
///   context on every call or remember to attach the sync engine);
/// - derived exercise view data: previous sets, progression
///   targets, superset rendering units, and the rest timer's
///   next-set label. Previous/target lookups are cached against the
///   input workouts/exercises instead of remapping every workout
///   DTO on every render;
/// - the rest-timer lifecycle: starting on working-set completion,
///   the rule that only undoing the triggering set cancels it,
///   ±15 s adjusts, and 10 s/zero alert evaluation (haptics and the
///   Live Activity go through the injected adapters);
/// - the session-notes draft and its flushing on focus loss, close,
///   and finish;
/// - single-flight finish (a repeated Finish tap cannot enqueue a
///   second Health export), best-effort Apple Health export,
///   discard, and close choreography.
///
/// The SwiftUI logger view bound to a session is a thin rendering
/// shell: it forwards taps and text-field edits here and renders
/// the observable state below. Adapters for ActivityKit, haptics,
/// and HealthKit live in the app target; previews and tests may
/// leave any of them nil (rest still counts down locally without a
/// Live Activity, and finish still saves without a Health export).
@MainActor
@Observable
public final class WorkoutSession {
    /// The workout being logged.
    public let workoutId: UUID

    /// Persistence + offline outbox engine (ADR-0001). Exposed so
    /// pre-session flows (starting a planned/empty workout from
    /// Today/Plan) and previews keep working against the same
    /// instance the session mutates through.
    public let logger: WorkoutLogger

    // MARK: Observable UI state (rendered by the logger view)

    /// The running rest, mirrored for the rest bar; nil when none.
    public private(set) var restTimer: RestTimer?
    /// What the rest bar and Live Activity show as next.
    public private(set) var restNextLabel = ""
    /// Set once the workout finishes: the summary replaces the
    /// logger (no back path to editable sets or a second Finish).
    public private(set) var finishedWorkoutId: UUID?
    /// Unsaved session-notes text (exists only after the first
    /// edit, so an untouched field never overwrites a synced note).
    public private(set) var notesDraft: String?
    /// Last save failure, shown in the logger's "Could not save"
    /// alert. Set by the non-throwing choreography methods
    /// (`finish`, `discard`, `close`); throwing mutations leave it
    /// to the caller, which already shows the same alert.
    public var errorMessage: String?

    // MARK: Dependencies and bookkeeping (not rendered)

    @ObservationIgnored private let restController:
        (any WorkoutRestTimerControlling)?
    @ObservationIgnored private let haptics: (any RestAlertFiring)?
    @ObservationIgnored private let now: @Sendable () -> Date
    @ObservationIgnored private var modelContext: ModelContext?
    @ObservationIgnored private var appleHealth: AppleHealth?
    @ObservationIgnored private var healthStore: (any HealthKitSyncStore)?
    @ObservationIgnored public var healthExportEnabled: Bool
    /// Set whose completion started the current rest; only undoing
    /// that set ends it (undoing any other set leaves it running).
    @ObservationIgnored private var restTriggerSetID: UUID?
    @ObservationIgnored private var restAlerts = RestTimerAlerts()
    /// One-shot guard for `finish`: set only after a successful
    /// finish, so a repeated Finish tap cannot enqueue a second
    /// Apple Health export racing the first on the de-duplication
    /// lookup (#63). A failed local finish leaves it false and
    /// stays retryable.
    @ObservationIgnored private var didFinish = false
    /// In-flight best-effort Health export after finish (tests may
    /// await it through `@testable` access).
    @ObservationIgnored private(set) var healthExportTask: Task<Void, Never>?

    // Derived-data cache (see `derivedSnapshot` below).
    @ObservationIgnored private var cachedFingerprint: DerivedFingerprint?
    @ObservationIgnored private var cachedWorkoutDTOs: [WorkoutDTO] = []
    @ObservationIgnored private var previousCache: [UUID: [PreviousSet]] = [:]
    @ObservationIgnored private var suggestionCache:
        [UUID: Progression.Suggestion] = [:]
    @ObservationIgnored private var exerciseNamesCache: [UUID: String] = [:]

    public init(
        workoutId: UUID,
        logger: WorkoutLogger,
        restController: (any WorkoutRestTimerControlling)? = nil,
        haptics: (any RestAlertFiring)? = nil,
        healthStore: (any HealthKitSyncStore)? = nil,
        healthExportEnabled: Bool = false,
        now: @escaping @Sendable () -> Date = { Date() }
    ) {
        self.workoutId = workoutId
        self.logger = logger
        self.restController = restController
        self.haptics = haptics
        self.healthStore = healthStore
        self.healthExportEnabled = healthExportEnabled
        self.now = now
    }

    // MARK: - Configuration

    /// Captures the SwiftData context every mutation runs against.
    /// The logger view calls this on appear; until then mutations
    /// throw `WorkoutSessionError.notConfigured`.
    public func configure(modelContext: ModelContext) {
        self.modelContext = modelContext
    }

    /// Attaches the sync engine to the underlying logger (presenters
    /// that create the logger attach it there; a session created
    /// standalone can attach it here instead).
    public func attach(syncEngine: SyncEngine) {
        logger.attach(syncEngine: syncEngine)
    }

    /// Points the best-effort finish export at the unified
    /// `AppleHealth` module (which owns the export toggle and
    /// store adapter).
    public func setAppleHealth(_ appleHealth: AppleHealth?) {
        self.appleHealth = appleHealth
    }

    /// Points the best-effort finish export at a Health store and
    /// toggle value (retained for tests that inject a bare store).
    public func setHealthExport(
        store: (any HealthKitSyncStore)?, enabled: Bool
    ) {
        healthStore = store
        healthExportEnabled = enabled
    }

    private func requireContext() throws -> ModelContext {
        guard let modelContext else {
            throw WorkoutSessionError.notConfigured
        }
        return modelContext
    }

    // MARK: - Mutations (persistence via WorkoutLogger)

    /// Starts a planned workout (sets `startedAt` once). Pre-session
    /// flow used by Today/Plan before the logger is presented.
    public func startPlannedWorkout(_ workout: Workout) throws -> Workout {
        try logger.startPlannedWorkout(workout, in: requireContext())
    }

    /// Creates and starts an empty lift workout for logging from
    /// scratch. Pre-session flow used by Today before presentation.
    public func startEmptyWorkout(
        title: String = "New Workout"
    ) throws -> Workout {
        try logger.startEmptyWorkout(title: title, in: requireContext())
    }

    public func addExercise(
        _ exercise: Exercise, to workout: Workout
    ) throws -> WorkoutExercise {
        try logger.addExercise(exercise, to: workout, in: requireContext())
    }

    public func createCustomExercise(
        name: String, primaryMuscle: String, to workout: Workout
    ) throws -> WorkoutExercise {
        try logger.createCustomExercise(
            name: name, primaryMuscle: primaryMuscle, to: workout,
            in: requireContext())
    }

    public func removeExercise(_ workoutExercise: WorkoutExercise) throws {
        try logger.removeExercise(workoutExercise, in: requireContext())
    }

    public func addSet(to workoutExercise: WorkoutExercise) throws -> WorkoutSet {
        try logger.addSet(to: workoutExercise, in: requireContext())
    }

    public func removeSet(_ set: WorkoutSet) throws {
        try logger.removeSet(set, in: requireContext())
    }

    public func setType(_ type: SetType, on set: WorkoutSet) throws {
        try logger.setType(type, on: set, in: requireContext())
    }

    public func commitWeight(_ text: String, on set: WorkoutSet) throws {
        try logger.commitWeight(text, on: set, in: requireContext())
    }

    public func commitReps(_ text: String, on set: WorkoutSet) throws {
        try logger.commitReps(text, on: set, in: requireContext())
    }

    public func commitRIR(_ text: String, on set: WorkoutSet) throws {
        try logger.commitRIR(text, on: set, in: requireContext())
    }

    public func swapExercise(
        _ workoutExercise: WorkoutExercise, to replacement: Exercise
    ) throws {
        try logger.swapExercise(
            workoutExercise, to: replacement, in: requireContext())
    }

    public func groupIntoSuperset(
        _ first: WorkoutExercise, with second: WorkoutExercise
    ) throws {
        try logger.groupIntoSuperset(
            first, with: second, in: requireContext())
    }

    public func ungroupSuperset(_ workoutExercise: WorkoutExercise) throws {
        try logger.ungroupSuperset(workoutExercise, in: requireContext())
    }

    /// The exercise after `workoutExercise` in workout order (the
    /// logger's "superset with next exercise" target), if any.
    public func nextExercise(
        after exercise: WorkoutExercise, in workout: Workout
    ) -> WorkoutExercise? {
        let ordered = orderedLiveExercises(in: workout)
        guard let index = ordered.firstIndex(where: { $0.id == exercise.id }),
              index + 1 < ordered.count else { return nil }
        return ordered[index + 1]
    }

    /// Live exercises of `workout` in display order.
    public func orderedLiveExercises(in workout: Workout) -> [WorkoutExercise] {
        (workout.workoutExercises ?? [])
            .filter { $0.deletedAt == nil }
            .sorted { $0.orderIndex < $1.orderIndex }
    }

    // MARK: - Set completion and the rest timer (#36)

    /// One-tap done toggle plus its rest choreography: completing a
    /// working set starts the rest, undoing the set that started it
    /// ends it. A failed toggle changes no rest state (the throw
    /// propagates before any choreography runs).
    public func toggleDone(_ set: WorkoutSet) throws {
        try logger.toggleDone(set, in: requireContext())
        handleSetCompletion(set, isDone: set.completedAt != nil)
    }

    /// Rest side of a successful done toggle. Split out from
    /// `toggleDone` so the trigger rule is directly testable:
    /// only undoing `restTriggerSetID` cancels the rest (even if
    /// its type changed after completing it); other set types
    /// never start one.
    public func handleSetCompletion(_ set: WorkoutSet, isDone: Bool) {
        if !isDone {
            if set.id == restTriggerSetID {
                endRest()
            }
            return
        }
        guard set.setType == .working else { return }
        startRest(after: set)
    }

    /// Starts the rest after `set` (from its exercise's `rest_sec`,
    /// 90 s when unset, none when zero — which ends any running
    /// rest, matching the former logger view).
    public func startRest(after set: WorkoutSet) {
        guard let workoutExercise = set.workoutExercise,
              let timer = RestTimer.start(
                restSec: workoutExercise.restSec, at: now())
        else {
            endRest()
            return
        }
        let label = nextSetLabel(after: set)
        restTimer = timer
        restNextLabel = label
        restTriggerSetID = set.id
        restAlerts.reset()
        // Synchronous local apply through the adapter: no suspended
        // handler can race a later Skip/adjust (see the app target's
        // RestTimerController).
        restController?.startImmediately(
            timer: timer, workoutID: workoutId,
            exerciseName: exerciseName(for: workoutExercise.exerciseId),
            nextSetLabel: label)
    }

    /// Ends the rest: clears the bar and the Live Activity (skip,
    /// unmark, finish, discard, close). Idempotent.
    public func endRest() {
        restTimer = nil
        restNextLabel = ""
        restTriggerSetID = nil
        restAlerts.reset()
        restController?.finishImmediately(dismissImmediately: true)
    }

    /// Moves the running rest by `delta` (±15 s controls). The
    /// adapter applies locally first (mirroring its timer), so a
    /// Skip right after cannot be undone by a resumed handler; with
    /// no adapter the local timer adjusts the same way. No alert
    /// reset: the tracker re-arms the 10 s warning itself above the
    /// threshold, and keeping the completion flag spent prevents a
    /// replayed haptic when adjusting an expired rest.
    public func adjustRest(by delta: TimeInterval) {
        guard let current = restTimer else { return }
        if let restController,
           let adjusted = restController.adjustImmediately(
               by: delta, at: now()) {
            restTimer = adjusted
        } else {
            restTimer = current.adjusted(by: delta, at: now())
        }
    }

    /// Fires the 10 s / zero haptics once per crossing, driven by
    /// the rest bar's tick. Remaining derives from `endsAt`, so a
    /// crossing missed while backgrounded fires on return.
    public func evaluateRestAlerts(at date: Date) {
        guard let restTimer else { return }
        let fired = restAlerts.alerts(for: restTimer, at: date)
        if !fired.isEmpty {
            haptics?.fire(fired)
        }
    }

    /// "Set 2" for the next incomplete set, else the next
    /// exercise's first incomplete set, else (wrapping around)
    /// the first incomplete set anywhere, else finishing. Pure
    /// rule: `WorkoutLogging.nextSetLabel`; this resolves the
    /// workout DTO and exercise names from the captured context.
    public func nextSetLabel(after set: WorkoutSet) -> String {
        guard let workoutExercise = set.workoutExercise,
              let workout = workoutExercise.workout
        else { return "Next set" }
        return WorkoutLogging.nextSetLabel(
            afterSetID: set.id, in: workout.dto,
            exerciseNamesByID: allExerciseNames())
    }

    // MARK: - Derived exercise view data (cached)

    /// Cheap change detector over the `@Query` inputs: identity +
    /// freshness stamp per row, order-independent. Recomputing it
    /// per render is O(rows); mapping DTOs (the former per-render
    /// `allWorkouts.map { $0.dto }` per exercise section) is not.
    private struct DerivedFingerprint: Equatable {
        var workoutStamps: [UUID: Date]
        var exerciseStamps: [UUID: Date]
    }

    /// Last exercise stamps seen from a caller that supplied
    /// exercises; previous-only lookups (which do not need them)
    /// reuse these so their fingerprint stays stable.
    @ObservationIgnored private var cachedExerciseStamps: [UUID: Date] = [:]

    /// Ensures the cached DTO snapshot matches the current inputs,
    /// remapping workouts only when something actually changed
    /// (a local mutation bumps stamps; a background sync pull does
    /// too). Also refreshes the exercise-name cache when the
    /// caller supplies exercises.
    private func derivedSnapshot(
        allWorkouts: [Workout], exercisesByID: [UUID: Exercise]? = nil
    ) {
        let exerciseStamps: [UUID: Date]
        if let exercisesByID {
            exerciseNamesCache = Dictionary(
                exercisesByID.values.map { ($0.id, $0.name) },
                uniquingKeysWith: { first, _ in first })
            cachedExerciseStamps = Dictionary(
                exercisesByID.values.map { ($0.id, $0.clientUpdatedAt) },
                uniquingKeysWith: { first, _ in first })
            exerciseStamps = cachedExerciseStamps
        } else {
            exerciseStamps = cachedExerciseStamps
        }
        let current = DerivedFingerprint(
            workoutStamps: Dictionary(
                allWorkouts.map { ($0.id, $0.clientUpdatedAt) },
                uniquingKeysWith: { first, _ in first }),
            exerciseStamps: exerciseStamps)
        guard current != cachedFingerprint else { return }
        cachedFingerprint = current
        cachedWorkoutDTOs = allWorkouts.map { $0.dto }
        previousCache = [:]
        suggestionCache = [:]
    }

    /// Previous performance for one exercise (the set table's
    /// Previous column), cached per input snapshot. The workout
    /// being logged is always excluded from its own history.
    public func previousSets(
        for workoutExercise: WorkoutExercise, allWorkouts: [Workout]
    ) -> [PreviousSet] {
        derivedSnapshot(allWorkouts: allWorkouts)
        if let cached = previousCache[workoutExercise.exerciseId] {
            return cached
        }
        let previous = WorkoutLogging.previousSets(
            exerciseId: workoutExercise.exerciseId,
            excludingWorkoutId: workoutId,
            workouts: cachedWorkoutDTOs)
        previousCache[workoutExercise.exerciseId] = previous
        return previous
    }

    /// Progression target for one exercise (#37, cached like
    /// `previousSets`): suggested load/reps/RIR from cached history,
    /// computed on-device so it works in airplane mode.
    public func progressionSuggestion(
        for workoutExercise: WorkoutExercise,
        allWorkouts: [Workout], exercisesByID: [UUID: Exercise]
    ) -> Progression.Suggestion {
        derivedSnapshot(allWorkouts: allWorkouts, exercisesByID: exercisesByID)
        if let cached = suggestionCache[workoutExercise.id] {
            return cached
        }
        let suggestion = WorkoutLogging.progressionSuggestion(
            exerciseId: workoutExercise.exerciseId,
            excludingWorkoutId: workoutId,
            currentExercise: workoutExercise.dto,
            equipment: exercisesByID[workoutExercise.exerciseId]?.equipment,
            workouts: cachedWorkoutDTOs)
        suggestionCache[workoutExercise.id] = suggestion
        return suggestion
    }

    /// Target column cell for one exercise (#37).
    public func targetSummary(
        for workoutExercise: WorkoutExercise,
        allWorkouts: [Workout], exercisesByID: [UUID: Exercise]
    ) -> String {
        WorkoutLogging.targetSummary(
            suggestion: progressionSuggestion(
                for: workoutExercise, allWorkouts: allWorkouts,
                exercisesByID: exercisesByID))
    }

    // MARK: - Superset rendering (#34)

    /// How one rendered block maps to exercises: a lone exercise
    /// keeps its own card; a run sharing a superset group renders
    /// as one merged card with interleaved rows. One card per
    /// shared group label, at its first member, even when a synced
    /// workout interleaves another exercise between members; a
    /// group with a single live member renders as a single card.
    public func renderingUnits(in workout: Workout) -> [WorkoutRenderingUnit] {
        let ordered = orderedLiveExercises(in: workout)
        var units: [WorkoutRenderingUnit] = []
        var seenGroups = Set<String>()
        for exercise in ordered {
            guard let group = exercise.supersetGroup else {
                units.append(.single(exercise))
                continue
            }
            guard seenGroups.insert(group).inserted else { continue }
            let members = ordered.filter { $0.supersetGroup == group }
            units.append(
                members.count > 1 ? .superset(members) : .single(exercise))
        }
        return units
    }

    /// Interleaved rows for one superset card (A1, B1, A2, B2…) in
    /// `WorkoutLogging.alternatingOrder`, resolved to live models.
    /// Rows keep their persisted set identity across inserts.
    public func supersetRows(
        members: [WorkoutExercise], in workout: Workout
    ) -> [(member: WorkoutExercise, set: WorkoutSet)] {
        guard let group = members.first?.supersetGroup else { return [] }
        let stitches = WorkoutLogging.alternatingOrder(
            forGroup: group, in: workout.dto)
        return stitches.compactMap { stitch in
            guard let member = members.first(where: {
                      $0.id == stitch.workoutExerciseId
                  }),
                  let set = (member.workoutSets ?? []).first(where: {
                      $0.id == stitch.setId && $0.deletedAt == nil
                  })
            else { return nil }
            return (member, set)
        }
    }

    // MARK: - Exercise names (rest label + Live Activity)

    /// Display name for an exercise id: the render-supplied cache
    /// first, then a single-row fetch, else the former fallback.
    private func exerciseName(for exerciseId: UUID) -> String {
        if let cached = exerciseNamesCache[exerciseId] {
            return cached
        }
        if let modelContext,
           let exercise = try? modelContext.fetch(
               FetchDescriptor<Exercise>(
                   predicate: #Predicate<Exercise> { $0.id == exerciseId }))
            .first(where: { $0.deletedAt == nil }) {
            exerciseNamesCache[exerciseId] = exercise.name
            return exercise.name
        }
        return "Exercise"
    }

    /// All live exercise names for next-set label resolution:
    /// cache first, topped up by one fetch when a context exists.
    private func allExerciseNames() -> [UUID: String] {
        var names = exerciseNamesCache
        if let modelContext,
           let exercises = try? modelContext.fetch(
               FetchDescriptor<Exercise>()) {
            for exercise in exercises where exercise.deletedAt == nil {
                names[exercise.id] = exercise.name
            }
            exerciseNamesCache = names
        }
        return names
    }

    // MARK: - Session notes (#34)

    /// Text-field value: the draft while editing, else the saved
    /// notes, else empty.
    public func notesDisplayText(for workout: Workout) -> String {
        notesDraft ?? workout.notes ?? ""
    }

    /// Records a keystroke-level edit. The draft only exists after
    /// the first edit, so an untouched field never overwrites a
    /// synced note.
    public func updateNotesDraft(_ text: String) {
        notesDraft = text
    }

    /// Saves the notes draft if the user typed one (focus loss,
    /// close, finish): trimmed via `WorkoutLogger.setNotes`, draft
    /// cleared only on success — a failed save keeps the draft so
    /// retrying the same text cannot hit the equality guard.
    public func flushNotes(on workout: Workout) throws {
        guard let notesDraft else { return }
        try logger.setNotes(
            notesDraft, on: workout, in: requireContext())
        self.notesDraft = nil
    }

    // MARK: - Finish / discard / close choreography

    /// Finishes the workout, single-flight: ends the rest, flushes
    /// any notes draft, saves `completed` locally (offline-first,
    /// ADR-0001), then best-effort exports to Apple Health without
    /// blocking the summary. A second call after success is a
    /// no-op returning nil (no second export); a failed save sets
    /// `errorMessage`, leaves the session retryable, and returns
    /// nil. The view shows the summary from `finishedWorkoutId`.
    @discardableResult
    public func finish(_ workout: Workout) -> Workout? {
        guard !didFinish else { return nil }
        endRest()
        do {
            let context = try requireContext()
            if let notesDraft {
                try logger.setNotes(
                    notesDraft, on: workout, in: context)
                self.notesDraft = nil
            }
            let finished = try logger.finishWorkout(workout, in: context)
            didFinish = true
            finishedWorkoutId = finished.id
            startHealthExport(finished)
            return finished
        } catch {
            errorMessage = error.localizedDescription
            return nil
        }
    }

    /// Best-effort Apple Health mirror of the already-saved
    /// workout (#63): runs after the local save, never blocks the
    /// finish (the summary shows at once), and its failures (no
    /// grant, Health unavailable) stay silent here. No store
    /// configured (previews) means no export.
    private func startHealthExport(_ workout: Workout) {
        if let appleHealth {
            let dto = workout.dto
            healthExportTask = Task {
                _ = try? await appleHealth.export(
                    workout: dto, telemetry: nil)
            }
            return
        }
        guard let store = healthStore,
              let export = HealthKitSync.makeExport(
                workout: workout.dto, telemetry: nil)
        else { return }
        let enabled = healthExportEnabled
        healthExportTask = Task {
            _ = try? await HealthKitSync.export(
                export, store: store, enabled: enabled)
        }
    }

    /// Discards the workout: ends the rest, soft-deletes locally,
    /// and queues the delete for sync. Returns whether the caller
    /// should dismiss; on failure `errorMessage` is set instead.
    @discardableResult
    public func discard(_ workout: Workout) -> Bool {
        endRest()
        do {
            try logger.discardWorkout(workout, in: requireContext())
            return true
        } catch {
            errorMessage = error.localizedDescription
            return false
        }
    }

    /// Close choreography: ends the rest and flushes any notes
    /// draft (dismissing drops the focus-change commit, so save
    /// explicitly here). Returns whether the caller should
    /// dismiss; a failed flush sets `errorMessage` and stays put.
    /// A nil workout (not-found state) closes unconditionally.
    @discardableResult
    public func close(_ workout: Workout?) -> Bool {
        endRest()
        guard let workout else { return true }
        do {
            try flushNotes(on: workout)
            return true
        } catch {
            errorMessage = error.localizedDescription
            return false
        }
    }
}
