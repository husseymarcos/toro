import SwiftData
import SwiftUI
import ToroKit

/// Active workout logger (#33): per exercise, a set table with
/// previous performance, target, and actual inputs. Marking a set
/// done, changing a type, or editing a number saves on the phone
/// first and queues the workout in the sync outbox (via
/// `WorkoutLogger`), so the whole workout works in airplane mode.
/// Closing without finishing leaves the workout active for resume.
struct WorkoutLoggerView: View {
    let workoutId: UUID
    var logger: WorkoutLogger

    @Environment(\.modelContext) private var modelContext
    @Environment(\.dismiss) private var dismiss
    @Environment(HealthKitHealthStore.self) private var healthKitStore
    @AppStorage("health.exportEnabled") private var healthExportEnabled = false
    @Query private var workouts: [Workout]
    @Query private var allWorkouts: [Workout]
    @Query(sort: \Exercise.name) private var exercises: [Exercise]
    @State private var showingPicker = false
    @State private var showingDiscardConfirm = false
    @State private var errorMessage: String?
    /// Set when the workout finishes (#38): the post-workout
    /// summary replaces the logger (no back path to editable sets
    /// or a second Finish); its Done dismisses the whole cover.
    @State private var finishedWorkoutId: UUID?
    /// Running rest (#36): the end-date timer mirrored into state
    /// for the rest bar, its Live Activity controller, the next-set
    /// label shown in both, and the one-shot alert tracker.
    @State private var restTimer: RestTimer?
    @State private var restNextLabel = ""
    /// Set whose completion started the current rest; only undoing
    /// that set ends it (undoing any other set leaves it running).
    @State private var restTriggerSetID: UUID?
    @State private var restController = RestTimerController()
    @State private var restAlerts = RestTimerAlerts()
    /// One-shot guard for the finish action: set only after a
    /// successful finish, so a repeated Finish tap cannot enqueue
    /// a second Apple Health export task racing the first on the
    /// de-duplication lookup (#63). A failed local finish leaves
    /// it false and stays retryable.
    @State private var didFinish = false
    @State private var swappingExerciseId: UUID?
    @State private var notesText: String?
    @FocusState private var notesFocused: Bool

    init(workoutId: UUID, logger: WorkoutLogger) {
        self.workoutId = workoutId
        self.logger = logger
        _workouts = Query(
            filter: #Predicate<Workout> { $0.id == workoutId })
    }

    private var workout: Workout? {
        workouts.first { $0.deletedAt == nil }
    }

    private var exerciseNameById: [UUID: Exercise] {
        Dictionary(
            exercises.filter { $0.deletedAt == nil }.map { ($0.id, $0) },
            uniquingKeysWith: { first, _ in first })
    }

    var body: some View {
        NavigationStack {
            Group {
                if let finishedWorkoutId {
                    WorkoutSummaryView(workoutID: finishedWorkoutId) {
                        dismiss()
                    }
                } else if let workout {
                    loggerContent(workout)
                } else {
                    ToroEmptyState(
                        systemImage: "figure.strengthtraining.traditional",
                        title: "Workout not found",
                        message: "This workout may have been discarded or synced away."
                    )
                    .padding(16)
                }
            }
            .background(Color.canvas)
            .navigationTitle(workout?.title ?? "Workout")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if finishedWorkoutId == nil {
                    ToolbarItem(placement: .topBarLeading) {
                        Button("Close") {
                            endRest()
                            closeLogger()
                        }
                    }
                }
                if workout != nil, finishedWorkoutId == nil {
                    ToolbarItemGroup(placement: .topBarTrailing) {
                        // In the nav bar (not the scroll content) so it
                        // is always reachable one-handed, even on short
                        // screens where the list starts below the fold.
                        Button {
                            showingPicker = true
                        } label: {
                            Label("Add exercise", systemImage: "plus")
                        }
                        .accessibilityIdentifier("add-exercise-button")

                        if let workout, WorkoutLogger.isActive(workout) {
                            Menu {
                                Button(role: .destructive) {
                                    showingDiscardConfirm = true
                                } label: {
                                    Label("Discard workout", systemImage: "trash")
                                }
                            } label: {
                                Image(systemName: "ellipsis.circle")
                            }
                            .accessibilityLabel("Workout options")
                        }
                    }
                }
            }
            .confirmationDialog(
                "Discard this workout?",
                isPresented: $showingDiscardConfirm,
                titleVisibility: .visible
            ) {
                Button("Discard workout", role: .destructive) {
                    discard()
                }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text("Sets logged so far will be removed. This cannot be undone.")
            }
            .alert("Could not save", isPresented: errorAlertBinding) {
                Button("OK", role: .cancel) { errorMessage = nil }
            } message: {
                Text(errorMessage ?? "")
            }
            .navigationDestination(isPresented: $showingPicker) {
                if let workout {
                    ExercisePickerView(workout: workout, logger: logger) {
                        showingPicker = false
                    }
                }
            }
            .navigationDestination(isPresented: swapBinding) {
                if let workout,
                   let target = (workout.workoutExercises ?? [])
                       .first(where: { $0.id == swappingExerciseId }) {
                    ExerciseSwapView(workoutExercise: target, logger: logger) {
                        swappingExerciseId = nil
                    }
                }
            }
        }
    }

