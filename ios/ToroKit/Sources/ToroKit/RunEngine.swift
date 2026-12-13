import Foundation

/// Pure step state machine for a structured run. Feed it ordered
/// `EnduranceStep`s and a stream of `RunEngineSample`s (timestamp, cumulative
/// distance); each `ingest` returns the events to announce — step
/// starts and endings, pace-drift cues, kilometre splits, and workout
/// completion. GPS, audio, and UI live outside the engine.
///
/// Semantics:
/// - The first sample starts step 0. Time steps complete when the
///   elapsed time in the step reaches the target; distance steps when
///   the distance covered in the step does. Step boundaries are
///   interpolated between the straddling samples and overshoot carries
///   into the next step, so sparse samples still finish on schedule.
/// - Pace comes from a rolling window (default 30 s): pace over the
///   oldest sample still in the window to the latest sample. Drift is
///   classified against the current step's pace range. A cue is
///   emitted when its classification is first seen and again once
///   `driftDebounce` (default 45 s) has passed since that same cue
///   last fired — identical cues never repeat inside that window, even
///   if other cues intervened. Steps with no pace range never emit
///   drift cues.
/// - Splits fire at each whole kilometre of cumulative distance;
///   boundary times are linearly interpolated between the straddling
///   samples.
/// - Samples must arrive with non-decreasing timestamps. An
///   out-of-order sample is ignored; samples after `.finished` return
///   no events. With no steps, the first sample emits `.finished`.
///
/// `RunEngine` is not thread-safe; serialize `ingest` calls (for
/// example on the GPS delegate queue or the main actor).
public final class RunEngine {
    /// Rolling pace window in seconds.
    public let paceWindow: TimeInterval
    /// Minimum seconds before the same drift cue repeats.
    public let driftDebounce: TimeInterval
    /// Time steps warn when this many seconds remain.
    public let endingSoonTimeThreshold: TimeInterval
    /// Distance steps warn when this many metres remain.
    public let endingSoonDistanceThreshold: Double

    private let steps: [EnduranceStep]
    private var started = false
    private var stepPosition = 0
    private var stepStartTime: Date?
    private var stepStartDistance = 0.0
    private var endingSoonWarned = false
    private var samples: [RunEngineSample] = []
    private var lastSample: RunEngineSample?
    private var nextSplitKm = 1
    private var lastSplitBoundaryTime: Date?
    private var lastEmissionByDrift: [PaceDrift: Date] = [:]

    public private(set) var isFinished = false

    public init(
        steps: [EnduranceStep],
        paceWindow: TimeInterval = 30,
        driftDebounce: TimeInterval = 45,
        endingSoonTimeThreshold: TimeInterval = 10,
        endingSoonDistanceThreshold: Double = 100
    ) {
        self.steps = steps.sorted { $0.index < $1.index }
        self.paceWindow = paceWindow
        self.driftDebounce = driftDebounce
        self.endingSoonTimeThreshold = endingSoonTimeThreshold
        self.endingSoonDistanceThreshold = endingSoonDistanceThreshold
    }

    /// The step currently being walked, or nil before the first sample
    /// and after the workout finishes.
    public var currentStep: EnduranceStep? {
        guard started, !isFinished, stepPosition < steps.count else { return nil }
        return steps[stepPosition]
    }

    /// Rolling-window pace in sec/km at the latest sample, or nil when
    /// the window holds fewer than two samples or no distance progress.
    public var currentPaceSecPerKm: Double? {
        rollingPace()
    }

    /// Progress through the current step at the latest sample, in the
    /// step's target unit (seconds for time steps, metres for distance
    /// steps). Nil before the first sample and after the workout
    /// finishes.
    public var currentStepProgress: Double? {
        guard let step = currentStep, let lastSample else { return nil }
        return progress(of: step, at: lastSample)
    }

    /// Target minus progress for the current step at the latest
    /// sample, never negative. Nil exactly when `currentStepProgress`
    /// is nil.
    public var currentStepRemaining: Double? {
        guard let step = currentStep, let progress = currentStepProgress else { return nil }
        return max(0, step.targetValue - progress)
    }

