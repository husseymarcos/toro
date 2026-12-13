import SwiftUI
import ToroKit

/// Today tab: what is on the board for today. Shell only for now — the
/// readiness check-in and workout logger land in their own tickets. The
/// #41 GPS recorder controls live here until the pocket-run screen lands,
/// and the #79 padel match logger opens from here.
struct TodayTabView: View {
    @ObservedObject var recorder: RunRecorder
    var speaker: VoiceCoachSpeaker
    var onNewRun: () -> Void
    @State private var showingPadelLog = false
    var body: some View {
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

                ToroCard {
                    RunRecorderView(recorder: recorder, speaker: speaker, onNewRun: onNewRun)
                        .frame(maxWidth: .infinity)
                }

                ToroEmptyState(
                    systemImage: "sun.max.fill",
                    title: "Nothing scheduled today",
                    message: "When you plan a workout it will show up here, ready to log."
                )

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
        .feedbackScreen("Today")
        .sheet(isPresented: $showingPadelLog) {
            PadelMatchLogView()
        }
    }
}

#Preview {
    @Previewable @State var recorder = RunRecorder()
    @Previewable @State var speaker = VoiceCoachSpeaker()
    TodayTabView(recorder: recorder, speaker: speaker) {
        speaker.stop()
        recorder = RunRecorder()
    }
    .environment(FeedbackContext())
    .environment(\.colorScheme, .dark)
}