    private var swapBinding: Binding<Bool> {
        Binding(
            get: { swappingExerciseId != nil },
            set: { if !$0 { swappingExerciseId = nil } })
    }

    private var errorAlertBinding: Binding<Bool> {
        Binding(
            get: { errorMessage != nil },
            set: { if !$0 { errorMessage = nil } })
    }

    // MARK: - Content

    private func loggerContent(_ workout: Workout) -> some View {
        let orderedExercises = (workout.workoutExercises ?? [])
            .filter { $0.deletedAt == nil }
            .sorted { $0.orderIndex < $1.orderIndex }
        return ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                if let startedAt = workout.startedAt {
                    TimelineView(.periodic(from: startedAt, by: 20)) { timeline in
                        Text("Started \(startedAt, format: .dateTime.hour().minute()) · \(elapsedText(from: startedAt, to: timeline.date)) elapsed")
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                    }
                }

                if orderedExercises.isEmpty {
                    ToroEmptyState(
                        systemImage: "figure.strengthtraining.traditional",
                        title: "No exercises yet",
                        message: "Add your first exercise to start logging sets."
                    )
                }

                ForEach(
                    Array(renderingUnits(in: workout).enumerated()),
                    id: \.offset) { _, unit in
                    switch unit {
                    case .single(let workoutExercise):
                        exerciseSection(workoutExercise, in: workout)
                    case .superset(let members):
                        supersetSection(members, in: workout)
                    }
                }

                notesSection(workout)

                Text("Saves on this phone first; syncs when you are back online.")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
                    .frame(maxWidth: .infinity, alignment: .center)
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .scrollDismissesKeyboard(.interactively)
        .safeAreaInset(edge: .bottom) {
            VStack(spacing: 12) {
                if let restTimer {
                    RestTimerBar(
                        timer: restTimer,
                        nextSetLabel: restNextLabel,
                        onAdjust: { delta in adjustRest(by: delta) },
                        onSkip: { endRest() },
                        onTick: { date in evaluateRestAlerts(at: date) })
                }
                ToroPrimaryButton(title: "Finish workout") {
                    finish(workout)
                }
            }
            .padding(16)
            .background(Color.canvas)
        }
    }

