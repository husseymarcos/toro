import SwiftData
import SwiftUI
import ToroKit

/// Display text for one planned step's target and pace range,
/// shared by the run row and the detail screen.
enum RunStepFormatting {
    static func typeLabel(_ type: StepType) -> String {
        switch type {
        case .warmup: return "Warmup"
        case .interval: return "Interval"
        case .recovery: return "Recovery"
        case .steady: return "Steady"
        case .cooldown: return "Cooldown"
        }
    }

    static func targetText(_ step: EnduranceStepDTO) -> String {
        switch step.targetType {
        case .time:
            return RunActivityFormatting.durationText(seconds: step.targetValue)
        case .distance:
            return RunActivityFormatting.distanceText(meters: step.targetValue)
        }
    }

    static func paceText(_ step: EnduranceStepDTO) -> String? {
        switch (step.paceMinSecKm, step.paceMaxSecKm) {
        case let (fastest?, slowest?):
            return "\(RunActivityFormatting.durationText(seconds: Double(fastest)))–\(RunActivityFormatting.durationText(seconds: Double(slowest)))/km"
        case let (fastest?, nil):
            return "≥ \(RunActivityFormatting.durationText(seconds: Double(fastest)))/km"
        case let (nil, slowest?):
            return "≤ \(RunActivityFormatting.durationText(seconds: Double(slowest)))/km"
        case (nil, nil):
            return nil
        }
    }

    static func summaryLine(for steps: [EnduranceStepDTO]) -> String {
        var parts = ["\(steps.count) steps"]
        let distance = RunWorkoutSummary.totalDistanceMeters(steps)
        let time = RunWorkoutSummary.totalTimeSeconds(steps)
        if distance > 0 {
            parts.append(RunActivityFormatting.distanceText(meters: distance))
        } else if time > 0 {
            parts.append(RunActivityFormatting.durationText(seconds: time))
        }
        return parts.joined(separator: " · ")
    }
}

/// Compact summary stat for the run detail header: the 48pt
/// `StatNumeral` wraps on values like "2.4 km", so the detail uses
/// a smaller rounded numeral that always fits three across.
private struct RunSummaryStat: View {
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

/// One planned workout in the Plan list: discipline icon, title, what
/// is in it, and the scheduled day.
struct PlannedWorkoutRow: View {
    let workout: WorkoutDTO

    private var caption: String {
        guard workout.discipline == .lift else {
            return RunStepFormatting.summaryLine(for: workout.enduranceSteps)
        }
        let count = workout.workoutExercises.filter { $0.deletedAt == nil }.count
        return count == 0 ? "No exercises yet"
            : count == 1 ? "1 exercise" : "\(count) exercises"
    }

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: workout.discipline == .lift ? "dumbbell.fill" : "figure.run")
                .font(.system(size: 20))
                .foregroundStyle(Color.accent)
                .frame(width: 28)
            VStack(alignment: .leading, spacing: 2) {
                Text(workout.title)
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                Text(caption)
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
                    .lineLimit(1)
            }
            Spacer()
            if let day = workout.scheduledDate {
                Text(day.date.formatted(.scheduledDay.month().day()))
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
            Image(systemName: "chevron.right")
                .font(.caption2)
                .foregroundStyle(Color.subtle)
        }
        .frame(minHeight: 44)
        .contentShape(Rectangle())
    }
}

extension FormatStyle where Self == Date.FormatStyle {
    /// For `CalendarDay.date`, which is midnight UTC: formatting it in
    /// the device's zone shows the day before anywhere west of UTC.
    /// Use `date.formatted(_:)`; `Text(_:format:)` swaps the zone back.
    static var scheduledDay: Date.FormatStyle {
        Date.FormatStyle(timeZone: .gmt)
    }
}

/// The structured run viewer (#44): a planned run's ordered step
/// list with time/distance and pace targets. Reads the live
/// `Workout` model by id, so saving an edit in the builder updates
/// this screen when the sheet dismisses.
struct RunWorkoutDetailView: View {
    let workoutID: UUID
    @Query private var workouts: [Workout]
    @State private var showingBuilder = false
    @State private var showingActiveRun = false

