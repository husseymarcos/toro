import SwiftData
import SwiftUI
import ToroKit

/// Active workout logger (#33): a thin rendering shell over
/// `WorkoutSession` (ToroKit), which owns the session state this
/// view used to hold — rest-timer lifecycle, notes-draft flushing,
/// derived previous/target data, single-flight finish, and the
/// best-effort Health export. This view only renders the session's
/// observable state and forwards taps and edits to it; every
/// mutation saves on the phone first and queues the workout in the
/// sync outbox (via `WorkoutLogger`), so the whole workout works
/// in airplane mode. Closing without finishing leaves the workout
/// active for resume.
struct WorkoutLoggerView: View {
    let workoutId: UUID
    var logger: WorkoutLogger

    @State private var session: WorkoutSession
    @Environment(\.modelContext) private var modelContext
    @Environment(\.dismiss) private var dismiss
    @Environment(HealthKitHealthStore.self) private var healthKitStore
    @AppStorage("health.exportEnabled") private var healthExportEnabled = false
    @Query private var workouts: [Workout]
    @Query private var allWorkouts: [Workout]
    @Query(sort: \Exercise.name) private var exercises: [Exercise]
    @State private var showingPicker = false
    @State private var showingDiscardConfirm = false
    @State private var swappingExerciseId: UUID?
    @FocusState private var notesFocused: Bool

    init(workoutId: UUID, logger: WorkoutLogger) {
        self.workoutId = workoutId
        self.logger = logger
        _session = State(initialValue: WorkoutSession.makeActive(
            workoutId: workoutId, logger: logger))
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

    /// Hands the session its environment-bound dependencies. The
    /// sync engine was already attached to `logger` by the
    /// presenting tab; context and Health store only exist here.
    private func configureSession() {
        session.configure(modelContext: modelContext)
        session.setHealthExport(
            store: healthKitStore, enabled: healthExportEnabled)
    }

    var body: some View {
        NavigationStack {
            Group {
                if let finishedWorkoutId = session.finishedWorkoutId {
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
                if session.finishedWorkoutId == nil {
                    ToolbarItem(placement: .topBarLeading) {
                        Button("Close") {
                            if session.close(workout) {
                                dismiss()
                            }
                        }
                    }
                }
                if workout != nil, session.finishedWorkoutId == nil {
                    ToolbarItemGroup(placement: .topBarTrailing) {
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
                    if let workout, session.discard(workout) {
                        dismiss()
                    }
                }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text("Sets logged so far will be removed. This cannot be undone.")
            }
            .alert("Could not save", isPresented: errorAlertBinding) {
                Button("OK", role: .cancel) { session.errorMessage = nil }
            } message: {
                Text(session.errorMessage ?? "")
            }
            .navigationDestination(isPresented: $showingPicker) {
                if let workout {
                    ExercisePickerView(workout: workout, session: session) {
                        showingPicker = false
                    }
                }
            }
            .navigationDestination(isPresented: swapBinding) {
                if let workout,
                   let target = (workout.workoutExercises ?? [])
                       .first(where: { $0.id == swappingExerciseId }) {
                    ExerciseSwapView(workoutExercise: target, session: session) {
                        swappingExerciseId = nil
                    }
                }
            }
            .onAppear { configureSession() }
            .onChange(of: healthExportEnabled) { _, enabled in
                session.setHealthExport(store: healthKitStore, enabled: enabled)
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
            get: { session.errorMessage != nil },
            set: { if !$0 { session.errorMessage = nil } })
    }

    // MARK: - Content

    private func loggerContent(_ workout: Workout) -> some View {
        let orderedExercises = session.orderedLiveExercises(in: workout)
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
                    Array(session.renderingUnits(in: workout).enumerated()),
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
                if let restTimer = session.restTimer {
                    RestTimerBar(
                        timer: restTimer,
                        nextSetLabel: session.restNextLabel,
                        onAdjust: { delta in session.adjustRest(by: delta) },
                        onSkip: { session.endRest() },
                        onTick: { date in session.evaluateRestAlerts(at: date) })
                }
                ToroPrimaryButton(title: "Finish workout") {
                    session.finish(workout)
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
        let previous = session.previousSets(
            for: workoutExercise, allWorkouts: allWorkouts)
        // Progression target from cached history (#37): pure
        // on-device computation, so it works in airplane mode.
        let suggestion = session.progressionSuggestion(
            for: workoutExercise,
            allWorkouts: allWorkouts, exercisesByID: exerciseNameById)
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
                        session: session)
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

    /// One merged card for a superset run (#34): member headers up
    /// top (options and remove stay per exercise), then every
    /// member's sets interleaved A1, B1, A2, B2…, then an add-set
    /// button per member. Grouping, stitching, previous sets, and
    /// targets all resolve through the session's cached rules.
    private func supersetSection(
        _ members: [WorkoutExercise], in workout: Workout
    ) -> some View {
        let group = members.first?.supersetGroup ?? ""
        // Rows keep their persisted set identity across inserts:
        // offset identity would let a new set inherit a shifted
        // row's input state (#34).
        let rows = session.supersetRows(members: members, in: workout)
        let previousByExercise = Dictionary(
            members.map { member in
                (member.id, session.previousSets(
                    for: member, allWorkouts: allWorkouts))
            },
            uniquingKeysWith: { first, _ in first })
        let suggestionByExercise = Dictionary(
            members.map { member in
                (member.id, session.progressionSuggestion(
                    for: member,
                    allWorkouts: allWorkouts, exercisesByID: exerciseNameById))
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
                        session: session,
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
            perform { try session.removeExercise(workoutExercise) }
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
            perform { _ = try session.addSet(to: workoutExercise) }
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

    // MARK: - Exercise options (#34)

    /// Per-exercise options: swap by gym profile, superset with
    /// the next exercise, or leave the superset group. Grouping
    /// rules and persistence live in the session.
    private func exerciseOptionsMenu(
        _ workoutExercise: WorkoutExercise, in workout: Workout
    ) -> some View {
        let exercise = exerciseNameById[workoutExercise.exerciseId]
        let next = session.nextExercise(after: workoutExercise, in: workout)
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
                        try session.groupIntoSuperset(workoutExercise, with: next)
                    }
                } label: {
                    Label("Superset with next exercise", systemImage: "link")
                }
            }
            if workoutExercise.supersetGroup != nil {
                Button {
                    perform {
                        try session.ungroupSuperset(workoutExercise)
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
            if !focused { flushNotes(workout) }
        }
    }

    private func notesBinding(_ workout: Workout) -> Binding<String> {
        Binding(
            get: { session.notesDisplayText(for: workout) },
            set: { session.updateNotesDraft($0) })
    }

    /// Focus loss flushes the draft through the session; a failed
    /// save surfaces in the shared alert and keeps the draft.
    private func flushNotes(_ workout: Workout) {
        do {
            try session.flushNotes(on: workout)
        } catch {
            session.errorMessage = error.localizedDescription
        }
    }

    // MARK: - Helpers

    private func perform(_ action: () throws -> Void) {
        do {
            try action()
        } catch {
            session.errorMessage = error.localizedDescription
        }
    }

    private func elapsedText(from start: Date, to now: Date) -> String {
        let seconds = max(0, Int(now.timeIntervalSince(start)))
        let hours = seconds / 3600
        let minutes = (seconds % 3600) / 60
        return hours > 0 ? "\(hours)h \(minutes)m" : "\(minutes)m"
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
