import SwiftData
import SwiftUI
import ToroKit

/// Plan tab: the unified calendar of planned workouts. Planned
/// runs (#44) list here in scheduled order and open the structured
/// run viewer; the + button builds a new run.
struct PlanTabView: View {
    @Query(sort: \Workout.scheduledDate) private var workouts: [Workout]
    @State private var showingBuilder = false

    private var plannedRuns: [WorkoutDTO] {
        workouts
            .filter {
                $0.discipline == .run && $0.status == .planned && $0.deletedAt == nil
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

                    if plannedRuns.isEmpty {
                        ToroEmptyState(
                            systemImage: "calendar",
                            title: "No workouts planned yet",
                            message: "Planned workouts will appear here once you build your first training block."
                        )
                    } else {
                        ToroCard {
                            VStack(alignment: .leading, spacing: 8) {
                                Text("Planned runs")
                                    .font(.toroHeading())
                                    .foregroundStyle(Color.fg)
                                ForEach(plannedRuns, id: \.id) { run in
                                    NavigationLink(value: run.id) {
                                        PlannedRunRow(workout: run)
                                    }
                                    .buttonStyle(.plain)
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
        }
        .background(Color.canvas)
        .feedbackScreen("Plan")
    }
}

#Preview {
    // swiftlint:disable:next force_try
    PlanTabView()
        .environment(FeedbackContext())
        .modelContainer(try! ToroSchema.makeContainer(inMemory: true))
        .environment(\.colorScheme, .dark)
}