    /// Ingests one sample and returns the events it triggered, splits
    /// first, then step transitions, ending-soon, and pace drift.
    public func ingest(_ sample: RunEngineSample) -> [RunEvent] {
        guard !isFinished else { return [] }
        if let last = lastSample, sample.timestamp < last.timestamp { return [] }

        var events: [RunEvent] = []
        if !started {
            started = true
            lastSample = sample
            guard !steps.isEmpty else {
                isFinished = true
                return [.finished]
            }
            anchorStep(at: sample)
            events.append(.stepStarted(steps[stepPosition]))
            nextSplitKm = max(1, Int(sample.distanceMeters / 1000) + 1)
            lastSplitBoundaryTime = sample.timestamp
        } else if let previous = lastSample {
            events.append(contentsOf: splitEvents(from: previous, to: sample))
        }

        let previousSample = lastSample ?? sample
        samples.append(sample)
        pruneWindow(to: sample.timestamp)
        lastSample = sample

        while let step = currentStep, progress(of: step, at: sample) >= step.targetValue {
            events.append(.stepCompleted(step))
            stepPosition += 1
            guard stepPosition < steps.count else {
                isFinished = true
                events.append(.finished)
                break
            }
            let anchor = interpolatedAnchor(completed: step, previous: previousSample, current: sample)
            stepStartTime = anchor.time
            stepStartDistance = anchor.distance
            endingSoonWarned = false
            events.append(.stepStarted(steps[stepPosition]))
        }
        if isFinished { return events }

        if let step = currentStep, !endingSoonWarned {
            let covered = progress(of: step, at: sample)
            let remaining = step.targetValue - covered
            let threshold = step.targetType == .time
                ? endingSoonTimeThreshold
                : endingSoonDistanceThreshold
            if covered > 0, remaining > 0, remaining <= threshold {
                events.append(.stepEndingSoon(step, remaining: remaining))
                endingSoonWarned = true
            }
        }

        if let step = currentStep, let drift = driftClassification(for: step) {
            let debounced = lastEmissionByDrift[drift]
                .map { sample.timestamp.timeIntervalSince($0) < driftDebounce } ?? false
            if !debounced {
                events.append(.paceDrift(drift))
                lastEmissionByDrift[drift] = sample.timestamp
            }
        }

        return events
    }

    private func anchorStep(at sample: RunEngineSample) {
        stepStartTime = sample.timestamp
        stepStartDistance = sample.distanceMeters
        endingSoonWarned = false
    }

    /// Where a completed step's boundary falls inside the
    /// previous-to-current sample segment, linearly interpolated. The
    /// next step anchors there so overshoot past the boundary counts
    /// toward it instead of being discarded.
    private func interpolatedAnchor(
        completed step: EnduranceStep,
        previous: RunEngineSample,
        current: RunEngineSample
    ) -> (time: Date, distance: Double) {
        switch step.targetType {
        case .time:
            let boundaryTime = (stepStartTime ?? current.timestamp)
                .addingTimeInterval(step.targetValue)
            let span = current.timestamp.timeIntervalSince(previous.timestamp)
            guard span > 0 else { return (boundaryTime, current.distanceMeters) }
            let fraction = min(max(
                boundaryTime.timeIntervalSince(previous.timestamp) / span, 0), 1)
            let distance = previous.distanceMeters
                + fraction * (current.distanceMeters - previous.distanceMeters)
            return (boundaryTime, distance)
        case .distance:
            let boundaryDistance = stepStartDistance + step.targetValue
            let span = current.distanceMeters - previous.distanceMeters
            guard span > 0 else { return (current.timestamp, boundaryDistance) }
            let fraction = min(max(
                (boundaryDistance - previous.distanceMeters) / span, 0), 1)
            let time = previous.timestamp.addingTimeInterval(
                fraction * current.timestamp.timeIntervalSince(previous.timestamp))
            return (time, boundaryDistance)
        }
    }

    private func progress(of step: EnduranceStep, at sample: RunEngineSample) -> Double {
        switch step.targetType {
        case .time:
            return sample.timestamp.timeIntervalSince(stepStartTime ?? sample.timestamp)
        case .distance:
            return sample.distanceMeters - stepStartDistance
        }
    }

    private func splitEvents(from previous: RunEngineSample, to sample: RunEngineSample) -> [RunEvent] {
        let segmentDistance = sample.distanceMeters - previous.distanceMeters
        guard segmentDistance > 0 else { return [] }

        var events: [RunEvent] = []
        while sample.distanceMeters >= Double(nextSplitKm) * 1000 {
            let boundary = Double(nextSplitKm) * 1000
            guard boundary > previous.distanceMeters else { break }
            let fraction = (boundary - previous.distanceMeters) / segmentDistance
            let segmentTime = sample.timestamp.timeIntervalSince(previous.timestamp)
            let boundaryTime = previous.timestamp.addingTimeInterval(fraction * segmentTime)
            let pace = boundaryTime.timeIntervalSince(lastSplitBoundaryTime ?? previous.timestamp)
            events.append(.split(km: nextSplitKm, pace: pace))
            lastSplitBoundaryTime = boundaryTime
            nextSplitKm += 1
        }
        return events
    }

    private func driftClassification(for step: EnduranceStep) -> PaceDrift? {
        guard step.paceMinSecPerKm != nil || step.paceMaxSecPerKm != nil,
              let pace = rollingPace()
        else { return nil }
        if let fastest = step.paceMinSecPerKm, pace < fastest { return .slowDown }
        if let slowest = step.paceMaxSecPerKm, pace > slowest { return .speedUp }
        return .onTarget
    }

    private func rollingPace() -> Double? {
        guard samples.count >= 2, let first = samples.first, let last = samples.last else { return nil }
        let elapsed = last.timestamp.timeIntervalSince(first.timestamp)
        let covered = last.distanceMeters - first.distanceMeters
        guard elapsed > 0, covered > 0 else { return nil }
        return elapsed / covered * 1000
    }

    private func pruneWindow(to now: Date) {
        let cutoff = now.addingTimeInterval(-paceWindow)
        let dropCount = samples.firstIndex { $0.timestamp >= cutoff } ?? samples.count
        if dropCount > 0 { samples.removeFirst(dropCount) }
    }
}