    private func exerciseSection(
        _ workoutExercise: WorkoutExercise, in workout: Workout
    ) -> some View {
        let exercise = exerciseNameById[workoutExercise.exerciseId]
        let previous = WorkoutLogging.previousSets(
            exerciseId: workoutExercise.exerciseId,
            excludingWorkoutId: workout.id,
            workouts: allWorkouts.map { $0.dto })
        // Progression target from cached history (#37): pure
        // on-device computation, so it works in airplane mode.
        let suggestion = WorkoutLogging.progressionSuggestion(
            exerciseId: workoutExercise.exerciseId,
            excludingWorkoutId: workout.id,
            currentExercise: workoutExercise.dto,
            equipment: exercise?.equipment,
            workouts: allWorkouts.map { $0.dto })
        let sets = (workoutExercise.workoutSets ?? [])
            .filter { $0.deletedAt == nil }
            .sorted { $0.setIndex < $1.setIndex }
        return ToroCard {
            VStack(alignment: .leading, spacing: 12) {
                HStack(alignment: .top) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(exercise?.name ?? "Exercise")
                            .font(.toroHeading())
                            .foregroundStyle(Color.fg)
                        Text(headerCaption(
                            exercise: workoutExercise, libraryExercise: exercise))
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                    }
                    Spacer()
                    exerciseOptionsMenu(workoutExercise, in: workout)
                    removeExerciseButton(workoutExercise)
                }

                if let groupLabel = workoutExercise.supersetGroup {
                    HStack(spacing: 6) {
                        Image(systemName: "link.circle.fill")
                            .font(.system(size: 14, weight: .medium))
                            .foregroundStyle(Color.accent)
                        Text("Superset \(groupLabel)")
                            .font(.toroCaption())
                            .fontWeight(.semibold)
                            .foregroundStyle(Color.fg)
                    }
                }

                ForEach(sets) { set in
                    SetRowView(
                        set: set,
                        previous: previous.first { $0.setIndex == set.setIndex },
                        targetSummary: WorkoutLogging.targetSummary(
                            suggestion: suggestion),
                        targetReason: suggestion.reason,
                        logger: logger,
                        onError: { errorMessage = $0 },
                        onCompletionChange: { completedSet, isDone in
                            handleSetCompletion(
                                completedSet, isDone: isDone, in: workout)
                        })
                }

                addSetButton(workoutExercise)
            }
        }
        .overlay {
            if workoutExercise.supersetGroup != nil {
                RoundedRectangle(cornerRadius: 18, style: .continuous)
                    .strokeBorder(Color.accent, lineWidth: 2)
            }
        }
    }

    /// How one rendered block maps to exercises: a lone exercise
    /// keeps its own card; a run sharing a superset group renders
    /// as one merged card with interleaved rows (#34).
    private enum RenderingUnit {
        case single(WorkoutExercise)
        case superset([WorkoutExercise])
    }

    private func renderingUnits(in workout: Workout) -> [RenderingUnit] {
        let ordered = (workout.workoutExercises ?? [])
            .filter { $0.deletedAt == nil }
            .sorted { $0.orderIndex < $1.orderIndex }
        var units: [RenderingUnit] = []
        var seenGroups = Set<String>()
        for exercise in ordered {
            guard let group = exercise.supersetGroup else {
                units.append(.single(exercise))
                continue
            }
            // One card per shared label, at its first member,
            // even when a synced workout interleaves another
            // exercise between members (#34).
            guard seenGroups.insert(group).inserted else { continue }
            let members = ordered.filter { $0.supersetGroup == group }
            units.append(
                members.count > 1 ? .superset(members) : .single(exercise))
        }
        return units
    }

    /// One merged card for a superset run (#34): member headers up
    /// top (options and remove stay per exercise), then every
    /// member's sets interleaved A1, B1, A2, B2… in
    /// `WorkoutLogging.alternatingOrder`, then an add-set button
    /// per member.
    private func supersetSection(
        _ members: [WorkoutExercise], in workout: Workout
    ) -> some View {
        let group = members.first?.supersetGroup ?? ""
        let stitches = WorkoutLogging.alternatingOrder(
            forGroup: group, in: workout.dto)
        // Rows keep their persisted set identity across inserts:
        // offset identity would let a new set inherit a shifted
        // row's input state (#34).
        let rows: [(member: WorkoutExercise, set: WorkoutSet)] =
            stitches.compactMap { stitch in
                guard let member = members.first(where: {
                          $0.id == stitch.workoutExerciseId
                      }),
                      let set = (member.workoutSets ?? []).first(where: {
                          $0.setIndex == stitch.setIndex
                              && $0.deletedAt == nil
                      })
                else { return nil }
                return (member, set)
            }
        let previousByExercise = Dictionary(
            members.map { member in
                (member.id, WorkoutLogging.previousSets(
                    exerciseId: member.exerciseId,
                    excludingWorkoutId: workout.id,
                    workouts: allWorkouts.map { $0.dto }))
            },
            uniquingKeysWith: { first, _ in first })
        // Same progression targets as single cards (#37).
        let suggestionByExercise = Dictionary(
            members.map { member in
                (member.id, WorkoutLogging.progressionSuggestion(
                    exerciseId: member.exerciseId,
                    excludingWorkoutId: workout.id,
                    currentExercise: member.dto,
                    equipment: exerciseNameById[member.exerciseId]?.equipment,
                    workouts: allWorkouts.map { $0.dto }))
            },
            uniquingKeysWith: { first, _ in first })
        return ToroCard {
            VStack(alignment: .leading, spacing: 12) {
                HStack(spacing: 6) {
                    Image(systemName: "link.circle.fill")
                        .font(.system(size: 14, weight: .medium))
                        .foregroundStyle(Color.accent)
                    Text("Superset \(group)")
                        .font(.toroCaption())
                        .fontWeight(.semibold)
                        .foregroundStyle(Color.fg)
                }

                ForEach(members) { member in
                    memberHeader(member, in: workout)
                }

                ForEach(rows, id: \.set.id) { row in
                    let name = exerciseNameById[row.member.exerciseId]?.name
                        ?? "Exercise"
                    let previous = previousByExercise[row.member.id] ?? []
                    if let suggestion = suggestionByExercise[row.member.id] {
                    SetRowView(
                        set: row.set,
                        previous: previous.first {
                            $0.setIndex == row.set.setIndex
                        },
                        targetSummary: WorkoutLogging.targetSummary(
                            suggestion: suggestion),
                        targetReason: suggestion.reason,
                        logger: logger,
                        onError: { errorMessage = $0 },
                        onCompletionChange: { completedSet, isDone in
                            handleSetCompletion(
                                completedSet, isDone: isDone, in: workout)
                        },
                        rowLabel: "\(name) \(row.set.setIndex + 1)")
                    }
                }

                ForEach(members) { member in
                    addSetButton(member)
                }
            }
        }
        .overlay {
            RoundedRectangle(cornerRadius: 18, style: .continuous)
                .strokeBorder(Color.accent, lineWidth: 2)
        }
    }

    private func memberHeader(
        _ member: WorkoutExercise, in workout: Workout
    ) -> some View {
        let exercise = exerciseNameById[member.exerciseId]
        return HStack(spacing: 8) {
            Text(exercise?.name ?? "Exercise")
                .font(.toroBody())
                .fontWeight(.semibold)
                .foregroundStyle(Color.fg)
            Spacer()
            exerciseOptionsMenu(member, in: workout)
            removeExerciseButton(member)
        }
    }

    private func removeExerciseButton(
        _ workoutExercise: WorkoutExercise
    ) -> some View {
        let exercise = exerciseNameById[workoutExercise.exerciseId]
        return Button(role: .destructive) {
            perform { try logger.removeExercise(workoutExercise, in: modelContext) }
        } label: {
            Image(systemName: "trash")
                .font(.system(size: 16, weight: .medium))
                .frame(width: 44, height: 44)
        }
        .accessibilityLabel(
            "Remove \(exercise?.name ?? "exercise") from workout")
    }

    private func addSetButton(_ workoutExercise: WorkoutExercise) -> some View {
        let exercise = exerciseNameById[workoutExercise.exerciseId]
        return Button {
            perform { _ = try logger.addSet(to: workoutExercise, in: modelContext) }
        } label: {
            Label("Add set", systemImage: "plus")
                .font(.toroBody())
                .foregroundStyle(Color.fg)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 10)
                .frame(minHeight: 44)
                .background(Color.raised, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .overlay {
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .strokeBorder(Color.line, lineWidth: 1)
                }
        }
        .accessibilityLabel("Add set to \(exercise?.name ?? "exercise")")
    }

    // Header carries only the set count (or muscle fallback); the
    // per-set Target cells below show the progression suggestion,
    // so the two never contradict each other.
    private func headerCaption(
        exercise workoutExercise: WorkoutExercise,
        libraryExercise: Exercise?
    ) -> String {
        if let targetSets = workoutExercise.targetSets {
            return "\(targetSets) sets"
        }
        return libraryExercise?.primaryMuscle ?? "Working sets"
    }

    // MARK: - Rest timer (#36)

    /// A working set marked done starts the rest countdown (from the
    /// exercise's `rest_sec`, 90 s when unset, none when zero);
    /// unmarking it ends the rest. Other set types never start one.
    private func handleSetCompletion(
        _ set: WorkoutSet, isDone: Bool, in workout: Workout
    ) {
        if !isDone {
            // Only undoing the triggering set ends the rest — even
            // if its type was changed after completing it.
            if set.id == restTriggerSetID {
                endRest()
            }
            return
        }
        guard set.setType == .working else { return }
        startRest(after: set, in: workout)
    }

    private func startRest(after set: WorkoutSet, in workout: Workout) {
        guard let workoutExercise = set.workoutExercise,
              let timer = RestTimer.start(
                restSec: workoutExercise.restSec, at: Date())
        else {
            endRest()
            return
        }
        let exerciseName = exerciseNameById[workoutExercise.exerciseId]?.name
            ?? "Exercise"
        let label = nextSetLabel(after: set, in: workout)
        restTimer = timer
        restNextLabel = label
        restTriggerSetID = set.id
        restAlerts.reset()
        // Synchronous local apply: no suspended handler can race a
        // later Skip/adjust (see RestTimerController).
        restController.startImmediately(
            timer: timer, workoutID: workout.id,
            exerciseName: exerciseName, nextSetLabel: label)
    }

    /// Ends the rest: clears the bar and the Live Activity (skip,
    /// unmark, finish, discard, close). Idempotent.
    private func endRest() {
        restTimer = nil
        restNextLabel = ""
        restTriggerSetID = nil
        restAlerts.reset()
        restController.finishImmediately()
    }

    private func adjustRest(by delta: TimeInterval) {
        // Synchronous local apply, mirroring the controller's timer:
        // a Skip right after cannot be undone by a resumed handler.
        // No alert-tracker reset: it re-arms the 10 s warning itself
        // above the threshold, and keeping the completion flag spent
        // prevents a replayed haptic when adjusting an expired rest.
        restTimer = restController.adjustImmediately(by: delta)
    }

    /// Fires the 10 s / zero haptics once per crossing, driven by
    /// the rest bar's tick. Remaining derives from `endsAt`, so a
    /// crossing missed while backgrounded fires on return.
    private func evaluateRestAlerts(at date: Date) {
        guard let restTimer else { return }
        let fired = restAlerts.alerts(for: restTimer, at: date)
        if !fired.isEmpty {
            RestTimerHaptics.fire(fired)
        }
    }

    /// "Set 2" for the next incomplete set of this exercise, else
    /// the next exercise's first incomplete set, else finishing.
    private func nextSetLabel(after set: WorkoutSet, in workout: Workout) -> String {
        guard let workoutExercise = set.workoutExercise else { return "Next set" }
        func incompleteSets(of exercise: WorkoutExercise) -> [WorkoutSet] {
            (exercise.workoutSets ?? [])
                .filter { $0.deletedAt == nil && $0.completedAt == nil }
                .sorted { $0.setIndex < $1.setIndex }
        }
        if let next = incompleteSets(of: workoutExercise)
            .first(where: { $0.setIndex > set.setIndex }) {
            return "Set \(next.setIndex + 1)"
        }
        let ordered = (workout.workoutExercises ?? [])
            .filter { $0.deletedAt == nil }
            .sorted { $0.orderIndex < $1.orderIndex }
        for candidate in ordered
        where candidate.orderIndex > workoutExercise.orderIndex {
            if let first = incompleteSets(of: candidate).first {
                let name = exerciseNameById[candidate.exerciseId]?.name
                    ?? "Next exercise"
                return "\(name) · Set \(first.setIndex + 1)"
            }
        }
        // Completing sets out of order: earlier sets may still be
        // pending after the forward scan finds nothing.
        for candidate in ordered {
            if let first = incompleteSets(of: candidate).first {
                if candidate.id == workoutExercise.id {
                    return "Set \(first.setIndex + 1)"
                }
                let name = exerciseNameById[candidate.exerciseId]?.name
                    ?? "Next exercise"
                return "\(name) · Set \(first.setIndex + 1)"
            }
        }
        return "Finish workout"
    }

    /// Per-exercise options (#34): swap by gym profile, superset
    /// with the next exercise, or leave the superset group.
    private func exerciseOptionsMenu(
        _ workoutExercise: WorkoutExercise, in workout: Workout
    ) -> some View {
        let exercise = exerciseNameById[workoutExercise.exerciseId]
        let next = nextExercise(after: workoutExercise, in: workout)
        let alreadyGroupedTogether = workoutExercise.supersetGroup != nil
            && workoutExercise.supersetGroup == next?.supersetGroup
        let hasCompletedSet = (workoutExercise.workoutSets ?? [])
            .contains { $0.deletedAt == nil && $0.completedAt != nil }
        return Menu {
            if !hasCompletedSet {
                Button {
                    swappingExerciseId = workoutExercise.id
                } label: {
                    Label("Swap exercise", systemImage: "arrow.left.arrow.right")
                }
            }
            if let next, !alreadyGroupedTogether {
                Button {
                    perform {
                        try logger.groupIntoSuperset(
                            workoutExercise, with: next, in: modelContext)
                    }
                } label: {
                    Label("Superset with next exercise", systemImage: "link")
                }
            }
            if workoutExercise.supersetGroup != nil {
                Button {
                    perform {
                        try logger.ungroupSuperset(
                            workoutExercise, in: modelContext)
                    }
                } label: {
                    Label("Remove from superset", systemImage: "link.badge.minus")
                }
            }
        } label: {
            Image(systemName: "ellipsis.circle")
                .font(.system(size: 18, weight: .medium))
                .foregroundStyle(Color.fg)
                .frame(width: 44, height: 44)
        }
        .accessibilityLabel("Options for \(exercise?.name ?? "exercise")")
    }

    private func nextExercise(
        after exercise: WorkoutExercise, in workout: Workout
    ) -> WorkoutExercise? {
        let ordered = (workout.workoutExercises ?? [])
            .filter { $0.deletedAt == nil }
            .sorted { $0.orderIndex < $1.orderIndex }
        guard let index = ordered.firstIndex(where: { $0.id == exercise.id }),
              index + 1 < ordered.count else { return nil }
        return ordered[index + 1]
    }

    // MARK: - Session notes (#34)

    private func notesSection(_ workout: Workout) -> some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 8) {
                Text("Session notes")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                TextField(
                    "How did it feel?", text: notesBinding(workout),
                    axis: .vertical)
                    .font(.toroBody())
                    .foregroundStyle(Color.fg)
                    .focused($notesFocused)
                    .accessibilityLabel("Session notes")
                    .accessibilityIdentifier("session-notes-field")
                Text("Notes save on this phone first and sync to the workout.")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
        }
        .onChange(of: notesFocused) { _, focused in
            if !focused { commitNotes(workout) }
        }
    }

    private func notesBinding(_ workout: Workout) -> Binding<String> {
        Binding(
            get: { notesText ?? workout.notes ?? "" },
            set: { notesText = $0 })
    }

    /// Saves the notes draft if the user typed one; the draft
    /// only exists after the first edit and clears on save, so an
    /// untouched field never overwrites a synced note (#34).
    private func commitNotes(_ workout: Workout) {
        guard let notesText else { return }
        do {
            try logger.setNotes(notesText, on: workout, in: modelContext)
            self.notesText = nil
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    /// Close flushes any notes draft first: dismissing the view
    /// drops the focus-change commit, so save explicitly here and
    /// stay put when the save fails (#34).
    private func closeLogger() {
        if let workout, let notesText {
            do {
                try logger.setNotes(
                    notesText, on: workout, in: modelContext)
                self.notesText = nil
            } catch {
                errorMessage = error.localizedDescription
                return
            }
        }
        dismiss()
    }

    // MARK: - Actions

    private func finish(_ workout: Workout) {
        guard !didFinish else { return }
        endRest()
        do {
            if let notesText {
                try logger.setNotes(
                    notesText, on: workout, in: modelContext)
            }
            let finished = try logger.finishWorkout(workout, in: modelContext)
            didFinish = true
            finishedWorkoutId = finished.id
            // Apple Health export (#63) is a best-effort mirror of
            // the already-saved workout: it runs after the local
            // save, never blocks the finish (the summary shows at
            // once), and its failures (no grant, Health
            // unavailable) stay silent here.
            if let export = HealthKitSync.makeExport(
                workout: finished.dto, telemetry: nil) {
                Task {
                    _ = try? await HealthKitSync.export(
                        export, store: healthKitStore,
                        enabled: healthExportEnabled)
                }
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func discard() {
        guard let workout else { return }
        endRest()
        do {
            try logger.discardWorkout(workout, in: modelContext)
            dismiss()
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func perform(_ action: () throws -> Void) {
        do {
            try action()
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func elapsedText(from start: Date, to now: Date) -> String {
        let seconds = max(0, Int(now.timeIntervalSince(start)))
        let hours = seconds / 3600
        let minutes = (seconds % 3600) / 60
        return hours > 0 ? "\(hours)h \(minutes)m" : "\(minutes)m"
    }
}

/// One set row: number and type up top, previous/target hints, then
/// the actual kg/reps/RIR inputs and the one-tap done check. Every
/// control is at least 44pt tall for one-handed gym use, and all
/// numbers render with monospaced digits (DESIGN.md).
private struct SetRowView: View {
    var set: WorkoutSet
    var previous: PreviousSet?
    var targetSummary: String
    var targetReason: String?
    var logger: WorkoutLogger
    var onError: (String) -> Void
    /// Reports a successful done toggle (set, isDone) so the parent
    /// logger can start/end the rest timer (#36).
    var onCompletionChange: (WorkoutSet, Bool) -> Void
    /// When set (superset rows, #34), shown instead of the bare
    /// set number so interleaved rows stay attributable.
    var rowLabel: String?

    @Environment(\.modelContext) private var modelContext
    @State private var showingTargetReason = false
    @State private var weightText: String
    @State private var repsText: String
    @State private var rirText: String
    @State private var platePresentation: PlateCalculatorPresentation?
    @FocusState private var focusedField: Field?

    private enum Field: Hashable {
        case weight, reps, rir
    }

    init(
        set: WorkoutSet, previous: PreviousSet?, targetSummary: String,
        targetReason: String? = nil,
        logger: WorkoutLogger, onError: @escaping (String) -> Void,
        onCompletionChange: @escaping (WorkoutSet, Bool) -> Void,
        rowLabel: String? = nil
    ) {
        self.set = set
        self.previous = previous
        self.targetSummary = targetSummary
        self.targetReason = targetReason
        self.logger = logger
        self.onError = onError
        self.onCompletionChange = onCompletionChange
        self.rowLabel = rowLabel
        _weightText = State(initialValue: set.weightKg.map(WorkoutLogging.formatWeightKg) ?? "")
        _repsText = State(initialValue: set.reps.map(String.init) ?? "")
        _rirText = State(initialValue: set.rir.map(WorkoutLogging.formatRIR) ?? "")
    }

    private var isDone: Bool { self.set.completedAt != nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text(rowLabel ?? "\(set.setIndex + 1)")
                    .font(.toroHeading())
                    .monospacedDigit()
                    .foregroundStyle(Color.fg)
                    .frame(
                        width: rowLabel == nil ? 36 : 150,
                        alignment: .leading)
                    .lineLimit(1)

                setTypeMenu

                Spacer()

                Button(role: .destructive) {
                    perform { try logger.removeSet(set, in: modelContext) }
                } label: {
                    Image(systemName: "trash")
                        .font(.system(size: 15, weight: .medium))
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel("Remove set \(set.setIndex + 1)")

                Button {
                    perform {
                        try logger.toggleDone(set, in: modelContext)
                        onCompletionChange(set, set.completedAt != nil)
                    }
                } label: {
                    Image(systemName: isDone ? "checkmark.circle.fill" : "circle")
                        .font(.system(size: 28, weight: .medium))
                        .foregroundStyle(isDone ? Color.ok : Color.muted)
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel(isDone ? "Undo set done" : "Mark set done")
                .accessibilityValue("Set \(set.setIndex + 1)")
            }

            HStack(alignment: .top, spacing: 12) {
                hintCell(
                    label: "Previous",
                    value: WorkoutLogging.previousSummary(
                        weightKg: previous?.weightKg, reps: previous?.reps))
                if targetReason != nil {
                    Button {
                        showingTargetReason = true
                    } label: {
                        hintCell(label: "Target", value: targetSummary)
                    }
                    .accessibilityHint("Shows why this target was suggested")
                } else {
                    hintCell(label: "Target", value: targetSummary)
                }
            }

            // Plate calculator (#35): tapping opens the sheet
            // prefilled with this set's weight.
            Button {
                platePresentation = PlateCalculatorPresentation(
                    targetKg: currentWeightKg)
            } label: {
                Label("Plates", systemImage: "scalemass.fill")
                    .font(.toroBody())
                    .foregroundStyle(Color.fg)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 10)
                    .frame(minHeight: 44)
                    .background(Color.raised, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                    .overlay {
                        RoundedRectangle(cornerRadius: 10, style: .continuous)
                            .strokeBorder(Color.line, lineWidth: 1)
                    }
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Plates for set \(set.setIndex + 1)")
            .accessibilityIdentifier("plate-calculator-button")

            HStack(spacing: 8) {
                numberField(
                    label: "KG", text: $weightText, keyboard: .decimalPad,
                    field: .weight, identifier: "set-weight-field")
                numberField(
                    label: "REPS", text: $repsText, keyboard: .numberPad,
                    field: .reps, identifier: "set-reps-field")
                numberField(
                    label: "RIR", text: $rirText, keyboard: .decimalPad,
                    field: .rir, identifier: "set-rir-field")
            }
        }
        .padding(10)
        .background(
            isDone ? Color.raised : Color.clear,
            in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .alert("Target", isPresented: $showingTargetReason) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(targetReason ?? "")
        }
        .onChange(of: set.workoutExercise?.exerciseId) { _, _ in
            // A swap changed the parent exercise and cleared the
            // model actuals; drop the stale drafts so they cannot
            // re-commit as the replacement's numbers (#34).
            weightText = set.weightKg.map(WorkoutLogging.formatWeightKg) ?? ""
            repsText = set.reps.map(String.init) ?? ""
            rirText = set.rir.map(WorkoutLogging.formatRIR) ?? ""
        }
        .onChange(of: weightText) { _, newValue in commitWeight(newValue) }
        .onChange(of: repsText) { _, newValue in commitReps(newValue) }
        .onChange(of: rirText) { _, newValue in commitRIR(newValue) }
        .toolbar {
            ToolbarItemGroup(placement: .keyboard) {
                Spacer()
                Button("Done") { focusedField = nil }
            }
        }
        .sheet(item: $platePresentation) { presentation in
            PlateCalculatorView(presentation: presentation)
        }
    }

    /// Weight the plate sheet starts from: the typed actual first,
    /// then the saved set weight, then previous performance.
    private var currentWeightKg: Double? {
        let typed = weightText.trimmingCharacters(in: .whitespaces)
        if let value = Double(typed.replacingOccurrences(of: ",", with: ".")),
           value > 0 {
            return value
        }
        return set.weightKg ?? previous?.weightKg
    }

    private var setTypeMenu: some View {
        Menu {
            ForEach(SetType.allCases, id: \.self) { type in
                Button {
                    perform { try logger.setType(type, on: set, in: modelContext) }
                } label: {
                    if type == set.setType {
                        Label(type.label, systemImage: "checkmark")
                    } else {
                        Text(type.label)
                    }
                }
            }
        } label: {
            HStack(spacing: 4) {
                Text(set.setType.shortLabel)
                Image(systemName: "chevron.up.chevron.down")
                    .font(.system(size: 10, weight: .semibold))
            }
            .font(.toroCaption())
            .foregroundStyle(Color.fg)
            .padding(.horizontal, 12)
            .frame(minHeight: 44)
            .background(Color.raised, in: Capsule())
            .overlay { Capsule().strokeBorder(Color.line, lineWidth: 1) }
        }
        .accessibilityLabel("Set type, \(set.setType.label)")
    }

    private func hintCell(label: String, value: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label.uppercased())
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
            Text(value)
                .font(.toroBody())
                .monospacedDigit()
                .foregroundStyle(value == "—" ? Color.subtle : Color.fg)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func numberField(
        label: String, text: Binding<String>, keyboard: UIKeyboardType,
        field: Field, identifier: String
    ) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label)
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
            TextField("", text: text)
                .keyboardType(keyboard)
                .multilineTextAlignment(.center)
                .font(.toroBody())
                .monospacedDigit()
                .foregroundStyle(Color.fg)
                .frame(maxWidth: .infinity)
                .frame(minHeight: 44)
                .background(Color.canvas, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .overlay {
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .strokeBorder(Color.line, lineWidth: 1)
                }
                .focused($focusedField, equals: field)
                .accessibilityLabel(label == "KG" ? "Weight in kilograms" : label.capitalized)
                .accessibilityIdentifier(identifier)
        }
        .frame(maxWidth: .infinity)
    }

    // MARK: - Commits (parse tolerantly; invalid input stays uncommitted)

    private func commitWeight(_ raw: String) {
        let text = raw.trimmingCharacters(in: .whitespaces)
        if text.isEmpty {
            if set.weightKg != nil {
                perform { try logger.setWeight(nil, on: set, in: modelContext) }
            }
        } else if let value = Double(text.replacingOccurrences(of: ",", with: ".")),
                  value != set.weightKg {
            perform { try logger.setWeight(value, on: set, in: modelContext) }
        }
    }

    private func commitReps(_ raw: String) {
        let text = raw.trimmingCharacters(in: .whitespaces)
        if text.isEmpty {
            if set.reps != nil {
                perform { try logger.setReps(nil, on: set, in: modelContext) }
            }
        } else if let value = Int(text), value != set.reps {
            perform { try logger.setReps(value, on: set, in: modelContext) }
        }
    }

    private func commitRIR(_ raw: String) {
        let text = raw.trimmingCharacters(in: .whitespaces)
        if text.isEmpty {
            if set.rir != nil {
                perform { try logger.setRIR(nil, on: set, in: modelContext) }
            }
        } else if let value = Double(text.replacingOccurrences(of: ",", with: ".")),
                  value != set.rir {
            perform { try logger.setRIR(value, on: set, in: modelContext) }
        }
    }

    private func perform(_ action: () throws -> Void) {
        do {
            try action()
        } catch {
            onError(error.localizedDescription)
        }
    }
}

/// In-app rest bar (#36): big remaining numeral, ±15 s adjusts, and
/// skip/done. Remaining derives from the timer's `endsAt` on a
/// half-second TimelineView tick (no tick counting), and each tick
/// reports its date up so the parent can fire the 10 s/zero haptics.
private struct RestTimerBar: View {
    var timer: RestTimer
    var nextSetLabel: String
    var onAdjust: (TimeInterval) -> Void
    var onSkip: () -> Void
    var onTick: (Date) -> Void

    var body: some View {
        TimelineView(.periodic(from: timer.startedAt, by: 0.5)) { timeline in
            let remaining = timer.remaining(at: timeline.date)
            let expired = remaining <= 0
            VStack(alignment: .leading, spacing: 10) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(timer.remainingText(at: timeline.date))
                        .font(.toroNumeral())
                        .monospacedDigit()
                        .foregroundStyle(Color.accent)
                        .accessibilityIdentifier("rest-timer-remaining")
                    Text(expired ? "Rest complete" : "to go")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                    Spacer()
                    Text("Next · \(nextSetLabel)")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                        .lineLimit(1)
                }

                HStack(spacing: 8) {
                    Button {
                        onAdjust(-RestTimer.adjustStep)
                    } label: {
                        Text("−15s")
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                            .frame(maxWidth: .infinity)
                            .frame(minHeight: 44)
                            .background(Color.raised, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                            .overlay {
                                RoundedRectangle(cornerRadius: 10, style: .continuous)
                                    .strokeBorder(Color.line, lineWidth: 1)
                            }
                    }
                    .accessibilityLabel("Subtract 15 seconds of rest")
                    .accessibilityIdentifier("rest-timer-minus-15-button")

                    Button {
                        onAdjust(RestTimer.adjustStep)
                    } label: {
                        Text("+15s")
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                            .frame(maxWidth: .infinity)
                            .frame(minHeight: 44)
                            .background(Color.raised, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                            .overlay {
                                RoundedRectangle(cornerRadius: 10, style: .continuous)
                                    .strokeBorder(Color.line, lineWidth: 1)
                            }
                    }
                    .accessibilityLabel("Add 15 seconds of rest")
                    .accessibilityIdentifier("rest-timer-plus-15-button")

                    Button {
                        onSkip()
                    } label: {
                        Text(expired ? "Done" : "Skip")
                            .font(.toroBody())
                            .foregroundStyle(Color.accentFg)
                            .frame(maxWidth: .infinity)
                            .frame(minHeight: 44)
                            .background(Color.accent, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                    }
                    .accessibilityLabel(expired ? "Dismiss finished rest timer" : "Skip rest timer")
                    .accessibilityIdentifier("rest-timer-skip-button")
                }
            }
            .padding(12)
            .background(Color.surface, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay {
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(Color.line, lineWidth: 1)
            }
            .onChange(of: timeline.date) { _, date in
                onTick(date)
            }
        }
    }
}

#Preview {
    let container = try! ToroSchema.makeContainer(inMemory: true) // swiftlint:disable:this force_try
    let context = ModelContext(container)
    let exerciseId = UUID()
    context.insert(Exercise(
        id: exerciseId, name: "Bench Press", primaryMuscle: "Chest",
        isCustom: false, clientUpdatedAt: .now))
    let previousId = UUID()
    let previousExerciseId = UUID()
    let previousWorkout = Workout(
        id: previousId, discipline: .lift, title: "Upper",
        status: .completed, startedAt: .now.addingTimeInterval(-3600),
        endedAt: .now.addingTimeInterval(-2400),
        clientUpdatedAt: .now)
    let previousExercise = WorkoutExercise(
        id: previousExerciseId, workoutId: previousId, exerciseId: exerciseId,
        orderIndex: 0, targetRepMin: 6, targetRepMax: 8, targetRir: 2,
        clientUpdatedAt: .now)
    previousExercise.workout = previousWorkout
    let previousSet = WorkoutSet(
        id: UUID(), workoutExerciseId: previousExerciseId, setIndex: 0,
        setType: .working, weightKg: 60, reps: 8, rir: 2,
        completedAt: .now.addingTimeInterval(-3000), clientUpdatedAt: .now)
    previousSet.workoutExercise = previousExercise
    previousExercise.workoutSets = [previousSet]
    previousWorkout.workoutExercises = [previousExercise]
    context.insert(previousWorkout)
    context.insert(previousExercise)
    context.insert(previousSet)

    let logger = WorkoutLogger()
    let workout = try! logger.startEmptyWorkout(in: context) // swiftlint:disable:this force_try
    let exercise = try! context.fetch(FetchDescriptor<Exercise>()).first! // swiftlint:disable:this force_unwrapping
    _ = try! logger.addExercise(exercise, to: workout, in: context) // swiftlint:disable:this force_try

    return WorkoutLoggerView(workoutId: workout.id, logger: logger)
        .environment(FeedbackContext())
        .environment(SyncEngine(container: container, apiProvider: { nil }))
        .environment(HealthKitHealthStore())
        .environment(\.colorScheme, .dark)
        .modelContainer(container)
}
