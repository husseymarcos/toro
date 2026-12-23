import SwiftData
import SwiftUI
import ToroKit

/// Presented-workout wrapper so the logger can use `fullScreenCover`.
private struct WorkoutCover: Identifiable {
    var workout: Workout
    var id: UUID { workout.id }
}

/// Today tab: what is on the board for today, plus the workout
/// logger entry points (#33). The readiness check-in card (#30)
/// leads; a started-but-unfinished lift shows a resume card
/// (killing the app mid-workout lands back here); planned lifts
/// for today can be started in place; and an empty workout can
/// be started from scratch. Planned runs scheduled for today
/// (#44) open the structured run viewer, a free run opens the
/// active-run screen (#45), and the #79 padel match logger
/// opens from here.
struct TodayTabView: View {
    @Query(sort: \Workout.scheduledDate) private var workouts: [Workout]
    @State private var showingBuilder = false
    @State private var showingPadelLog = false
    @State private var showingFreeRun = false
    @Environment(\.modelContext) private var modelContext
    @Environment(SyncEngine.self) private var syncEngine
    @State private var logger = WorkoutLogger()
    @State private var presentedWorkout: WorkoutCover?
    @State private var errorMessage: String?

    private var liveWorkouts: [Workout] {
        workouts.filter { $0.deletedAt == nil }
    }

    private var activeWorkout: Workout? {
        guard let active = WorkoutLogging.activeWorkout(
            in: liveWorkouts.map { $0.dto })
        else { return nil }
        return liveWorkouts.first { $0.id == active.id }
    }

    private var plannedToday: [Workout] {
        let today = CalendarDay(date: .now)
        return liveWorkouts
            .filter {
                $0.discipline == .lift && $0.status == .planned
                    && $0.startedAt == nil && $0.scheduledDay == today
            }
            .sorted { $0.title < $1.title }
    }

    private var completedThisWeek: [Workout] {
        guard let interval = Calendar.current.dateInterval(
            of: .weekOfYear, for: .now)
        else { return [] }
        return liveWorkouts.filter {
            $0.status == .completed
                && $0.endedAt.map { interval.contains($0) } == true
        }
    }

    /// Runs finished today (#46): they leave the planned list the
    /// moment they save, so they get their own card the same day —
    /// tapping one opens the post-run review via the detail route.
    private var completedTodayRuns: [WorkoutDTO] {
        let today = CalendarDay(date: Date())
        return workouts
            .filter {
                $0.discipline == .run && $0.status == .completed
                    && $0.deletedAt == nil
                    // The day it actually happened wins: a run
                    // completed early must not reappear on its
                    // originally scheduled date.
                    && (($0.endedAt.map { CalendarDay(date: $0) } ?? $0.scheduledDay) == today)
            }
            .map(\.dto)
    }

    private var todaysRuns: [WorkoutDTO] {
        let today = CalendarDay(date: Date())
        return workouts
            .filter {
                $0.discipline == .run && $0.status == .planned
                    && $0.deletedAt == nil && $0.scheduledDay == today
            }
            .map(\.dto)
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Today")
                            .font(.toroTitle())
                            .foregroundStyle(Color.fg)
                        Text(Date.now, format: .dateTime.weekday(.wide).month(.wide).day())
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                    }

                    ReadinessCheckinCard()

                    StepsCard()

