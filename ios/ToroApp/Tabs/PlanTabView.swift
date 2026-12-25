import SwiftData
import SwiftUI
import ToroKit

/// Plan tab: planned runs (#44) and lifts in scheduled order. A run
/// opens the structured run viewer, a lift shows its exercises and
/// can be started; the + button builds a new run.
struct PlanTabView: View {
    @Query(sort: \Workout.scheduledDate) private var workouts: [Workout]
    @Environment(\.modelContext) private var modelContext
    @Environment(SyncEngine.self) private var syncEngine
    @State private var showingBuilder = false
    @State private var logger = WorkoutLogger()
    @State private var openedLift: OpenedLift?
    /// Presented once the lift's sheet has closed.
    @State private var liftToLog: OpenedLift?
    @State private var loggedLift: OpenedLift?
    @State private var errorMessage: String?

    /// A lift already started is on Today as "in progress", not here.
    private var planned: [WorkoutDTO] {
        workouts
            .filter {
                ($0.discipline == .run || ($0.discipline == .lift && $0.startedAt == nil))
                    && $0.status == .planned && $0.deletedAt == nil
            }
            .sorted {
                ($0.scheduledDay ?? CalendarDay(year: 9999, month: 12, day: 31))
                    < ($1.scheduledDay ?? CalendarDay(year: 9999, month: 12, day: 31))
            }
            .map(\.dto)
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Plan")
                            .font(.toroTitle())
                            .foregroundStyle(Color.fg)
                        Text("Calendar")
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                    }

                    if planned.isEmpty {
                        ToroEmptyState(
                            systemImage: "calendar",
                            title: "No workouts planned yet",
                            message: "Planned workouts will appear here once you build your first training block."
                        )
                    } else {
                        ToroCard {
                            VStack(alignment: .leading, spacing: 8) {
                                Text("Coming up")
                                    .font(.toroHeading())
                                    .foregroundStyle(Color.fg)
                                ForEach(planned, id: \.id) { workout in
                                    row(workout)
                                }
                            }
                        }
                    }
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .background(Color.canvas)
            .toolbar {
                ToolbarItem(placement: .primaryAction) {
                    Button {
                        showingBuilder = true
                    } label: {
                        Label("New run", systemImage: "plus")
                    }
                }
            }
            .navigationDestination(for: UUID.self) { id in
                RunWorkoutDetailView(workoutID: id)
            }
            .fullScreenCover(isPresented: $showingBuilder) {
                RunBuilderView(existing: nil)
            }
            .sheet(item: $openedLift, onDismiss: {
                loggedLift = liftToLog
                liftToLog = nil
            }) { lift in
                if let workout = workouts.first(where: { $0.id == lift.id }) {
                    PlannedLiftSheet(workout: workout) { start(workout) }
                }
            }
            .fullScreenCover(item: $loggedLift) { lift in
                WorkoutLoggerView(workoutId: lift.id, logger: logger)
            }
            .alert("Could not start", isPresented: Binding(
                get: { errorMessage != nil },
                set: { if !$0 { errorMessage = nil } })
            ) {
                Button("OK", role: .cancel) { errorMessage = nil }
            } message: {
                Text(errorMessage ?? "")
            }
            .onAppear { logger.attach(syncEngine: syncEngine) }
        }
        .background(Color.canvas)
        .feedbackScreen("Plan")
    }

    @ViewBuilder
    private func row(_ workout: WorkoutDTO) -> some View {
        Group {
            if workout.discipline == .run {
                NavigationLink(value: workout.id) { PlannedWorkoutRow(workout: workout) }
            } else {
                Button { openedLift = OpenedLift(id: workout.id) } label: {
                    PlannedWorkoutRow(workout: workout)
                }
            }
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("plan-workout-\(workout.id.uuidString)")
    }

    private func start(_ workout: Workout) {
        do {
            _ = try logger.startPlannedWorkout(workout, in: modelContext)
            liftToLog = OpenedLift(id: workout.id)
        } catch {
            errorMessage = error.localizedDescription
        }
        openedLift = nil
    }
}

private struct OpenedLift: Identifiable {
    let id: UUID
}

#Preview {
    // swiftlint:disable:next force_try
    PlanTabView()
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        ))
        .environment(FeedbackContext())
        .modelContainer(try! ToroSchema.makeContainer(inMemory: true))
        .environment(\.colorScheme, .dark)
}
