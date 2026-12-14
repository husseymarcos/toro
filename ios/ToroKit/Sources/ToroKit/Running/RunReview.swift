import Foundation

/// What actually happened inside one planned step of a finished
/// run (#46): the active duration and distance the runner covered
/// between the step's interpolated boundaries, and the average
/// pace over them. Computed once at save time from the recorded
/// samples and kept with the local telemetry row, because the
/// synced telemetry (splits + polyline) carries no timestamps and
/// cannot reproduce step boundaries after the fact.
public struct StepActual: Codable, Equatable, Sendable {
    public var stepIndex: Int
    public var durationSeconds: Double
    public var distanceMeters: Double
    public var avgPaceSecPerKm: Double?
    /// False when the recording ended before the step reached its
    /// target (the runner stopped or saved early).
    public var completed: Bool

    public init(
        stepIndex: Int,
        durationSeconds: Double,
        distanceMeters: Double,
        avgPaceSecPerKm: Double? = nil,
        completed: Bool
    ) {
        self.stepIndex = stepIndex
        self.durationSeconds = durationSeconds
        self.distanceMeters = distanceMeters
        self.avgPaceSecPerKm = avgPaceSecPerKm
        self.completed = completed
    }
}

/// How a step's actual average pace sits against its target range.
public enum StepVerdict: Equatable, Sendable {
    case onTarget
    /// Quicker than the fastest allowed pace.
    case tooFast
    /// Slower than the slowest allowed pace.
    case tooSlow
    /// The step carries no pace range, so pace cannot be judged.
    case noPaceTarget
    /// No pace could be measured (no distance covered), or the
    /// actuals were never recorded for this run.
    case notMeasurable
    /// The recording ended before the step reached its target.
    case incomplete

    /// Short badge word; colour always sits next to it (DESIGN.md).
    public var label: String {
        switch self {
        case .onTarget: return "On target"
        case .tooFast: return "Fast"
        case .tooSlow: return "Slow"
        case .noPaceTarget: return "No pace target"
        case .notMeasurable: return "—"
        case .incomplete: return "Incomplete"
        }
    }
}

/// One row of the post-run splits table: a whole kilometre, or the
/// trailing partial kilometre the splits breakdown leaves over.
public struct ReviewSplit: Equatable, Sendable {
    public var index: Int
    public var distanceMeters: Double
    public var durationSeconds: Double
    public var avgPaceSecPerKm: Double?
    public var isPartial: Bool

    public init(
        index: Int,
        distanceMeters: Double,
        durationSeconds: Double,
        avgPaceSecPerKm: Double? = nil,
        isPartial: Bool
    ) {
        self.index = index
        self.distanceMeters = distanceMeters
        self.durationSeconds = durationSeconds
        self.avgPaceSecPerKm = avgPaceSecPerKm
        self.isPartial = isPartial
    }
}

/// One planned step beside what the runner actually did in it.
public struct StepReviewRow: Equatable, Sendable {
    public var step: EnduranceStep
    /// Nil for runs finished before step actuals were recorded.
    public var actual: StepActual?
    public var verdict: StepVerdict

    public init(step: EnduranceStep, actual: StepActual?, verdict: StepVerdict) {
        self.step = step
        self.actual = actual
        self.verdict = verdict
    }
}

/// Everything the post-run review screen renders, assembled purely
/// from local rows (workout, telemetry, steps, shoe) so it works
/// offline with nothing synced yet (#46).
public struct RunReviewModel: Equatable, Sendable {
    public var title: String
    public var startedAt: Date?
    public var distanceMeters: Double?
    public var durationSeconds: Double?
    public var avgPaceSecPerKm: Double?
    public var elevationGainMeters: Double?
    public var rpe: Double?
    public var route: [RouteCoordinate]
    public var splits: [ReviewSplit]
    public var stepRows: [StepReviewRow]
    /// False when this run predates stored step actuals; the step
    /// table then shows targets only.
    public var hasStepActuals: Bool
    public var shoeName: String?
    /// Distance from this run's telemetry, when a shoe is recorded.
    public var shoeDistanceMeters: Double?
    /// Shoe mileage including this run, computed from local rows
    /// the same way the server computes `total_km`.
    public var shoeTotalKm: Double?