                    ToroCard {
                        VStack(alignment: .leading, spacing: 12) {
                            Text("This week")
                                .font(.toroHeading())
                                .foregroundStyle(Color.fg)
                            HStack(alignment: .top) {
                                StatNumeral(
                                    value: "\(completedThisWeek.count)", label: "Workouts")
                                Spacer()
                                StatNumeral(
                                    value: "\(completedThisWeek.filter { $0.discipline == .run }.count)",
                                    label: "Runs")
                                Spacer()
                                let minutes = completedThisWeek.reduce(0) {
                                    $0 + ($1.durationSec ?? 0)
                                } / 60
                                StatNumeral(value: "\(minutes)", label: "Minutes")
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    }

                    if let activeWorkout {
                        resumeCard(activeWorkout)
                    }

                    ForEach(plannedToday) { workout in
                        plannedCard(workout)
                    }

                    if !todaysRuns.isEmpty {
                        todaysRunsSection
                    }

                    if !completedTodayRuns.isEmpty {
                        ToroCard {
                            VStack(alignment: .leading, spacing: 8) {
                                Text("Completed today")
                                    .font(.toroHeading())
                                    .foregroundStyle(Color.fg)
                                ForEach(completedTodayRuns, id: \.id) { run in
                                    NavigationLink(value: run.id) {
                                        PlannedRunRow(workout: run)
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                        }
                    }

                    ToroCard {
                        VStack(alignment: .leading, spacing: 12) {
                            Text("Free run")
                                .font(.toroHeading())
                                .foregroundStyle(Color.fg)
                            Text("Start recording without a planned workout. Steps, voice cues, and the Live Activity work the same.")
                                .font(.toroCaption())
                                .foregroundStyle(Color.muted)
                            Button("Start a free run") { showingFreeRun = true }
                                .buttonStyle(.borderedProminent)
                        }
                    }

                    if activeWorkout == nil, plannedToday.isEmpty, todaysRuns.isEmpty {
                        ToroEmptyState(
                            systemImage: "sun.max.fill",
                            title: "Nothing scheduled today",
                            message: "When you plan a workout it will show up here, ready to log."
                        )
                    }

                    if activeWorkout == nil {
                        ToroPrimaryButton(title: "Start empty workout") {
                            startEmptyWorkout()
                        }
                        .accessibilityIdentifier("start-empty-workout-button")
                    }

                    ToroPrimaryButton(title: "Log padel match") {
                        showingPadelLog = true
                    }
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .background(Color.canvas)
            .navigationDestination(for: UUID.self) { id in
                RunWorkoutDetailView(workoutID: id)
            }
            .sheet(isPresented: $showingPadelLog) {
                PadelMatchLogView()
            }
            .fullScreenCover(isPresented: $showingFreeRun) {
                ActiveRunView(workout: nil)
            }
            .onAppear { logger.attach(syncEngine: syncEngine) }
            .fullScreenCover(item: $presentedWorkout) { cover in
                WorkoutLoggerView(workoutId: cover.workout.id, logger: logger)
            }
            .alert("Could not save", isPresented: errorAlertBinding) {
                Button("OK", role: .cancel) { errorMessage = nil }
            } message: {
                Text(errorMessage ?? "")
            }
        }
        .feedbackScreen("Today")
    }

    private var errorAlertBinding: Binding<Bool> {
        Binding(
            get: { errorMessage != nil },
            set: { if !$0 { errorMessage = nil } })
    }

    // MARK: - Today's runs (#44)

    private var todaysRunsSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            ToroCard {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Today's runs")
                        .font(.toroHeading())
                        .foregroundStyle(Color.fg)
                    ForEach(todaysRuns, id: \.id) { run in
                        NavigationLink(value: run.id) {
                            PlannedRunRow(workout: run)
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            Button {
                showingBuilder = true
            } label: {
                Label("Build a run", systemImage: "figure.run")
                    .font(.toroHeading())
                    .foregroundStyle(Color.accent)
            }
        }
        .fullScreenCover(isPresented: $showingBuilder) {
            RunBuilderView(existing: nil)
        }
    }

    // MARK: - Workout cards

    private func resumeCard(_ workout: Workout) -> some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 12) {
                Text("In progress")
                    .font(.toroLabel())
                    .foregroundStyle(Color.accent)
                Text(workout.title)
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                if let startedAt = workout.startedAt {
                    Text("Started \(startedAt, format: .dateTime.hour().minute()) · tap Resume to keep logging")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                }
                ToroPrimaryButton(title: "Resume workout") {
                    presentedWorkout = WorkoutCover(workout: workout)
                }
                .accessibilityIdentifier("resume-workout-button")
            }
        }
    }

    private func plannedCard(_ workout: Workout) -> some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 12) {
                Text(workout.title)
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                let exerciseCount = (workout.workoutExercises ?? [])
                    .filter { $0.deletedAt == nil }.count
                Text(exerciseCount == 0
                    ? "Planned lift"
                    : "Planned lift · \(exerciseCount) exercises")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
                ToroPrimaryButton(title: "Start workout") {
                    startPlanned(workout)
                }
                .accessibilityIdentifier("start-workout-button")
            }
        }
    }

    // MARK: - Actions

    private func startPlanned(_ workout: Workout) {
        do {
            _ = try logger.startPlannedWorkout(workout, in: modelContext)
            presentedWorkout = WorkoutCover(workout: workout)
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func startEmptyWorkout() {
        do {
            let workout = try logger.startEmptyWorkout(in: modelContext)
            presentedWorkout = WorkoutCover(workout: workout)
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

#Preview {
    TodayTabView()
    .environment(HealthKitHealthStore())
    .environment(FeedbackContext())
    .environment(SyncEngine(
        container: try! ToroSchema.makeContainer(inMemory: true),
        apiProvider: { nil }
    ))
    // swiftlint:disable:next force_try
    .modelContainer(try! ToroSchema.makeContainer(inMemory: true))
    .environment(\.colorScheme, .dark)
}
