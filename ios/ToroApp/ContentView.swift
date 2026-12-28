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

/// Payload for the feedback sheet (#53): the screenshot rides with
/// the presentation, so the sheet is built from it on the first
/// present. Reading a separate `@State` set in the same turn as
/// `isPresented` flipped arrives stale (`nil`) — see
/// docs/ios-testing.md.
private struct FeedbackPresentation: Identifiable {
    let id = UUID()
    let screenshotData: Data?
}

/// Root tab shell: Today, Plan, Progress and Settings, ember-tinted over
/// the Obsidian Ember canvas. Each tab currently shows an empty state.
///
/// Sync (#29): the engine starts watching connectivity with the
/// shell, and every return to the foreground triggers a sync.
/// Active runs (#45) are presented modally by their entry screens;
/// the recorder, speaker, and Live Activity live inside the
/// per-run `RunSession`, so no run state belongs to the shell.
struct ContentView: View {
    @Environment(SyncEngine.self) private var syncEngine
    @Environment(\.scenePhase) private var scenePhase
    @State private var selection: AppTab = .today
    /// Today's root carries the feedback button in its header, so the
    /// floating one would only cover the trail there.
    @State private var todayAtRoot = true
    // Feedback quick capture (#53): persistent button below, plus an
    // optional shake (Settings toggle) — both open the same sheet.
    @AppStorage("feedback.shakeEnabled") private var shakeToFeedback = true
    @State private var feedbackPresentation: FeedbackPresentation?
    // Simulator GPX run (#45): `--simulate-gpx-run` presents the
    // scripted interval run full-screen, like `--seed-demo-run`.
    @State private var showingSimulation = ProcessInfo.processInfo.arguments
        .contains("--simulate-gpx-run")

    var body: some View {
        TabView(selection: $selection) {
            Tab(AppTab.today.title, systemImage: AppTab.today.systemImage, value: .today) {
                TodayTabView(isAtRoot: $todayAtRoot)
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
        .overlay {
            if selection != .today || !todayAtRoot {
                feedbackButton
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomTrailing)
                    // Stay put behind the keyboard instead of riding
                    // up over the field being typed in.
                    .ignoresSafeArea(.keyboard)
            }
        }
        .background {
            if shakeToFeedback {
                ShakeDetector { presentFeedback() }
                    .frame(width: 1, height: 1)
            }
        }
        .sheet(item: $feedbackPresentation) { presentation in
            FeedbackSheetView(screenshotData: presentation.screenshotData)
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
        .fullScreenCover(isPresented: $showingSimulation) {
            if let simulation = RunSimulation.make() {
                ActiveRunView(
                    workout: simulation.workout,
                    simulationSamples: simulation.samples)
            }
        }
    }

    /// Persistent quick-capture affordance (#53), floating above the
    /// tab bar on every screen except Today's root.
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
        guard feedbackPresentation == nil else { return }
        feedbackPresentation = FeedbackPresentation(
            screenshotData: ScreenshotCapture.captureJPEGData())
    }
}

#Preview {
    ContentView()
        .environmentObject(ServerSettingsStore(tokenStore: InMemoryTokenStore()))
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        ))
        .environment(AppleHealth(store: HealthKitHealthStore()))
        .environment(FeedbackContext())
        .environment(\.colorScheme, .dark)
}