    public init(
        title: String,
        startedAt: Date? = nil,
        distanceMeters: Double? = nil,
        durationSeconds: Double? = nil,
        avgPaceSecPerKm: Double? = nil,
        elevationGainMeters: Double? = nil,
        rpe: Double? = nil,
        route: [RouteCoordinate] = [],
        splits: [ReviewSplit] = [],
        stepRows: [StepReviewRow] = [],
        hasStepActuals: Bool = false,
        shoeName: String? = nil,
        shoeDistanceMeters: Double? = nil,
        shoeTotalKm: Double? = nil
    ) {
        self.title = title
        self.startedAt = startedAt
        self.distanceMeters = distanceMeters
        self.durationSeconds = durationSeconds
        self.avgPaceSecPerKm = avgPaceSecPerKm
        self.elevationGainMeters = elevationGainMeters
        self.rpe = rpe
        self.route = route
        self.splits = splits
        self.stepRows = stepRows
        self.hasStepActuals = hasStepActuals
        self.shoeName = shoeName
        self.shoeDistanceMeters = shoeDistanceMeters
        self.shoeTotalKm = shoeTotalKm
    }
}

/// Builds the post-run review (#46) from a recording: per-step
/// actuals at save time, and the whole local-data review model
/// afterwards.
public enum RunReview {
    /// Walks the recorded samples through the planned steps with
    /// the same interpolated-boundary rule `RunEngine` uses live
    /// (overshoot carries into the next step), but on the active
    /// timeline — wall time minus each sample's pause offset — so
    /// paused time never counts as running. Legs crossing a
    /// segment break add no distance. A step the recording never
    /// finished keeps its partial duration/distance with
    /// `completed == false`; steps after it read zero. Distance
    /// and time past the final step's target count toward that
    /// last step, matching what the saved totals include.
    public static func stepActuals(
        steps: [EnduranceStep],
        recorded: RecordedRun
    ) -> [StepActual] {
        let ordered = steps.sorted { $0.index < $1.index }
        guard let first = recorded.samples.first else {
            return ordered.map {
                StepActual(stepIndex: $0.index, durationSeconds: 0,
                           distanceMeters: 0, completed: false)
            }
        }
        // (active seconds since the first sample, cumulative metres)
        var points: [(active: Double, distance: Double)] = []
        points.reserveCapacity(recorded.samples.count)
        var covered = 0.0
        var lastActive = 0.0
        let origin = first.timestamp.timeIntervalSince1970 - first.pauseOffsetSeconds
        for index in recorded.samples.indices {
            let sample = recorded.samples[index]
            if index > 0, !sample.startsNewSegment {
                covered += RunMetrics.distanceMeters(
                    from: recorded.samples[index - 1], to: sample)
            }
            let active = max(lastActive,
                sample.timestamp.timeIntervalSince1970 - sample.pauseOffsetSeconds - origin)
            lastActive = active
            points.append((active: active, distance: covered))
        }

        var actuals: [StepActual] = []
        var start = points[0]
        var exhausted = false
        for (position, step) in ordered.enumerated() {
            guard !exhausted else {
                actuals.append(StepActual(
                    stepIndex: step.index, durationSeconds: 0,
                    distanceMeters: 0, completed: false))
                continue
            }
            let boundary = boundaryPoint(of: step, from: start, in: points)
            let end = boundary.point
            let isLast = position == ordered.count - 1
            let reachedEnd = boundary.reached
            // Past the final target the runner kept recording;
            // that tail belongs to the last step.
            let finalPoint = (isLast && reachedEnd) ? points[points.count - 1] : end
            let duration = max(0, finalPoint.active - start.active)
            let distance = max(0, finalPoint.distance - start.distance)
            actuals.append(StepActual(
                stepIndex: step.index,
                durationSeconds: duration,
                distanceMeters: distance,
                avgPaceSecPerKm: pace(duration: duration, distance: distance),
                completed: reachedEnd))
            if !reachedEnd {
                exhausted = true
            } else {
                start = end
            }
        }
        return actuals
    }

