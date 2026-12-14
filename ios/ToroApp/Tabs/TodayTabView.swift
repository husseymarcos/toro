import SwiftData
import SwiftUI
import ToroKit

/// Today tab: what is on the board for today. The readiness
/// check-in card (#30) leads; planned runs scheduled for today
/// (#44) open the structured run viewer, a free run opens the
/// active-run screen (#45), and the #79 padel match logger
/// opens from here.
struct TodayTabView: View {
    @Query(sort: \Workout.scheduledDate) private var workouts: [Workout]
    @State private var showingBuilder = false
    @State private var showingPadelLog = false
    @State private var showingFreeRun = false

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

                    ToroCard {
                        VStack(alignment: .leading, spacing: 12) {
                            Text("This week")
                                .font(.toroHeading())
                                .foregroundStyle(Color.fg)
                            HStack(alignment: .top) {
                                StatNumeral(value: "0", label: "Workouts")
                                Spacer()
                                StatNumeral(value: "0", label: "Runs")
                                Spacer()
                                StatNumeral(value: "0", label: "Minutes")
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    }

                    if todaysRuns.isEmpty {
                        ToroEmptyState(
                            systemImage: "sun.max.fill",
                            title: "Nothing scheduled today",
                            message: "When you plan a workout it will show up here, ready to log."
                        )
                    } else {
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

                    ToroPrimaryButton(title: "Log a workout") {
                        // Logging lands with the workout logger ticket.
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
            .fullScreenCover(isPresented: $showingBuilder) {
                RunBuilderView(existing: nil)
            }
            .sheet(isPresented: $showingPadelLog) {
                PadelMatchLogView()
            }
            .fullScreenCover(isPresented: $showingFreeRun) {
                ActiveRunView(workout: nil)
            }
        }
        .background(Color.canvas)
        .feedbackScreen("Today")
    }
}

#Preview {
    TodayTabView()
    .environment(FeedbackContext())
    .environment(SyncEngine(
        container: try! ToroSchema.makeContainer(inMemory: true),
        apiProvider: { nil }
    ))
    // swiftlint:disable:next force_try
    .modelContainer(try! ToroSchema.makeContainer(inMemory: true))
    .environment(\.colorScheme, .dark)
}