    private var workout: WorkoutDTO? {
        workouts.first { $0.id == workoutID }?.dto
    }

    var body: some View {
        Group {
            if let workout, workout.status == .completed {
                // A finished run's detail is its post-run review
                // (#46), rendered from the same local rows.
                RunReviewView(workoutID: workoutID)
            } else if let workout {
                content(for: workout)
            } else {
                ToroEmptyState(
                    systemImage: "figure.run",
                    title: "Run not found",
                    message: "This run may have been removed."
                )
                .padding(16)
            }
        }
        .background(Color.canvas)
        .toolbar {
            if let workout, workout.status == .planned {
                ToolbarItem(placement: .primaryAction) {
                    Button("Edit") { showingBuilder = true }
                }
            }
        }
        .fullScreenCover(isPresented: $showingBuilder) {
            if let workout {
                RunBuilderView(existing: workout)
            }
        }
        .fullScreenCover(isPresented: $showingActiveRun) {
            ActiveRunView(workout: workout)
        }
    }

    @ViewBuilder
    private func content(for workout: WorkoutDTO) -> some View {
        let steps = workout.enduranceSteps.sorted { $0.stepIndex < $1.stepIndex }
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(workout.title)
                        .font(.toroTitle())
                        .foregroundStyle(Color.fg)
                    if let scheduledDate = workout.scheduledDate {
                        Text(scheduledDate.date.formatted(
                            .scheduledDay.weekday(.wide).month(.wide).day()))
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                    }
                }

                if workout.status == .planned {
                    Button("Start run") { showingActiveRun = true }
                        .accessibilityIdentifier("start-run-button")
                        .buttonStyle(.borderedProminent)
                        .frame(maxWidth: .infinity)
                }

                ToroCard {
                    HStack(alignment: .top) {
                        RunSummaryStat(value: "\(steps.count)", label: "Steps")
                        Spacer()
                        RunSummaryStat(
                            value: RunActivityFormatting.distanceText(
                                meters: RunWorkoutSummary.totalDistanceMeters(steps)
                            ),
                            label: "Distance"
                        )
                        Spacer()
                        RunSummaryStat(
                            value: RunActivityFormatting.durationText(
                                seconds: RunWorkoutSummary.totalTimeSeconds(steps)
                            ),
                            label: "Timed"
                        )
                    }
                }

                ToroCard {
                    VStack(alignment: .leading, spacing: 0) {
                        Text("Steps")
                            .font(.toroHeading())
                            .foregroundStyle(Color.fg)
                        if steps.isEmpty {
                            Text("No steps planned yet. Tap Edit to build this run.")
                                .font(.toroBody())
                                .foregroundStyle(Color.muted)
                                .padding(.top, 8)
                        } else {
                            ForEach(Array(steps.enumerated()), id: \.element.id) { index, step in
                                stepRow(step, position: index, isLast: index == steps.count - 1)
                            }
                        }
                    }
                }
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func stepRow(_ step: EnduranceStepDTO, position: Int, isLast: Bool) -> some View {
        HStack(alignment: .top, spacing: 12) {
            Text("\(position + 1)")
                .font(.toroLabel())
                .foregroundStyle(Color.accentFg)
                .frame(width: 24, height: 24)
                .background(Color.accent, in: Circle())
            VStack(alignment: .leading, spacing: 2) {
                Text(RunStepFormatting.typeLabel(step.stepType))
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                let details = [RunStepFormatting.paceText(step), step.hrZone]
                    .compactMap { $0 }
                if !details.isEmpty {
                    Text(details.joined(separator: " · "))
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                }
            }
            Spacer()
            Text(RunStepFormatting.targetText(step))
                .font(.toroHeading())
                .monospacedDigit()
                .foregroundStyle(Color.fg)
        }
        .padding(.vertical, 10)
        .overlay(alignment: .bottom) {
            if !isLast {
                Divider().foregroundStyle(Color.line)
            }
        }
    }
}

#Preview {
    NavigationStack {
        RunWorkoutDetailView(workoutID: UUID())
    }
    .environment(\.colorScheme, .dark)
}
