import SwiftUI

/// The four top-level destinations, in tab-bar order.
enum AppTab: CaseIterable {
    case today
    case plan
    case progress
    case settings

    var title: String {
        switch self {
        case .today: "Today"
        case .plan: "Plan"
        case .progress: "Progress"
        case .settings: "Settings"
        }
    }

    var systemImage: String {
        switch self {
        case .today: "house.fill"
        case .plan: "calendar"
        case .progress: "chart.bar.fill"
        case .settings: "gearshape.fill"
        }
    }
}

/// Root tab shell: Today, Plan, Progress and Settings, ember-tinted over
/// the Obsidian Ember canvas. Each tab currently shows an empty state.
struct ContentView: View {
    @State private var selection: AppTab = .today
    // Owned here so a recording survives tab switches (#41 GPS recorder).
    // The voice coach speaker (#42) lives here too, so recorder resets
    // stop any cue still speaking.
    @State private var recorder = RunRecorder()
    @State private var speaker = VoiceCoachSpeaker()

    var body: some View {
        TabView(selection: $selection) {
            Tab(AppTab.today.title, systemImage: AppTab.today.systemImage, value: .today) {
                TodayTabView(recorder: recorder, speaker: speaker) {
                    speaker.stop()
                    recorder = RunRecorder()
                }
            }
            Tab(AppTab.plan.title, systemImage: AppTab.plan.systemImage, value: .plan) {
                PlanTabView()
            }
            Tab(AppTab.progress.title, systemImage: AppTab.progress.systemImage, value: .progress) {
                ProgressTabView()
            }
            Tab(AppTab.settings.title, systemImage: AppTab.settings.systemImage, value: .settings) {
                SettingsTabView()
            }
        }
        .tint(Color.accent)
        .toolbarBackground(Color.surface, for: .tabBar)
        .toolbarBackground(.visible, for: .tabBar)
    }
}

#Preview {
    ContentView()
        .environment(\.colorScheme, .dark)
}
