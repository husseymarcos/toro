import SwiftUI
import ToroKit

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
///
/// Sync (#29): the engine starts watching connectivity with the
/// shell, and every return to the foreground triggers a sync.
struct ContentView: View {
    @Environment(SyncEngine.self) private var syncEngine
    @Environment(\.scenePhase) private var scenePhase
    @State private var selection: AppTab = .today
    // Owned here so a recording survives tab switches (#41 GPS recorder).
    // The voice coach speaker (#42) lives here too, so recorder resets
    // stop any cue still speaking. The run Live Activity session (#43)
    // lives here so recorder resets reattach it to the new recorder;
    // structured steps arrive with #44/#45, until then runs are free-form.
    @State private var recorder = RunRecorder()
    @State private var speaker = VoiceCoachSpeaker()
    // Feedback quick capture (#53): persistent button below, plus an
    // optional shake (Settings toggle) — both open the same sheet.
    @AppStorage("feedback.shakeEnabled") private var shakeToFeedback = true
    @State private var showingFeedback = false
    @State private var feedbackScreenshotData: Data?
    @State private var session = RunLiveActivitySession<ActivityKitRunActivityBackend>(
        controller: RunLiveActivityController<ActivityKitRunActivityBackend>())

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
        .overlay(alignment: .bottomTrailing) {
            feedbackButton
        }
        .background {
            if shakeToFeedback {
                ShakeDetector { presentFeedback() }
                    .frame(width: 1, height: 1)
            }
        }
        .sheet(isPresented: $showingFeedback, onDismiss: {
            feedbackScreenshotData = nil
        }) {
            FeedbackSheetView(screenshotData: feedbackScreenshotData)
                .presentationDetents([.large])
        }
        .onReceive(
            NotificationCenter.default.publisher(for: .toroSendFeedback)
        ) { _ in
            presentFeedback()
        }
        .task {
            syncEngine.start()
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active {
                Task { await syncEngine.syncNow() }
            }
        }
        .onAppear { session.attach(to: recorder) }
        .onChange(of: ObjectIdentifier(recorder)) { _, _ in
            session.attach(to: recorder)
        }
    }

    /// Persistent quick-capture affordance (#53), floating above the
    /// tab bar so it is reachable mid-workout on every tab.
    private var feedbackButton: some View {
        Button {
            presentFeedback()
        } label: {
            Image(systemName: "message.fill")
                .font(.system(size: 20, weight: .semibold))
                .foregroundStyle(Color.accentFg)
                .frame(width: 52, height: 52)
                .background(LinearGradient.glossAccent, in: Circle())
                .overlay {
                    Circle()
                        .strokeBorder(Color.accentFg.opacity(0.18), lineWidth: 1)
                }
                .shadow(color: Color.black.opacity(0.3), radius: 10, x: 0, y: 4)
        }
        .buttonStyle(.plain)
        .padding(.trailing, 16)
        .padding(.bottom, 76)
        .accessibilityLabel("Send feedback")
        .accessibilityIdentifier("feedback-button")
    }

    /// Opens the feedback sheet. The screenshot is captured first,
    /// while the reporting screen is still behind the (not yet
    /// presented) sheet.
    private func presentFeedback() {
        guard !showingFeedback else { return }
        feedbackScreenshotData = ScreenshotCapture.captureJPEGData()
        showingFeedback = true
    }
}

#Preview {
    ContentView()
        .environmentObject(ServerSettingsStore(tokenStore: InMemoryTokenStore()))
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        ))
        .environment(FeedbackContext())
        .environment(\.colorScheme, .dark)
}
