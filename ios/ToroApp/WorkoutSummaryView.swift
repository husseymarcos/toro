import SwiftData
import SwiftUI
import ToroKit

/// Compact stat for the summary header rows, matching the run
/// review's smaller numeral that fits alongside longer values.
private struct SummaryStat: View {
    let value: String
    let label: String

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(value)
                .font(.system(size: 34, weight: .semibold, design: .rounded))
                .monospacedDigit()
                .foregroundStyle(Color.fg)
                .lineLimit(1)
                .minimumScaleFactor(0.8)
            Text(label.uppercased())
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
        }
        .accessibilityElement(children: .combine)
    }
}

/// The post-workout summary screen (#38): muscle-group sets, PRs,
/// per-exercise estimated 1RM, and this week's sets per muscle.
/// Renders from the local computation (`WorkoutSummaryCalculator`,
/// the offline mirror of the backend summary) immediately, then
/// swaps in the server response when the summary endpoint answers,
/// so a workout finished in airplane mode still gets its summary.
struct WorkoutSummaryView: View {
    let workoutID: UUID
    /// Shown as Done when presented right after finishing (#33 flow).
    var onDone: (() -> Void)?

    @Environment(SyncEngine.self) private var syncEngine
    @Query private var workouts: [Workout]
    @Query(sort: \Exercise.name) private var exercises: [Exercise]
    @State private var remote: WorkoutSummaryDTO?
    @State private var remoteState: RemoteState = .pending
    @State private var refreshInFlight = false

    private enum RemoteState {
        case pending, loaded, unavailable
    }

    init(workoutID: UUID, onDone: (() -> Void)? = nil) {
        self.workoutID = workoutID
        self.onDone = onDone
    }

    private var local: WorkoutSummaryDTO? {
        WorkoutSummaryCalculator.localSummary(
            workoutId: workoutID,
            workouts: workouts.map(\.dto),
            exercises: exercises.map(\.dto))
    }

    private var summary: WorkoutSummaryDTO? { remote ?? local }