    /// Where one step's target boundary falls between the samples
    /// straddling it, linearly interpolated on the step's own axis
    /// (time for time steps, distance for distance steps); the
    /// other axis interpolates along the same leg. `reached` is
    /// false when the recording ends before the boundary.
    private static func boundaryPoint(
        of step: EnduranceStep,
        from start: (active: Double, distance: Double),
        in points: [(active: Double, distance: Double)]
    ) -> (point: (active: Double, distance: Double), reached: Bool) {
        let last = points[points.count - 1]
        switch step.targetType {
        case .time:
            let targetActive = start.active + step.targetValue
            guard targetActive <= last.active else { return (last, false) }
            for index in 1..<points.count where points[index].active >= targetActive {
                let previous = points[index - 1]
                let current = points[index]
                let span = current.active - previous.active
                let fraction = span > 0
                    ? (targetActive - previous.active) / span : 0
                return ((targetActive,
                    previous.distance + fraction * (current.distance - previous.distance)), true)
            }
            return (last, last.active >= targetActive)
        case .distance:
            let targetDistance = start.distance + step.targetValue
            guard targetDistance <= last.distance else { return (last, false) }
            for index in 1..<points.count where points[index].distance >= targetDistance {
                let previous = points[index - 1]
                let current = points[index]
                let span = current.distance - previous.distance
                let fraction = span > 0
                    ? (targetDistance - previous.distance) / span : 0
                return ((previous.active + fraction * (current.active - previous.active),
                    targetDistance), true)
            }
            return (last, last.distance >= targetDistance)
        }
    }

    private static func pace(duration: Double, distance: Double) -> Double? {
        guard duration > 0, distance > 0 else { return nil }
        return duration / distance * 1000
    }

    /// Judges one step's actual average pace against its target
    /// range, the same bounds the live drift cues use.
    public static func verdict(for step: EnduranceStep, actual: StepActual) -> StepVerdict {
        guard actual.completed else { return .incomplete }
        guard let pace = actual.avgPaceSecPerKm else { return .notMeasurable }
        guard step.paceMinSecPerKm != nil || step.paceMaxSecPerKm != nil else {
            return .noPaceTarget
        }
        if let fastest = step.paceMinSecPerKm, pace < fastest { return .tooFast }
        if let slowest = step.paceMaxSecPerKm, pace > slowest { return .tooSlow }
        return .onTarget
    }

    /// The review splits table: the stored whole-kilometre splits
    /// plus the trailing partial kilometre (or the whole run when
    /// it never reached a kilometre). The partial duration is the
    /// workout duration minus the whole splits' durations.
    public static func reviewSplits(
        telemetry: EnduranceTelemetryDTO?,
        durationSeconds: Double?
    ) -> [ReviewSplit] {
        guard let telemetry, let totalDistance = telemetry.distanceM, totalDistance > 0
        else { return [] }
        let stored = (telemetry.splits ?? []).sorted { $0.index < $1.index }
        var rows: [ReviewSplit] = []
        var coveredDistance = 0.0
        var coveredDuration = 0.0
        for split in stored {
            let distance = split.distanceM ?? 1000
            let duration = split.avgPaceSecKm ?? Double(split.durationSec ?? 0)
            rows.append(ReviewSplit(
                index: split.index, distanceMeters: distance,
                durationSeconds: duration,
                avgPaceSecPerKm: split.avgPaceSecKm
                    ?? pace(duration: duration, distance: distance),
                isPartial: false))
            coveredDistance += distance
            coveredDuration += duration
        }
        let remainderDistance = totalDistance - coveredDistance
        if remainderDistance > 0.5 {
            let totalDuration = durationSeconds ?? coveredDuration
            let duration = max(0, totalDuration - coveredDuration)
            rows.append(ReviewSplit(
                index: stored.count, distanceMeters: remainderDistance,
                durationSeconds: duration,
                avgPaceSecPerKm: pace(duration: duration, distance: remainderDistance),
                isPartial: true))
        }
        return rows
    }

