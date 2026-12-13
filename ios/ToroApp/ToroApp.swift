import SwiftData
import SwiftUI
import ToroKit

@main
struct ToroApp: App {
    @StateObject private var settingsStore = ServerSettingsStore()
    let modelContainer: ModelContainer

    init() {
        do {
            modelContainer = try ToroSchema.makeContainer()
        } catch {
            // The in-memory fallback keeps the app launchable if the
            // on-disk store cannot be opened; local data is then
            // ephemeral for that launch.
            // swiftlint:disable:next force_try
            modelContainer = try! ToroSchema.makeContainer(inMemory: true)
        }
    }

    var body: some Scene {
        WindowGroup {
            // Obsidian Ember is dark-first: pin the dark appearance so the
            // adaptive tokens always resolve to their dark values.
            ContentView()
                .environmentObject(settingsStore)
                .preferredColorScheme(.dark)
        }
        .modelContainer(modelContainer)
    }
}
