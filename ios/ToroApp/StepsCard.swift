import SwiftData
import SwiftUI
import ToroKit

/// Steps card (#80), in Today's week sheet: today's total against the fixed
/// daily goal, an hour-by-hour breakdown, and the last seven
/// days. Data is the local `StepBucket` rows; when Apple
/// Health import is on, appearing here re-imports the trailing
/// eight days from HealthKit (changed hours only persist and
/// enqueue, so a no-change visit costs no sync churn).
struct StepsCard: View {
    @Query(sort: \StepBucket.date) private var buckets: [StepBucket]
    @Query private var settings: [AppSettings]
    @Environment(\.modelContext) private var modelContext
    @Environment(SyncEngine.self) private var syncEngine
    @Environment(HealthKitHealthStore.self) private var healthKitStore
    @AppStorage("health.importEnabled") private var healthImportEnabled = false
    @State private var importFailed = false

    private var today: CalendarDay { ReadinessCheckinStore.today() }

    private var liveBuckets: [StepBucket] {
        buckets.filter { $0.deletedAt == nil }
    }

    private var todaySteps: Int {
        liveBuckets
            .filter { $0.day == today }
            .reduce(0) { $0 + $1.steps }
    }

    private var hourlySteps: [Int] {
        var hours = Array(repeating: 0, count: 24)
        for bucket in liveBuckets where bucket.day == today && (0..<24).contains(bucket.hour) {
            hours[bucket.hour] = bucket.steps
        }
        return hours
    }

    private var weekDays: [(day: CalendarDay, steps: Int)] {
        (0..<7).reversed().map { offset in
            let day = CalendarDay(
                date: today.date.addingTimeInterval(TimeInterval(-86400 * offset)))
            let steps = liveBuckets
                .filter { $0.day == day }
                .reduce(0) { $0 + $1.steps }
            return (day: day, steps: steps)
        }
    }

    private var goal: Int? { StepGoalStore.liveGoal(in: settings) }

    var body: some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 12) {
                HStack(alignment: .firstTextBaseline) {
                    Text("Steps")
                        .font(.toroHeading())
                        .foregroundStyle(Color.fg)
                    Spacer()
                    if let goal {
                        Text(goalText(goal: goal))
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                    }
                }

                HStack(alignment: .top) {
                    StatNumeral(
                        value: "\(todaySteps)", label: "Steps today")
                    Spacer()
                    StatNumeral(
                        value: "\(weekDays.reduce(0) { $0 + $1.steps })",
                        label: "Last 7 days")
                    Spacer()
                    StatNumeral(
                        value: goal.map { "\($0)" } ?? "—",
                        label: "Daily goal")
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                if liveBuckets.isEmpty {
                    Text(healthImportEnabled
                        ? "No steps synced from Apple Health yet."
                        : "Turn on “Import from Apple Health” in Settings to see steps here.")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                } else {
                    Text("Today by hour")
                        .font(.toroLabel())
                        .foregroundStyle(Color.muted)
                    barChart(values: hourlySteps, height: 64)
                    Text("Hour of day")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)

                    Text("Last 7 days")
                        .font(.toroLabel())
                        .foregroundStyle(Color.muted)
                    barChart(values: weekDays.map(\.steps), height: 48)
                    HStack {
                        ForEach(weekDays, id: \.day.formatted) { entry in
                            Text("\(entry.day.day)")
                                .font(.toroCaption())
                                .foregroundStyle(Color.muted)
                                .frame(maxWidth: .infinity)
                        }
                    }
                }

                if importFailed {
                    Text("Couldn't refresh steps from Apple Health just now.")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                }
            }
        }
        .accessibilityIdentifier("steps-card")
        .task(id: healthImportEnabled) {
            await importSteps()
        }
    }

    private func goalText(goal: Int) -> String {
        let remaining = goal - todaySteps
        return remaining <= 0
            ? "Goal reached"
            : "\(remaining) to goal"
    }

    private func barChart(values: [Int], height: CGFloat) -> some View {
        let maxValue = max(values.max() ?? 0, 1)
        return HStack(alignment: .bottom, spacing: 3) {
            ForEach(Array(values.enumerated()), id: \.offset) { _, value in
                RoundedRectangle(cornerRadius: 2, style: .continuous)
                    .fill(value > 0 ? Color.accent : Color.line)
                    .frame(
                        maxWidth: .infinity,
                        minHeight: 2,
                        maxHeight: height * CGFloat(value) / CGFloat(maxValue))
            }
        }
        .frame(height: height, alignment: .bottom)
        .accessibilityLabel(barChartLabel(values: values))
    }

    private func barChartLabel(values: [Int]) -> String {
        let total = values.reduce(0, +)
        return "\(total) steps"
    }

    private func importSteps() async {
        guard healthImportEnabled else { return }
        do {
            try await StepsImport.run(
                in: modelContext, syncEngine: syncEngine, store: healthKitStore)
            importFailed = false
        } catch {
            importFailed = true
        }
    }
}

/// Re-imports the trailing eight days of steps from HealthKit; only
/// changed hours persist locally and enqueue for sync. Callers check
/// the Apple Health import toggle first. Today runs it on appear and
/// the steps card repeats it when opened.
enum StepsImport {
    @MainActor
    static func run(
        in modelContext: ModelContext, syncEngine: SyncEngine,
        store: HealthKitHealthStore
    ) async throws {
        let timeZone = TimeZone.current
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        guard let start = calendar.date(
            byAdding: .day, value: -7,
            to: calendar.startOfDay(for: Date()))
        else { return }
        let imported = try await StepBuckets.importBuckets(
            from: start, to: Date(),
            store: store, enabled: true, timeZone: timeZone)
        guard !imported.isEmpty else { return }
        let changed = try StepBuckets.persist(imported, in: modelContext)
        guard !changed.isEmpty else { return }
        try syncEngine.enqueueAll(try changed.map { try OutboxWrite.upsert($0) })
        await syncEngine.syncNow()
    }
}

#Preview {
    StepsCard()
        .environment(HealthKitHealthStore())
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        ))
        .modelContainer(try! ToroSchema.makeContainer(inMemory: true))
        .environment(\.colorScheme, .dark)
}