    /// A shoe's mileage in km from local rows, mirroring the
    /// server's computed `total_km`: `start_km` plus the telemetry
    /// distance of every completed, not-deleted run recorded in
    /// the shoe. Planned runs and deleted telemetry never count;
    /// a completed run with no telemetry contributes nothing.
    public static func shoeTotalKm(
        shoe: ShoeDTO,
        workouts: [WorkoutDTO],
        telemetryByWorkoutID: [UUID: EnduranceTelemetryDTO]
    ) -> Double {
        var total = shoe.startKm
        for workout in workouts
        where workout.shoeId == shoe.id
            && workout.status == .completed && workout.deletedAt == nil {
            guard let telemetry = telemetryByWorkoutID[workout.id],
                  telemetry.deletedAt == nil,
                  let distance = telemetry.distanceM else { continue }
            total += distance / 1000
        }
        return total
    }

    /// Assembles the review from local rows alone — the completed
    /// workout, its telemetry, the step actuals stored at save
    /// time (nil for older runs), and the shoe with every local
    /// workout/telemetry row its mileage is computed from.
    public static func make(
        workout: WorkoutDTO,
        telemetry: EnduranceTelemetryDTO?,
        stepActuals: [StepActual]?,
        shoe: ShoeDTO?,
        shoeWorkouts: [WorkoutDTO] = [],
        telemetryByWorkoutID: [UUID: EnduranceTelemetryDTO] = [:]
    ) -> RunReviewModel {
        let steps = workout.enduranceSteps
            .sorted { $0.stepIndex < $1.stepIndex }
            .map { EnduranceStep(dto: $0) }
        let actualsByIndex = Dictionary(
            uniqueKeysWithValues: (stepActuals ?? []).map { ($0.stepIndex, $0) })
        let stepRows = steps.map { step -> StepReviewRow in
            guard let actual = actualsByIndex[step.index] else {
                // No stored actuals for this run: targets only.
                let verdict: StepVerdict = step.paceMinSecPerKm != nil
                    || step.paceMaxSecPerKm != nil ? .notMeasurable : .noPaceTarget
                return StepReviewRow(step: step, actual: nil, verdict: verdict)
            }
            return StepReviewRow(
                step: step, actual: actual, verdict: verdict(for: step, actual: actual))
        }

        let durationSeconds = workout.durationSec.map(Double.init)
        let distance = telemetry?.distanceM
        let avgPace = telemetry?.avgPaceSecKm
            ?? pace(duration: durationSeconds ?? 0, distance: distance ?? 0)
        return RunReviewModel(
            title: workout.title,
            startedAt: workout.startedAt,
            distanceMeters: distance,
            durationSeconds: durationSeconds,
            avgPaceSecPerKm: avgPace,
            elevationGainMeters: telemetry?.elevationGainM,
            rpe: workout.rpe,
            route: telemetry?.routePolyline.map(EncodedPolyline.decode) ?? [],
            splits: reviewSplits(telemetry: telemetry, durationSeconds: durationSeconds),
            stepRows: stepRows,
            hasStepActuals: stepActuals != nil,
            shoeName: shoe?.name,
            shoeDistanceMeters: shoe != nil ? distance : nil,
            shoeTotalKm: shoe.map {
                shoeTotalKm(shoe: $0, workouts: shoeWorkouts,
                            telemetryByWorkoutID: telemetryByWorkoutID)
            })
    }
}
