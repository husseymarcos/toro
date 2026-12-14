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

        // UI-test seeding (#44 screenshots): `--seed-demo-run` puts
        // one planned interval run in the store so the viewer and
        // builder screenshots have real content. Never set in
        // normal launches.
        if ProcessInfo.processInfo.arguments.contains("--seed-demo-run") {
            seedDemoRunIfNeeded(container: container)
        }
    }

    private func seedDemoRunIfNeeded(container: ModelContainer) {
        guard let demoID = UUID(uuidString: "00000000-0000-4000-8000-000000000044") else {
            return
        }
        let context = ModelContext(container)
        let existing = try? context.fetch(FetchDescriptor<Workout>(
            predicate: #Predicate { $0.id == demoID }
        )).first
        guard existing == nil else { return }

        var builder = RunBuilder.newRun(scheduledDate: CalendarDay(date: Date()))
        builder.title = "Interval Builder"
        builder.blocks[0] = .single(RunStepDraft(
            stepType: .warmup, targetType: .time, targetValue: 600,
            paceMinSecKm: 330, paceMaxSecKm: 360
        ))
        builder.addRepeatBlock(
            work: RunStepDraft(
                stepType: .interval, targetType: .distance, targetValue: 400,
                paceMinSecKm: 270, paceMaxSecKm: 300
            ),
            recovery: RunStepDraft(
                stepType: .recovery, targetType: .time, targetValue: 90
            ),
            count: 6
        )
        builder.addStep(RunStepDraft(
            stepType: .cooldown, targetType: .time, targetValue: 300
        ))

        let dto = builder.makeWorkout(id: demoID, now: Date(), prior: nil)
        let workout = Workout(dto: dto)
        context.insert(workout)
        for step in workout.enduranceSteps ?? [] {
            context.insert(step)
        }
        try? context.save()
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