    var body: some View {
        Group {
            if let summary {
                content(for: summary)
            } else {
                VStack(alignment: .leading, spacing: 16) {
                    ToroEmptyState(
                        systemImage: "figure.strengthtraining.traditional",
                        title: "Summary not available",
                        message: "This workout may have been removed."
                    )
                    .accessibilityIdentifier("workout-summary-screen")
                    if onDone != nil {
                        doneButton
                    }
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .background(Color.canvas)
        .navigationTitle("Summary")
        .navigationBarTitleDisplayMode(.inline)
        .feedbackScreen("Workout summary")
        .task(id: workoutID) { await refreshRemote() }
        .onChange(of: syncEngine.pendingCount) { _, _ in
            // This workout's write landed: retry the server summary
            // even if unrelated entries are still queued.
            if remote == nil, !syncEngine.hasPendingChange(for: workoutID) {
                Task { await refreshRemote() }
            }
        }
    }

    /// Syncs first, then fetches the server summary once the
    /// finished workout is acknowledged; while it stays queued
    /// (offline, no server) the local computation stands.
    private func refreshRemote() async {
        guard !refreshInFlight else { return }
        refreshInFlight = true
        defer { refreshInFlight = false }
        if let fresh = await syncEngine.refreshedWorkoutSummary(workoutId: workoutID) {
            remote = fresh
            remoteState = .loaded
        } else if remote == nil {
            remoteState = .unavailable
        }
    }

    private var doneButton: some View {
        ToroPrimaryButton(title: "Done", accessibilityIdentifier: "workout-summary-done") {
            onDone?()
        }
    }

    @ViewBuilder
    private func content(for summary: WorkoutSummaryDTO) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                header(for: summary)
                statsCard(summary)
                if let records = summary.personalRecords, !records.isEmpty {
                    personalRecordsCard(records)
                }
                if let muscleSets = summary.muscleSets, !muscleSets.isEmpty {
                    muscleSetsCard(muscleSets, title: "Sets by muscle group")
                }
                if let estimates = summary.estimatedOneRm, !estimates.isEmpty {
                    estimatedOneRMCard(estimates)
                }
                if let weekSets = summary.weekMuscleSets, !weekSets.isEmpty {
                    muscleSetsCard(weekSets, title: "This week")
                }
                if isEmpty(summary) {
                    ToroEmptyState(
                        systemImage: "figure.strengthtraining.traditional",
                        title: "Nothing to summarize",
                        message: "No working sets were completed in this workout."
                    )
                }
                if remoteState == .unavailable {
                    Text("Computed on this phone.")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                        .frame(maxWidth: .infinity, alignment: .center)
                        .accessibilityIdentifier("workout-summary-offline-note")
                }
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .safeAreaInset(edge: .bottom) {
            if onDone != nil {
                doneButton
                    .padding(16)
                    .background(Color.canvas)
            }
        }
    }

    private func isEmpty(_ summary: WorkoutSummaryDTO) -> Bool {
        (summary.muscleSets?.isEmpty ?? true)
            && (summary.personalRecords?.isEmpty ?? true)
            && (summary.estimatedOneRm?.isEmpty ?? true)
    }

    // MARK: - Header and totals

    private func header(for summary: WorkoutSummaryDTO) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(summary.title ?? "Workout")
                .font(.toroTitle())
                .foregroundStyle(Color.fg)
            if let date = summary.endedAt ?? summary.startedAt {
                Text(date, format: .dateTime.weekday(.wide).month(.wide).day())
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        // On the header, not the screen container: an identifier on
        // the container overrides the Done button's own identifier
        // in the accessibility tree.
        .accessibilityIdentifier("workout-summary-screen")
    }

    private func statsCard(_ summary: WorkoutSummaryDTO) -> some View {
        ToroCard {
            HStack(alignment: .top) {
                SummaryStat(
                    value: summary.totalVolumeKg.map(volumeText) ?? "—",
                    label: "Total volume")
                Spacer()
                SummaryStat(
                    value: summary.durationSec.map {
                        RunActivityFormatting.durationText(seconds: Double($0))
                    } ?? "—",
                    label: "Duration")
            }
        }
    }

    // MARK: - Personal records

    private func personalRecordsCard(_ records: [PersonalRecordDTO]) -> some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 12) {
                HStack(spacing: 12) {
                    // The trophy symbol stands in for the `celebrate`
                    // mascot pose until the pose kit lands (the same
                    // stand-in ToroEmptyState uses for its artwork).
                    Image(systemName: "trophy.fill")
                        .font(.system(size: 20, weight: .semibold))
                        .foregroundStyle(Color.accentFg)
                        .frame(width: 44, height: 44)
                        .background(LinearGradient.glossAccent, in: Circle())
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("New personal records")
                            .font(.toroHeading())
                            .foregroundStyle(Color.fg)
                        Text("\(records.count) \(records.count == 1 ? "PR" : "PRs") this workout")
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                    }
                }
                ForEach(Array(records.enumerated()), id: \.offset) { index, record in
                    HStack(alignment: .center, spacing: 12) {
                        prBadge
                        VStack(alignment: .leading, spacing: 2) {
                            Text(record.exerciseName)
                                .font(.toroHeading())
                                .foregroundStyle(Color.fg)
                                .lineLimit(1)
                            Text(metricLabel(record))
                                .font(.toroCaption())
                                .foregroundStyle(Color.muted)
                                .lineLimit(1)
                        }
                        Spacer(minLength: 8)
                        Text(recordValueText(record))
                            .font(.toroHeading())
                            .monospacedDigit()
                            .foregroundStyle(Color.fg)
                            .lineLimit(1)
                    }
                    .padding(.vertical, 8)
                    .overlay(alignment: .bottom) {
                        if index < records.count - 1 {
                            Divider().foregroundStyle(Color.line)
                        }
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityLabel(
                        "Personal record: \(record.exerciseName), \(metricLabel(record)), \(recordValueText(record))")
                }
            }
        }
        .accessibilityIdentifier("workout-summary-prs")
    }

    /// PR badge in the ember accent finish (DESIGN.md reserves the
    /// accent gloss for the primary action and PRs).
    private var prBadge: some View {
        Text("PR")
            .font(.toroLabel())
            .fontWeight(.bold)
            .foregroundStyle(Color.accentFg)
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .background(LinearGradient.glossAccent, in: Capsule())
            .overlay {
                Capsule().strokeBorder(Color.accentFg.opacity(0.18), lineWidth: 1)
            }
            .accessibilityHidden(true)
    }

    private func metricLabel(_ record: PersonalRecordDTO) -> String {
        switch record.metric {
        case SummaryPRMetric.maxWeightKg:
            return "Heaviest set"
        case SummaryPRMetric.estimatedOneRMKg:
            return "Estimated 1RM"
        case SummaryPRMetric.totalVolumeKg:
            return "Workout volume"
        case SummaryPRMetric.maxRepsAtWeight:
            let weight = record.weightKg.map(WorkoutLogging.formatWeightKg) ?? "—"
            return "Most reps at \(weight) kg"
        default:
            return record.metric
        }
    }

    private func recordValueText(_ record: PersonalRecordDTO) -> String {
        switch record.metric {
        case SummaryPRMetric.maxRepsAtWeight:
            return "\(Int(record.value.rounded())) reps"
        case SummaryPRMetric.totalVolumeKg:
            return volumeText(record.value)
        default:
            return "\(WorkoutLogging.formatWeightKg(record.value)) kg"
        }
    }

    // MARK: - Muscle sets and estimates

    private func muscleSetsCard(_ sets: [String: Double], title: String) -> some View {
        let rows = sets.sorted {
            $0.value != $1.value ? $0.value > $1.value : $0.key < $1.key
        }
        return ToroCard {
            VStack(alignment: .leading, spacing: 0) {
                Text(title)
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                ForEach(Array(rows.enumerated()), id: \.offset) { index, row in
                    HStack(alignment: .firstTextBaseline, spacing: 12) {
                        Text(row.key)
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                        Spacer()
                        Text(setsText(row.value))
                            .font(.toroHeading())
                            .monospacedDigit()
                            .foregroundStyle(Color.fg)
                    }
                    .padding(.vertical, 10)
                    .overlay(alignment: .bottom) {
                        if index < rows.count - 1 {
                            Divider().foregroundStyle(Color.line)
                        }
                    }
                }
            }
        }
        .accessibilityIdentifier(title == "This week" ? "workout-summary-week" : "workout-summary-muscles")
    }

    private func estimatedOneRMCard(_ estimates: [EstimatedOneRMDTO]) -> some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 0) {
                Text("Estimated 1RM")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                Text("Best Epley estimate per exercise")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
                    .padding(.bottom, 4)
                ForEach(Array(estimates.enumerated()), id: \.offset) { index, estimate in
                    HStack(alignment: .firstTextBaseline, spacing: 12) {
                        Text(estimate.exerciseName)
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                        Spacer()
                        Text("\(WorkoutLogging.formatWeightKg(estimate.estimated1rmKg)) kg")
                            .font(.toroHeading())
                            .monospacedDigit()
                            .foregroundStyle(Color.fg)
                    }
                    .padding(.vertical, 10)
                    .overlay(alignment: .bottom) {
                        if index < estimates.count - 1 {
                            Divider().foregroundStyle(Color.line)
                        }
                    }
                }
            }
        }
        .accessibilityIdentifier("workout-summary-e1rm")
    }

    // MARK: - Formatting

    private func setsText(_ value: Double) -> String {
        let number = value == value.rounded()
            ? String(Int(value)) : WorkoutLogging.formatRIR(value)
        return "\(number) \(value == 1 ? "set" : "sets")"
    }

    private func volumeText(_ kg: Double) -> String {
        let formatter = NumberFormatter()
        formatter.numberStyle = .decimal
        formatter.minimumFractionDigits = 0
        formatter.maximumFractionDigits = 1
        let number = formatter.string(from: NSNumber(value: kg)) ?? "\(kg)"
        return "\(number) kg"
    }
}

#Preview {
    WorkoutSummaryView(workoutID: UUID())
        .environment(FeedbackContext())
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }))
        .environment(\.colorScheme, .dark)
        .modelContainer(try! ToroSchema.makeContainer(inMemory: true))
}
