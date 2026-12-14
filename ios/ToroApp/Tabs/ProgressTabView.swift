import SwiftData
import SwiftUI
import ToroKit

/// Progress tab: training volume, mileage and load trends. Shell only for
/// now — analytics land with the logger and sync tickets. Finished
/// runs (#46) list under "Recent runs" and open their post-run
/// review, rendered from the same local rows.
struct ProgressTabView: View {
    @Query(sort: \Workout.endedAt) private var workouts: [Workout]
    @Query private var telemetries: [EnduranceTelemetry]

    private var recentRuns: [WorkoutDTO] {
        workouts
            .filter {
                $0.discipline == .run && $0.status == .completed && $0.deletedAt == nil
            }
            .sorted {
                ($0.endedAt ?? $0.startedAt ?? .distantPast)
                    > ($1.endedAt ?? $1.startedAt ?? .distantPast)
            }
            .map(\.dto)
    }

    private func distanceText(for workoutID: UUID) -> String? {
        telemetries.first { $0.workoutId == workoutID && $0.deletedAt == nil }?
            .distanceM
            .map { RunActivityFormatting.distanceText(meters: $0) }
    }

    var body: some View {
        NavigationStack {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Progress")
                        .font(.toroTitle())
                        .foregroundStyle(Color.fg)
                    Text("All time")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                }

                ToroCard {
                    VStack(alignment: .leading, spacing: 12) {
                        Text("All time")
                            .font(.toroHeading())
                            .foregroundStyle(Color.fg)
                        HStack(alignment: .top) {
                            StatNumeral(value: "0", label: "Workouts")
                            Spacer()
                            StatNumeral(value: "0", label: "Minutes")
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }

                if recentRuns.isEmpty {
                    ToroEmptyState(
                        systemImage: "chart.bar.fill",
                        title: "No progress yet",
                        message: "Finish a workout and your volume, mileage and load trends will land here."
                    )
                } else {
                    ToroCard {
                        VStack(alignment: .leading, spacing: 8) {
                            Text("Recent runs")
                                .font(.toroHeading())
                                .foregroundStyle(Color.fg)
                            ForEach(recentRuns, id: \.id) { run in
                                NavigationLink(value: run.id) {
                                    HStack(spacing: 12) {
                                        Image(systemName: "figure.run")
                                            .font(.system(size: 20))
                                            .foregroundStyle(Color.accent)
                                        VStack(alignment: .leading, spacing: 2) {
                                            Text(run.title)
                                                .font(.toroHeading())
                                                .foregroundStyle(Color.fg)
                                            let parts = [
                                                run.endedAt.map {
                                                    $0.formatted(.dateTime.month().day())
                                                },
                                                distanceText(for: run.id),
                                            ].compactMap { $0 }
                                            if !parts.isEmpty {
                                                Text(parts.joined(separator: " · "))
                                                    .font(.toroCaption())
                                                    .foregroundStyle(Color.muted)
                                            }
                                        }
                                        Spacer()
                                        Image(systemName: "chevron.right")
                                            .font(.caption2)
                                            .foregroundStyle(Color.subtle)
                                    }
                                    .padding(.vertical, 4)
                                }
                                .buttonStyle(.plain)
                                .accessibilityIdentifier("recent-run-\(run.id.uuidString)")
                            }
                        }
                    }
                }
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .background(Color.canvas)
        .navigationDestination(for: UUID.self) { id in
            RunReviewView(workoutID: id)
        }
        }
        .feedbackScreen("Progress")
    }
}

#Preview {
    ProgressTabView()
        .environment(FeedbackContext())
        .environment(\.colorScheme, .dark)
        .modelContainer(try! ToroSchema.makeContainer(inMemory: true))
}
