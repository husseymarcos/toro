import MapKit
import SwiftData
import SwiftUI
import ToroKit

/// Compact stat for the review header rows, matching the run
/// detail's smaller numeral that fits alongside longer values.
private struct ReviewStat: View {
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

/// The post-run review screen (#46): route map, header stats,
/// per-kilometre splits, target-vs-actual per step, elevation,
/// RPE, and the shoe with its updated mileage. Everything comes
/// from local SwiftData rows (workout + telemetry + steps +
/// shoe), assembled by `ToroKit.RunReview` — no network is
/// touched, so a run saved offline reviews exactly as saved.
struct RunReviewView: View {
    let workoutID: UUID
    /// Shown as Done when presented right after saving (#45 flow).
    var onDone: (() -> Void)?

    @Query private var workouts: [Workout]
    @Query private var telemetries: [EnduranceTelemetry]
    @Query private var shoes: [Shoe]
    @State private var camera = MapCameraPosition.automatic

    init(workoutID: UUID, onDone: (() -> Void)? = nil) {
        self.workoutID = workoutID
        self.onDone = onDone
    }

    private var model: RunReviewModel? {
        guard let workout = workouts.first(where: { $0.id == workoutID }) else {
            return nil
        }
        let dto = workout.dto
        let telemetry = telemetries.first {
            $0.workoutId == workoutID && $0.deletedAt == nil
        }
        let shoe = dto.shoeId.flatMap { id in shoes.first { $0.id == id } }
        let telemetryByWorkoutID = Dictionary(
            telemetries.filter { $0.deletedAt == nil }.map { ($0.workoutId, $0.dto) },
            uniquingKeysWith: { first, _ in first })
        return RunReview.make(
            workout: dto,
            telemetry: telemetry?.dto,
            stepActuals: telemetry?.stepActuals,
            shoe: shoe?.dto,
            shoeWorkouts: workouts.map(\.dto),
            telemetryByWorkoutID: telemetryByWorkoutID)
    }

    var body: some View {
        Group {
            if let model {
                content(for: model)
            } else {
                VStack(alignment: .leading, spacing: 16) {
                    ToroEmptyState(
                        systemImage: "figure.run",
                        title: "Run not found",
                        message: "This run may have been removed."
                    )
                    // Dismissal must survive the workout vanishing
                    // while the post-save review is presented.
                    if let onDone {
                        Button("Done", action: onDone)
                            .accessibilityIdentifier("run-review-done")
                            .buttonStyle(.borderedProminent)
                            .frame(maxWidth: .infinity)
                    }
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .background(Color.canvas)
        .feedbackScreen("Run review")
        .accessibilityIdentifier("run-review-screen")
    }

    @ViewBuilder
    private func content(for model: RunReviewModel) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(model.title)
                        .font(.toroTitle())
                        .foregroundStyle(Color.fg)
                    if let startedAt = model.startedAt {
                        Text(startedAt, format: .dateTime.weekday(.wide).month(.wide).day())
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                statsCard(model)
                routeCard(model)
                if !model.splits.isEmpty {
                    splitsCard(model)
                }
                if !model.stepRows.isEmpty {
                    stepsCard(model)
                }
                detailsCard(model)

                if let onDone {
                    Button("Done", action: onDone)
                        .accessibilityIdentifier("run-review-done")
                        .buttonStyle(.borderedProminent)
                        .frame(maxWidth: .infinity)
                }
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .onAppear {
            if let region = Self.region(for: model.route) {
                camera = .region(region)
            }
        }
    }

    // MARK: - Header stats and details

    private func statsCard(_ model: RunReviewModel) -> some View {
        ToroCard {
            VStack(spacing: 16) {
                HStack(alignment: .top) {
                    ReviewStat(
                        value: model.distanceMeters.map {
                            RunActivityFormatting.distanceText(meters: $0)
                        } ?? "—",
                        label: "Distance")
                    Spacer()
                    ReviewStat(
                        value: model.durationSeconds.map {
                            RunActivityFormatting.durationText(seconds: $0)
                        } ?? "—",
                        label: "Time")
                }
                HStack(alignment: .top) {
                    ReviewStat(
                        value: RunActivityFormatting.paceText(secPerKm: model.avgPaceSecPerKm),
                        label: "Avg pace")
                    Spacer()
                    ReviewStat(
                        value: model.elevationGainMeters.map {
                            "\(Int($0.rounded())) m"
                        } ?? "—",
                        label: "Elevation gain")
                }
            }
        }
    }

    private func detailsCard(_ model: RunReviewModel) -> some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 12) {
                detailRow(
                    label: "RPE",
                    value: model.rpe.map { String(format: "%.1f / 10", $0) }
                        ?? "Not recorded")
                detailRow(
                    label: "Shoe",
                    value: model.shoeName ?? "No shoe recorded",
                    caption: shoeCaption(model))
            }
        }
        .accessibilityIdentifier("run-review-details")
    }

