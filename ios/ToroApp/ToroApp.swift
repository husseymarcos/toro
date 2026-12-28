import Foundation
import SwiftData
import SwiftUI
import ToroKit

@main
struct ToroApp: App {
    @StateObject private var settingsStore: ServerSettingsStore
    @State private var syncEngine: SyncEngine
    // Apple Health module (#63): the one observable owner of the
    // import/export toggles, authorization, and sync operations;
    // views reach it through the environment, like the sync
    // engine. Backed by the real `HKHealthStore` adapter.
    @State private var appleHealth: AppleHealth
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
        // One instance for both: reading the @StateObject here would
        // hand the engine a separate copy that never sees the edits.
        let store = ServerSettingsStore()
        _settingsStore = StateObject(wrappedValue: store)
        let engine = SyncEngine(
            container: container,
            apiProvider: { (try? store.makeClient()) ?? nil }
        )
        _syncEngine = State(initialValue: engine)
        _appleHealth = State(initialValue: AppleHealth(store: HealthKitHealthStore()))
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

        // UI-test seeding (#46 screenshots): `--seed-review-run`
        // puts one completed interval run with telemetry, step
        // actuals, and a shoe in the store so the post-run review
        // renders from local rows. Never set in normal launches.
        if ProcessInfo.processInfo.arguments.contains("--seed-review-run") {
            seedReviewRunIfNeeded(container: container)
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

        var builder = RunBuilder.newRun(scheduledDate: ReadinessCheckinStore.today())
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

    private func seedReviewRunIfNeeded(container: ModelContainer) {
        guard let workoutID = UUID(uuidString: "00000000-0000-4000-8000-000000000046"),
              let shoeID = UUID(uuidString: "00000000-0000-4000-8000-000000000047"),
              let telemetryID = UUID(uuidString: "00000000-0000-4000-8000-000000000048")
        else { return }
        let context = ModelContext(container)
        // Refresh on every seeded launch so simulator screenshot
        // runs always show the current scripted route, even when
        // the store already holds an older seed.
        if let existing = try? context.fetch(FetchDescriptor<Workout>(
            predicate: #Predicate { $0.id == workoutID }
        )).first {
            if let telemetry = try? context.fetch(FetchDescriptor<EnduranceTelemetry>(
                predicate: #Predicate { $0.workoutId == workoutID }
            )).first {
                context.delete(telemetry)
            }
            context.delete(existing)
            try? context.save()
        }

        let now = Date()
        // Scripted samples every 5 s at the RunSimulation paces,
        // drifting gently east across Central Park (a near-zero
        // longitude rate, so legs stay at the scripted pace) with
        // rising altitude.
        let segments: [(seconds: TimeInterval, pace: Double)] = [
            (60, 310), (100, 250), (30, 350), (100, 250), (60, 340),
        ]
        let metersPerDegree = RunMetrics.earthRadiusMeters * .pi / 180
        var samples: [RunSample] = []
        var elapsed: TimeInterval = 0
        var latitude = 40.7829
        func seedSample() {
            samples.append(RunSample(
                timestamp: now.addingTimeInterval(elapsed - 350),
                latitude: latitude,
                longitude: -73.9654 + elapsed * 0.000001,
                altitudeMeters: elapsed * 0.05,
                horizontalAccuracyMeters: 5))
        }
        seedSample()
        for segment in segments {
            var done: TimeInterval = 0
            while done < segment.seconds {
                latitude += (1000 / segment.pace) * 5 / metersPerDegree
                elapsed += 5
                done += 5
                seedSample()
            }
        }
        let recorded = RecordedRun(
            samples: samples, startedAt: samples[0].timestamp,
            endedAt: samples[samples.count - 1].timestamp)

        let drafts: [(StepType, TargetType, Double, Int?, Int?)] = [
            (.warmup, .time, 60, 290, 330),
            (.interval, .distance, 400, 240, 260),
            (.recovery, .time, 30, 330, 370),
            (.interval, .distance, 400, 240, 260),
            (.cooldown, .time, 60, 320, 360),
        ]
        let steps = drafts.enumerated().map { index, draft in
            EnduranceStepDTO(
                id: UUID(uuidString: String(
                    format: "00000000-0000-4000-8000-00000000005%d", index))!,
                workoutId: workoutID, stepIndex: index,
                stepType: draft.0, targetType: draft.1, targetValue: draft.2,
                paceMinSecKm: draft.3, paceMaxSecKm: draft.4,
                createdAt: now, updatedAt: now, clientUpdatedAt: now
            )
        }
        let planned = WorkoutDTO(
            id: workoutID, discipline: .run, title: "Simulated intervals",
            scheduledDate: CalendarDay(date: now), status: .planned,
            enduranceSteps: steps,
            createdAt: now, updatedAt: now, clientUpdatedAt: now)
        let (workoutDTO, telemetryDTO) = RunCompletion.make(
            prior: planned, workoutID: workoutID, recorded: recorded,
            rpe: 8, shoeId: shoeID, telemetryID: telemetryID, now: now)

        let existingShoe = try? context.fetch(FetchDescriptor<Shoe>(
            predicate: #Predicate { $0.id == shoeID }
        )).first
        if existingShoe == nil {
            context.insert(Shoe(dto: ShoeDTO(
                id: shoeID, name: "Demo Runner", startKm: 120, totalKm: 0,
                createdAt: now, updatedAt: now, clientUpdatedAt: now)))
        }
        let workout = Workout(dto: workoutDTO)
        context.insert(workout)
        for step in workout.enduranceSteps ?? [] {
            context.insert(step)
        }
        let telemetry = EnduranceTelemetry(dto: telemetryDTO)
        telemetry.workout = workout
        workout.telemetry = telemetry
        telemetry.stepActuals = RunReview.stepActuals(
            steps: steps.map { EnduranceStep(dto: $0) }, recorded: recorded)
        context.insert(telemetry)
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
                .environment(appleHealth)
                .environment(feedbackContext)
        }
        .modelContainer(modelContainer)
    }
}
