import SwiftUI
import ToroKit

/// Progress tab: training volume, mileage and load trends. Shell only for
/// now — analytics land with the logger and sync tickets.
struct ProgressTabView: View {
    var body: some View {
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

                ToroEmptyState(
                    systemImage: "chart.bar.fill",
                    title: "No progress yet",
                    message: "Finish a workout and your volume, mileage and load trends will land here."
                )
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .background(Color.canvas)
        .feedbackScreen("Progress")
    }
}

#Preview {
    ProgressTabView()
        .environment(FeedbackContext())
        .environment(\.colorScheme, .dark)
}