    private func detailRow(label: String, value: String, caption: String? = nil) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label.uppercased())
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
            Text(value)
                .font(.toroHeading())
                .foregroundStyle(Color.fg)
            if let caption {
                Text(caption)
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func shoeCaption(_ model: RunReviewModel) -> String? {
        guard let distance = model.shoeDistanceMeters, let total = model.shoeTotalKm else {
            return nil
        }
        return "This run \(RunActivityFormatting.distanceText(meters: distance)) · "
            + String(format: "%.1f km total", total)
    }

    // MARK: - Route map

    private func routeCard(_ model: RunReviewModel) -> some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 12) {
                Text("Route")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                if model.route.isEmpty {
                    HStack(spacing: 8) {
                        Image(systemName: "map")
                            .foregroundStyle(Color.muted)
                        Text("No route recorded for this run.")
                            .font(.toroBody())
                            .foregroundStyle(Color.muted)
                    }
                } else {
                    let coordinates = model.route.map {
                        CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude)
                    }
                    Map(position: $camera) {
                        MapPolyline(coordinates: coordinates)
                            .stroke(Color.accent, lineWidth: 4)
                        if let first = coordinates.first {
                            Marker("Start", coordinate: first)
                                .tint(Color.ok)
                        }
                        if let last = coordinates.last, coordinates.count > 1 {
                            Marker("Finish", coordinate: last)
                                .tint(Color.danger)
                        }
                    }
                    .frame(height: 240)
                    .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                    .accessibilityIdentifier("run-review-map")
                }
            }
        }
    }

    /// The smallest padded region containing the whole route, so
    /// the polyline fills the map card whatever its shape.
    private static func region(for route: [RouteCoordinate]) -> MKCoordinateRegion? {
        guard let first = route.first else { return nil }
        var minLat = first.latitude, maxLat = first.latitude
        var minLon = first.longitude, maxLon = first.longitude
        for coordinate in route {
            minLat = min(minLat, coordinate.latitude)
            maxLat = max(maxLat, coordinate.latitude)
            minLon = min(minLon, coordinate.longitude)
            maxLon = max(maxLon, coordinate.longitude)
        }
        return MKCoordinateRegion(
            center: CLLocationCoordinate2D(
                latitude: (minLat + maxLat) / 2, longitude: (minLon + maxLon) / 2),
            span: MKCoordinateSpan(
                latitudeDelta: max((maxLat - minLat) * 1.35, 0.0022),
                longitudeDelta: max((maxLon - minLon) * 1.35, 0.0022)))
    }

    // MARK: - Splits

    private func splitsCard(_ model: RunReviewModel) -> some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 0) {
                Text("Splits")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                ForEach(Array(model.splits.enumerated()), id: \.offset) { index, split in
                    HStack(alignment: .firstTextBaseline, spacing: 12) {
                        Text(split.isPartial
                            ? "Final \(RunActivityFormatting.distanceText(meters: split.distanceMeters))"
                            : "Km \(split.index + 1)")
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                        Spacer()
                        Text(RunActivityFormatting.durationText(seconds: split.durationSeconds))
                            .font(.toroBody())
                            .monospacedDigit()
                            .foregroundStyle(Color.muted)
                        Text(RunActivityFormatting.paceText(secPerKm: split.avgPaceSecPerKm))
                            .font(.toroHeading())
                            .monospacedDigit()
                            .foregroundStyle(Color.fg)
                    }
                    .padding(.vertical, 10)
                    .overlay(alignment: .bottom) {
                        if index < model.splits.count - 1 {
                            Divider().foregroundStyle(Color.line)
                        }
                    }
                }
            }
        }
        .accessibilityIdentifier("run-review-splits")
    }

    // MARK: - Steps: target vs actual

    private func stepsCard(_ model: RunReviewModel) -> some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 0) {
                Text("Steps — target vs actual")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                HStack(spacing: 8) {
                    Text("Step")
                    Spacer()
                    Text("Result")
                }
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
                .padding(.top, 10)
                .padding(.bottom, 2)

                ForEach(Array(model.stepRows.enumerated()), id: \.offset) { rowIndex, row in
                    stepRow(row, isLast: rowIndex == model.stepRows.count - 1)
                }

                if !model.hasStepActuals {
                    Text("Step actuals are unavailable on this device. Only targets are shown.")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                        .padding(.top, 10)
                }
            }
        }
        .accessibilityIdentifier("run-review-steps")
    }

    private func stepRow(_ row: StepReviewRow, isLast: Bool) -> some View {
        // Name + target, then the pace pair stacked (one line
        // each) so neither ever truncates at phone width, with
        // the verdict pinned right.
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text("\(row.step.index + 1). \(RunActivityFormatting.stepName(row.step.type)) · \(stepTargetLine(row.step))")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                    .lineLimit(1)
                Text("Target \(stepPaceTargetText(row.step))")
                    .font(.toroCaption())
                    .monospacedDigit()
                    .foregroundStyle(Color.muted)
                    .lineLimit(1)
                Text("Actual \(RunActivityFormatting.paceText(secPerKm: row.actual?.avgPaceSecPerKm))")
                    .font(.toroCaption())
                    .fontWeight(.semibold)
                    .monospacedDigit()
                    .foregroundStyle(Color.fg)
                    .lineLimit(1)
            }
            Spacer(minLength: 8)
            verdictBadge(row.verdict)
        }
        .padding(.vertical, 10)
        .overlay(alignment: .bottom) {
            if !isLast {
                Divider().foregroundStyle(Color.line)
            }
        }
        .accessibilityIdentifier("review-step-\(row.step.index)")
    }

    private func verdictBadge(_ verdict: StepVerdict) -> some View {
        Text(verdict.label)
            .font(.toroCaption())
            .fontWeight(.semibold)
            .foregroundStyle(verdictColor(verdict))
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(verdictColor(verdict).opacity(0.16), in: Capsule())
            .lineLimit(1)
    }

    private func verdictColor(_ verdict: StepVerdict) -> Color {
        switch verdict {
        case .onTarget: return Color.ok
        case .tooFast, .tooSlow: return Color.warn
        case .noPaceTarget, .notMeasurable, .incomplete: return Color.muted
        }
    }

    private func stepTargetLine(_ step: EnduranceStep) -> String {
        switch step.targetType {
        case .time:
            return RunActivityFormatting.durationText(seconds: step.targetValue)
        case .distance:
            return RunActivityFormatting.distanceText(meters: step.targetValue)
        }
    }

    private func stepPaceTargetText(_ step: EnduranceStep) -> String {
        switch (step.paceMinSecPerKm, step.paceMaxSecPerKm) {
        case let (fastest?, slowest?):
            return "\(RunActivityFormatting.durationText(seconds: fastest))–\(RunActivityFormatting.durationText(seconds: slowest))/km"
        case let (fastest?, nil):
            // Only the fast bound: pace must not be quicker (fewer
            // sec/km) than it. Only the slow bound: pace must not
            // be slower (more sec/km) than it.
            return "≥ \(RunActivityFormatting.durationText(seconds: fastest))/km"
        case let (nil, slowest?):
            return "≤ \(RunActivityFormatting.durationText(seconds: slowest))/km"
        case (nil, nil):
            return "—"
        }
    }
}

#Preview {
    RunReviewView(workoutID: UUID())
        .environment(FeedbackContext())
        .environment(\.colorScheme, .dark)
        .modelContainer(try! ToroSchema.makeContainer(inMemory: true))
}
