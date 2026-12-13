import SwiftData
import SwiftUI
import ToroKit

@main
struct ToroApp: App {
    @StateObject private var settingsStore = ServerSettingsStore()
    @State private var syncEngine: SyncEngine
    // Screens register their name (and active workout) here so a
    // feedback report captures where it was written (#53).
    @State private var feedbackContext: FeedbackContext
    let modelContainer: ModelContainer

    init() {
        let container: ModelContainer
        do {
            container = try ToroSchema.makeContainer()
        } catch {
            // The in-memory fallback keeps the app launchable if the
            // on-disk store cannot be opened; local data is then
            // ephemeral for that launch.
            // swiftlint:disable:next force_try
            container = try! ToroSchema.makeContainer(inMemory: true)
        }
        modelContainer = container

        // The engine reads its client from the saved server
        // settings on every sync, so editing the server URL or
        // token in Settings takes effect without recreating it.
        let store = _settingsStore.wrappedValue
        let engine = SyncEngine(
            container: container,
            apiProvider: { (try? store.makeClient()) ?? nil }
        )
        _syncEngine = State(initialValue: engine)
        _feedbackContext = State(initialValue: FeedbackContext())

        // BGTaskScheduler requires registration before launch
        // completes; App.init is that point.
        SyncBackgroundTask.register(engine: engine)
    }

    var body: some Scene {
        WindowGroup {
            // Obsidian Ember is dark-first: pin the dark appearance so the
            // adaptive tokens always resolve to their dark values.
            ContentView()
                .environmentObject(settingsStore)
                .preferredColorScheme(.dark)
                .environment(syncEngine)
                .environment(feedbackContext)
        }
        .modelContainer(modelContainer)
    }
}
