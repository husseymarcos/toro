import SwiftUI
import ToroKit

/// Plan tab: the unified calendar of planned workouts. Shell only for now —
/// the calendar and training blocks land in their own tickets.
struct PlanTabView: View {
    var body: some View {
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

                ToroEmptyState(
                    systemImage: "calendar",
                    title: "No workouts planned yet",
                    message: "Planned workouts will appear here once you build your first training block."
                )
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .background(Color.canvas)
        .feedbackScreen("Plan")
    }
}

#Preview {
    PlanTabView()
        .environment(FeedbackContext())
        .environment(\.colorScheme, .dark)
}
